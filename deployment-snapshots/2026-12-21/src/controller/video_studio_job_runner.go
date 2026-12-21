package controller

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	studiojobs "github.com/QuantumNous/new-api/yisama/jobs"
	"github.com/gin-gonic/gin"
)

type videoStudioJobsHandler struct{}

func (videoStudioJobsHandler) Type() string { return model.SystemTaskTypeVideoStudio }
func (videoStudioJobsHandler) Enabled() bool {
	return VideoStudioEnabled() && model.HasPendingStudioJobs()
}
func (videoStudioJobsHandler) Interval() time.Duration { return 15 * time.Second }
func (videoStudioJobsHandler) NewPayload() any         { return nil }

func (videoStudioJobsHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	err := runVideoStudioJobs(ctx, task.TaskID)
	status := model.SystemTaskStatusSucceeded
	if err != nil {
		status = model.SystemTaskStatusFailed
	}
	finishSystemTaskHandler(task, runnerID, status, nil, err)
}

func runVideoStudioJobs(ctx context.Context, runnerTask string) error {
	if path := os.Getenv("VIDEO_STUDIO_PAUSE_FILE"); path != "" {
		if _, err := os.Stat(path); err == nil {
			return nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	jobs, err := model.UnfinishedStudioJobs()
	if err != nil {
		return err
	}
	// The existing per-type lease guarantees that a new run cannot resubmit a
	// still-running job. An abandoned upstream request is never executed again.
	for i := range jobs {
		job := &jobs[i]
		before := studiojobs.Recovery{Status: job.Status, Error: job.Error, TaskID: job.TaskID}
		if err := ctx.Err(); err != nil {
			return err
		}
		if job.Kind == "video" && job.TaskID != "" {
			task, exists, err := model.GetByTaskId(job.UserID, job.TaskID)
			if err != nil {
				return err
			}
			if exists {
				job.Status = model.StudioJobSubmitted
				if err := syncStudioVideoResult(ctx, job, task); err != nil {
					// A media download can be retried without submitting or charging.
					job.Error = "video generated; result storage is pending"
					common.SysError("studio video result " + job.ID + ": " + err.Error())
				}
			} else {
				reason, _ := studioCapturedResponseError(job, 0)
				job.Status, job.Error = before.MissingVideo(reason)
			}
		} else if job.Kind == "image" && job.TaskID != "" && isStudioMJTask(job) {
			if err := syncStudioMJResult(ctx, job); err != nil {
				common.SysError("studio MJ result " + job.ID + ": " + err.Error())
			}
		} else if job.Kind == "image" {
			if receipt, err := os.ReadFile(service.VideoStudioJobPath(job.ID, "delivery-failed")); err == nil {
				job.Status, job.Error = model.StudioJobFailed, studioDeliveryFailure
				// Legacy markers lack an attempt identity. Never apply them to a ledger.
				if string(receipt) != "failed" {
					if err := model.RecoverStudioImageRefund(job, string(receipt)); err != nil {
						common.SysError("studio delivery refund " + job.ID + ": " + err.Error())
						job.Status = model.StudioJobUncertain
					}
				}
				if err := model.SaveStudioJobState(job); err != nil {
					return err
				}
				continue
			} else if !os.IsNotExist(err) {
				return err
			}
			if reason, rejected := studioCapturedResponseError(job, 0); rejected {
				var cause string
				if reason == "" {
					cause = studioCapturedProcessingError(job)
				}
				job.Status, job.Error = before.ImageFailure(reason, cause)
				if err := model.SaveStudioJobState(job); err != nil {
					return err
				}
				continue
			}
			if studioImageAssetsReady(job.ID) {
				// The signed source may have expired since settlement. The private
				// manifest was atomically published after all its local files.
				job.Status, job.Error = model.StudioJobSucceeded, ""
				if err := model.SaveStudioJobState(job); err != nil {
					return err
				}
				continue
			}
			_, completedErr := os.Stat(service.VideoStudioJobPath(job.ID, "relay-complete"))
			response, responseErr := os.Open(service.VideoStudioJobPath(job.ID, "response.bin"))
			// A complete captured response can be recovered even if the process
			// stopped before writing its completion marker. Never run the relay.
			var storageErr error
			if responseErr == nil {
				storageErr = storeStudioImageResult(job, response)
				response.Close()
				if storageErr != nil {
					common.SysError("studio image result " + job.ID + ": " + storageErr.Error())
				}
			}
			job.Status, job.Error = studiojobs.CapturedImage(responseErr, completedErr, storageErr)
		}
		message, save := before.Update(studiojobs.Recovery{Status: job.Status, Error: job.Error, TaskID: job.TaskID})
		if !save {
			continue
		}
		job.Error = message
		if err := model.SaveStudioJobState(job); err != nil {
			return err
		}
	}
	return runQueuedStudioJobs(ctx, runnerTask)
}

type studioImageCapacity struct {
	UpdatedAt        int64    `json:"updated_at"`
	Group            string   `json:"group"`
	Model            string   `json:"model"`
	Models           []string `json:"models,omitempty"`
	Slots            int      `json:"slots"`
	modelsConfigured bool
}

func (capacity *studioImageCapacity) UnmarshalJSON(data []byte) error {
	var decoded struct {
		UpdatedAt int64    `json:"updated_at"`
		Group     string   `json:"group"`
		Model     string   `json:"model"`
		Models    []string `json:"models"`
		Slots     int      `json:"slots"`
	}
	if err := common.Unmarshal(data, &decoded); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := common.Unmarshal(data, &fields); err != nil {
		return err
	}
	_, modelsConfigured := fields["models"]
	*capacity = studioImageCapacity{
		UpdatedAt: decoded.UpdatedAt, Group: decoded.Group, Model: decoded.Model,
		Models: decoded.Models, Slots: decoded.Slots, modelsConfigured: modelsConfigured,
	}
	return nil
}

func readStudioImageCapacity() (studioImageCapacity, error) {
	value := os.Getenv("VIDEO_STUDIO_IMAGE_CONCURRENCY")
	if value != "auto" {
		if value == "" {
			value = "1"
		}
		slots, err := strconv.Atoi(value)
		if err != nil || slots < 1 {
			return studioImageCapacity{}, errors.New("VIDEO_STUDIO_IMAGE_CONCURRENCY must be auto or a positive integer")
		}
		return studioImageCapacity{Slots: slots}, nil
	}
	file, err := os.Open(os.Getenv("VIDEO_STUDIO_IMAGE_CAPACITY_FILE"))
	if err != nil {
		return studioImageCapacity{}, fmt.Errorf("studio image capacity unavailable: %w", err)
	}
	defer file.Close()
	var capacity studioImageCapacity
	if err := common.DecodeJson(io.LimitReader(file, 16384), &capacity); err != nil {
		return studioImageCapacity{}, fmt.Errorf("invalid studio image capacity: %w", err)
	}
	now := time.Now().Unix()
	if capacity.Group == "" || capacity.Model == "" || capacity.Slots < 0 ||
		capacity.UpdatedAt < now-60 || capacity.UpdatedAt > now+5 {
		return studioImageCapacity{}, errors.New("studio image capacity is invalid or stale; new images remain queued")
	}
	if capacity.modelsConfigured {
		if len(capacity.Models) == 0 {
			return studioImageCapacity{}, errors.New("studio image capacity models must be a nonempty array")
		}
		models := make(map[string]struct{}, len(capacity.Models))
		for _, imageModel := range capacity.Models {
			if imageModel == "" || imageModel != strings.TrimSpace(imageModel) {
				return studioImageCapacity{}, errors.New("studio image capacity models must not contain blank entries")
			}
			if _, exists := models[imageModel]; exists {
				return studioImageCapacity{}, errors.New("studio image capacity models must not contain duplicates")
			}
			models[imageModel] = struct{}{}
		}
		if _, exists := models[capacity.Model]; !exists {
			return studioImageCapacity{}, errors.New("studio image capacity models must include model")
		}
	}
	return capacity, nil
}

func runQueuedStudioJobs(ctx context.Context, runnerTask string) (runErr error) {
	completed := make(chan *model.StudioJob)
	active := make(map[string]model.StudioJobFilter)
	refresh := time.NewTicker(5 * time.Second)
	defer refresh.Stop()
	inflight := 0
	// Do not finish the system task or release its lease until every request
	// has stopped and its final state has been saved, even on cancellation.
	defer func() {
		for inflight > 0 {
			job := <-completed
			inflight--
			if err := model.SaveStudioJobState(job); err != nil {
				runErr = errors.Join(runErr, err)
			}
		}
	}()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if path := os.Getenv("VIDEO_STUDIO_PAUSE_FILE"); path != "" {
			if _, err := os.Stat(path); err == nil {
				return nil
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		// Save completed work before claiming more, so a storage failure stops
		// further submissions while the deferred drain preserves in-flight work.
	drain:
		for {
			select {
			case job := <-completed:
				inflight--
				delete(active, job.ID)
				if err := model.SaveStudioJobState(job); err != nil {
					return err
				}
			default:
				break drain
			}
		}
		capacity, capacityErr := readStudioImageCapacity()
		type studioLane struct {
			filter model.StudioJobFilter
			slots  int
		}
		limits := []studioLane{{filter: model.StudioJobFilter{Kind: "video"}, slots: 1}}
		if capacityErr == nil {
			imageRoute := model.StudioJobFilter{Kind: "image", Group: capacity.Group, Model: capacity.Model, Models: capacity.Models}
			limits = append(limits, studioLane{imageRoute, capacity.Slots})
			if capacity.Group != "" {
				imageRoute.ExcludeRoute = true
				limits = append(limits, studioLane{imageRoute, 1})
			}
		}
		for _, limit := range limits {
			count := 0
			for _, route := range active {
				if limit.filter.Matches(route) {
					count++
				}
			}
			for count < limit.slots {
				if err := ctx.Err(); err != nil {
					return err
				}
				job, err := model.ClaimStudioJob(runnerTask, limit.filter)
				if err != nil {
					return err
				}
				if job == nil {
					break
				}
				if err := ctx.Err(); err != nil {
					job.Status, job.Error = model.StudioJobQueued, ""
					return errors.Join(err, model.SaveStudioJobState(job))
				}
				active[job.ID] = model.StudioJobFilter{Kind: job.Kind, Group: job.Group, Model: job.Model}
				count++
				inflight++
				go func() {
					defer func() {
						if recovered := recover(); recovered != nil {
							job.Status, job.Error = model.StudioJobUncertain, "generation was interrupted; do not automatically resubmit"
							common.SysError(fmt.Sprintf("studio job %s interrupted: %v", job.ID, recovered))
						}
						completed <- job
					}()
					executeStudioJob(ctx, job)
				}()
			}
		}
		if inflight == 0 {
			return capacityErr
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-refresh.C:
		case job := <-completed:
			inflight--
			delete(active, job.ID)
			if err := model.SaveStudioJobState(job); err != nil {
				return err
			}
		}
	}
}

// studioResponseFile captures relay output without a browser connection or an
// in-memory video buffer. Only authenticated job endpoints expose final media.
type studioResponseFile struct {
	file   *os.File
	header http.Header
	status int
	err    error
	limit  int64
	size   int64
}

func (w *studioResponseFile) Header() http.Header { return w.header }
func (w *studioResponseFile) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}
func (w *studioResponseFile) Write(p []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	if w.limit > 0 && int64(len(p)) > w.limit-w.size {
		w.err = errors.New("video exceeds the configured download limit")
		return 0, w.err
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	if err != nil {
		w.err = err
	}
	return n, err
}
func (w *studioResponseFile) Flush() {}

func executeStudioJob(ctx context.Context, job *model.StudioJob) {
	if ctx.Err() != nil {
		job.Status, job.Error = model.StudioJobQueued, ""
		return
	}
	if job.Kind == "image" && job.TaskID == "" {
		job.TaskID = model.GenerateTaskID()
		if err := model.SaveStudioJobState(job); err != nil {
			job.Status, job.Error = model.StudioJobUncertain, "could not persist image task identity"
			return
		}
	}
	job.Status, job.Error = model.StudioJobFailed, "generation could not be started"
	input, err := os.Open(service.VideoStudioJobPath(job.ID, "request.bin"))
	if err != nil {
		common.SysError("studio input " + job.ID + ": " + err.Error())
		return
	}
	defer input.Close()
	output, err := os.OpenFile(service.VideoStudioJobPath(job.ID, "response.bin"), os.O_CREATE|os.O_TRUNC|os.O_RDWR, 0600)
	if err != nil {
		common.SysError("studio output " + job.ID + ": " + err.Error())
		return
	}
	defer output.Close()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "/v1/"+job.Operation, input)
	if err != nil {
		return
	}
	request.Header.Set("Content-Type", job.ContentType)
	if stat, err := input.Stat(); err == nil {
		request.ContentLength = stat.Size()
	}
	writer := &studioResponseFile{file: output, header: make(http.Header), limit: service.StudioRelayResponseLimit(job.Kind == "image")}
	attempt := studiojobs.Attempt{JobID: job.ID, RetryCount: job.RetryCount}
	requestID := attempt.RequestID()
	attempted := false
	var deliveryErr error
	var delivered bool
	router := gin.New()
	router.Use(gin.CustomRecovery(func(c *gin.Context, recovered any) {
		common.SysError(fmt.Sprintf("studio job %s interrupted: %v", job.ID, recovered))
		c.AbortWithStatus(http.StatusInternalServerError)
	}))
	router.POST("/v1/"+job.Operation, func(c *gin.Context) {
		defer common.CleanupBodyStorage(c)
		defer service.CleanupFileSources(c)
		defer func() {
			if c.Request.MultipartForm != nil {
				_ = c.Request.MultipartForm.RemoveAll()
			}
		}()
		defer func() { attempted = common.GetContextKeyBool(c, constant.ContextKeyUpstreamRequestAttempted) }()
		user, err := model.GetUserCache(job.UserID)
		if err != nil || user.Status != common.UserStatusEnabled || !service.IsUserSelectableGroup(user.Group, job.Group) {
			studioJobError(c, http.StatusForbidden, "user or group is no longer available")
			return
		}
		user.WriteContext(c)
		c.Set("id", job.UserID)
		if err := middleware.SetupContextForToken(c, &model.Token{UserId: job.UserID, Name: "video-studio", Group: job.Group}); err != nil {
			studioJobError(c, http.StatusForbidden, "could not authorize the task")
			return
		}
		common.SetContextKey(c, constant.ContextKeyUsingGroup, job.Group)
		common.SetContextKey(c, constant.ContextKeyTokenGroup, job.Group)
		common.SetContextKey(c, constant.ContextKeyStudioJobID, job.ID)
		common.SetContextKey(c, constant.ContextKeyStudioNativeTaskID, job.TaskID)
		c.Set(common.RequestIdKey, requestID)
		c.Set("studio_operation", job.Operation)
		if _, _, err := readStudioJobRequest(c, job.Kind); err != nil {
			studioJobError(c, http.StatusBadRequest, err.Error())
			return
		}
		if err := validateStudioJobModel(user.Group, job.Group, job.Model, job.Kind); err != nil {
			studioJobError(c, http.StatusBadRequest, err.Error())
			return
		}
		if ctx.Err() != nil {
			studioJobError(c, http.StatusServiceUnavailable, "task runner stopped before submission")
			return
		}
		c.Next()
	}, middleware.Distribute(), func(c *gin.Context) {
		headers, _ := common.GetContextKey(c, constant.ContextKeyChannelHeaderOverride)
		overrides, _ := headers.(map[string]interface{})
		if job.Kind == "image" && service.UsesEmberMJProtocol(common.GetContextKeyString(c, constant.ContextKeyChannelBaseUrl), job.Model, overrides) {
			submitStudioMJ(c, job, constant.TaskPlatformEmberMJ)
			return
		}
		if job.Kind == "image" && service.UsesOCMJProtocol(common.GetContextKeyString(c, constant.ContextKeyChannelBaseUrl), job.Model, overrides) {
			submitStudioMJ(c, job, constant.TaskPlatformOCMJ)
			return
		}
		if job.Kind == "video" {
			VideoStudioRelayTask(c)
		} else {
			c.Request = c.Request.WithContext(service.WithStudioImageErrors(c.Request.Context(), job.Model, func() error {
				deliveryErr = writer.err
				if deliveryErr == nil {
					deliveryErr = output.Sync()
				}
				if deliveryErr == nil {
					deliveryErr = storeStudioImageResult(job, io.NewSectionReader(output, 0, writer.size))
				}
				if deliveryErr != nil {
					if err := service.StoreStudioFile(job.ID, "delivery-failed", strings.NewReader(requestID), 0); err != nil {
						common.SysError("studio image failure marker " + job.ID + ": " + err.Error())
					}
					return deliveryErr
				}
				delivered = true
				return nil
			}))
			VideoStudioRelay(c, types.RelayFormatOpenAIImage)
		}
	})
	router.ServeHTTP(writer, request)
	if deliveryErr != nil {
		common.SysError("studio image delivery failed before settlement " + job.ID)
		job.Status, job.Error = model.StudioJobFailed, studioDeliveryFailure
		if err := model.RecoverStudioImageRefund(job, requestID); err != nil {
			common.SysError("studio delivery refund " + job.ID + ": " + err.Error())
			job.Status = model.StudioJobUncertain
		}
		return
	}
	if job.Kind == "image" && isStudioMJTask(job) {
		if err := syncStudioMJResult(ctx, job); err != nil {
			common.SysError("studio MJ result " + job.ID + ": " + err.Error())
		}
		return
	}
	if !attempted && ctx.Err() != nil {
		job.Status, job.Error = model.StudioJobQueued, ""
		return
	}
	if !delivered {
		if err := output.Sync(); err != nil {
			writer.err = err
		}
	}
	if writer.err == nil && writer.status != 0 {
		// Persist HTTP evidence before the job state, including server errors
		// that must remain ambiguous after a process restart.
		if err := service.StoreStudioFile(job.ID, "relay-status", strings.NewReader(strconv.Itoa(writer.status)), 0); err != nil {
			common.SysError("studio response status " + job.ID + ": " + err.Error())
		}
	}
	if writer.err != nil || writer.status < 200 || writer.status >= 300 {
		job.Error = "generation request was rejected"
		if writer.err == nil && writer.status == http.StatusUnavailableForLegalReasons && writer.header.Get("X-Studio-Image-Rejection") == "1" {
			job.Error = studioImage451Failure
			return
		}
		if !attempted || writer.status == http.StatusUnavailableForLegalReasons {
			message, station := studioSubmissionRejection(output, writer)
			job.Error = message
			if station {
				return
			}
		}
		if !attempted && writer.err == nil &&
			(writer.status == http.StatusForbidden || writer.status == http.StatusPaymentRequired) &&
			studioAccountQuotaRejected(io.NewSectionReader(output, 0, 16384)) {
			job.Error = "余额不足，请充值后重试。"
			return
		}
		if !attempted && job.Kind == "image" && writer.err == nil && writer.status == http.StatusBadRequest {
			var rejection struct {
				Message string `json:"message"`
			}
			if _, err := output.Seek(0, io.SeekStart); err == nil &&
				common.DecodeJson(io.LimitReader(output, 16384), &rejection) == nil &&
				strings.HasPrefix(rejection.Message, "MJ ") && len(rejection.Message) <= 200 {
				job.Error = rejection.Message
			}
		}
		if attempted {
			failure := studiojobs.SubmissionFailure{
				Refunded:   model.StudioJobAttemptRefunded(requestID, job.UserID),
				HTTPStatus: writer.status,
				CaptureErr: writer.err,
			}
			if writer.err == nil {
				failure.Rejection, _ = studioCapturedResponseError(job, writer.status)
				if failure.Rejection == "" {
					failure.ProcessingError = studioCapturedProcessingError(job)
				}
			}
			job.Status, job.Error = attempt.FailedSubmission(failure)
			if job.Status == model.StudioJobQueued {
				job.RetryCount++
			}
		}
		return
	}
	if job.Kind == "video" {
		_, exists, err := model.GetByTaskId(job.UserID, job.TaskID)
		if err != nil || !exists {
			job.Status, job.Error = model.StudioJobUncertain, "video submission needs verification"
			return
		}
		job.Status, job.Error = model.StudioJobSubmitted, ""
		return
	}
	if err = service.StoreStudioFile(job.ID, "relay-complete", strings.NewReader("complete"), 0); err != nil {
		if delivered {
			common.SysError("studio completion marker " + job.ID + ": " + err.Error())
			job.Status, job.Error = model.StudioJobSucceeded, ""
			return
		}
		job.Status, job.Error = model.StudioJobUncertain, "image response received but result storage needs verification"
		return
	}
	if delivered {
		job.Status, job.Error = model.StudioJobSucceeded, ""
		return
	}
	if _, err = output.Seek(0, io.SeekStart); err == nil {
		err = storeStudioImageResult(job, output)
	}
	if err != nil {
		common.SysError("studio image result " + job.ID + ": " + err.Error())
		job.Status, job.Error = model.StudioJobSubmitted, "image generated; result storage is pending"
		return
	}
	job.Status, job.Error = model.StudioJobSucceeded, ""
}

// Processing failures explain the local cause without claiming that the
// provider rejected or completed the generation. Never expose arbitrary payloads.
func studioCapturedProcessingError(job *model.StudioJob) string {
	file, err := os.Open(service.VideoStudioJobPath(job.ID, "response.bin"))
	if err != nil {
		return ""
	}
	defer file.Close()
	var envelope struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if common.DecodeJson(io.LimitReader(file, 16384), &envelope) != nil {
		return ""
	}
	return studiojobs.ProcessingError(envelope.Error.Code, envelope.Error.Message)
}

var studioPrivateDetail = regexp.MustCompile(`(?i)(?:\bbearer\s+|\bsk-[a-z0-9_-]{8,}|(?:password|authorization|api[_-]?key|access[_-]?token|refresh[_-]?token|cookie|session[_-]?id|signed[_-]?url|request_body|b64_json|prompt|headers|credentials|secret)["'\s]*[:=]|[?&](?:sig|signature|token|x-amz-[\w-]+)=|data:[\w/]+;base64,|-----BEGIN )`)

// Never expose an arbitrary provider response, an internal receipt, or headers.
// This file is written only for a known rejection on its owner's job.
func storeStudioRejection(id string, body []byte, channelKey string) bool {
	if id == "" || len(body) == 0 || !utf8.Valid(body) {
		return false
	}
	if channelKey != "" {
		body = bytes.ReplaceAll(body, []byte(channelKey), []byte("[REDACTED]"))
	}
	if studioPrivateDetail.Match(body) {
		return false
	}
	if err := service.StoreStudioFile(id, "upstream-rejection", bytes.NewReader(body), service.StudioRelayResponseLimit(true)); err != nil {
		common.SysError("studio rejection storage " + id + ": " + err.Error())
		return false
	}
	return true
}

// This is an internal request to the job runner's file writer. Public relay
// responses and non-image jobs never opt into this capture.
func saveStudioImageRejection(c *gin.Context, cause *types.NewAPIError) bool {
	status, body := service.StudioImageError(c.Request.Context(), cause)
	if len(body) == 0 || !common.GetContextKeyBool(c, constant.ContextKeyUpstreamRequestAttempted) {
		return false
	}
	id := common.GetContextKeyString(c, constant.ContextKeyStudioJobID)
	if id == "" {
		return false
	}
	storeStudioRejection(id, body, common.GetContextKeyString(c, constant.ContextKeyChannelKey))
	// Keep the private receipt small for crash recovery, including when the
	// original body exceeds the receipt parser's 16 KiB limit.
	code := "studio_image_rejected"
	if status == http.StatusBadGateway {
		code = "studio_image_provider_error"
	} else if status == http.StatusUnavailableForLegalReasons {
		code = "studio_image_451"
	} else if status == http.StatusBadRequest {
		if rawCode := cause.ToOpenAIError().Code; rawCode == "moderation_blocked" || rawCode == "content_policy_violation" {
			code = "content_policy_violation"
		}
	}
	c.Header("X-Studio-Image-Rejection", "1")
	c.JSON(status, gin.H{"error": gin.H{"code": code}})
	return true
}

const studioImagePolicyFailure = "image generation was rejected by upstream content policy"
const studioDeliveryFailure = "unable to save generated image"
const studioImage451Failure = "HTTP 451"
const studioImageRejected = "image request rejected"

// A vendor may wrap a definitive upload or parameter rejection in HTTP 500.
// Never treat a generic transport failure or an arbitrary message as rejection.
func studioVideoRejection(status int, raw string) bool {
	var entry struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if common.UnmarshalJsonStr(raw, &entry) != nil {
		return false
	}
	code, message := entry.Error.Code, entry.Error.Message
	switch status {
	case http.StatusInternalServerError:
		return code == "task_request_failed" &&
			strings.HasPrefix(message, "素材上传凭据申请被拒绝（HTTP 403）")
	case http.StatusForbidden:
		return code == "permission_denied" && strings.Contains(message, "no access to model")
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return (code == "invalid_request" && (strings.Contains(message, "该模型不支持参考视频") ||
			strings.Contains(message, "本站已不再接收请求内携带的参考文件"))) ||
			strings.HasPrefix(message, "Unsupported video parameter: ") ||
			strings.HasPrefix(message, "This model requires referencing uploaded ") ||
			strings.HasPrefix(message, "参数 duration 的值不受当前模型支持")
	}
	return false
}

// Only explicit, structured rejection evidence can resolve uncertainty.
func studioCapturedResponseError(job *model.StudioJob, status int) (string, bool) {
	file, err := os.Open(service.VideoStudioJobPath(job.ID, "response.bin"))
	if err != nil {
		return "", false
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 16385))
	if err != nil || len(data) > 16384 {
		return "", false
	}
	var envelope struct {
		Code    string          `json:"code"`
		Error   json.RawMessage `json:"error"`
		Message json.RawMessage `json:"message"`
		Detail  json.RawMessage `json:"detail"`
	}
	if common.Unmarshal(data, &envelope) != nil ||
		(envelope.Code == "" && common.JsonRawMessageToString(envelope.Error) == "" &&
			common.JsonRawMessageToString(envelope.Detail) == "") {
		return "", false
	}
	if status == 0 {
		if saved, err := os.ReadFile(service.VideoStudioJobPath(job.ID, "relay-status")); err == nil {
			status, err = strconv.Atoi(string(saved))
			if err != nil || status < 100 || status > 599 {
				return "", true
			}
		}
	}
	// The task relay wraps upstream errors, including model_not_found with
	// HTTP 503. Inspect that wrapper; unknown server errors remain ambiguous.
	wrappedVideo := job.Kind == "video" && envelope.Code == "fail_to_fetch_task"
	var nested string
	// Only recognized, explicit rejections are terminal. A generic 503 or
	// transport timeout is not evidence that the provider declined a job.
	var explicit struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	providerError := envelope.Error
	if wrappedVideo {
		var inner struct {
			Error json.RawMessage `json:"error"`
		}
		if common.Unmarshal(envelope.Message, &nested) == nil && common.Unmarshal([]byte(nested), &inner) == nil {
			providerError = inner.Error
			if len(providerError) == 0 && status == http.StatusBadRequest {
				providerError = []byte(nested)
			}
		}
	}
	if common.Unmarshal(providerError, &explicit) == nil {
		switch {
		case job.Kind == "image" && status == http.StatusBadGateway && explicit.Code == "empty_response" &&
			strings.HasPrefix(explicit.Message, "upstream returned no generated image"):
			return "upstream returned no generated image", true
		case job.Kind == "image" && status == http.StatusBadGateway && explicit.Code == "studio_image_provider_error":
			return studioImageRejected, true
		case job.Kind == "image" && explicit.Code == "studio_image_rejected" &&
			(status == 400 || status == 403 || status == 404 || status == 405 || status == 413 || status == 422):
			return studioImageRejected, true
		case job.Kind == "image" && status == 413 && (explicit.Code == "request_body_too_large" || explicit.Code == "request_too_large"):
			return "HTTP 413", true
		case job.Kind == "image" && status == http.StatusUnavailableForLegalReasons && explicit.Code == "studio_image_451":
			return studioImage451Failure, true
		case wrappedVideo && status == http.StatusBadRequest && studioResolutionRejected.MatchString(explicit.Message):
			resolution := studioResolutionRejected.FindStringSubmatch(explicit.Message)[1]
			return "上游不支持本次选择的分辨率 " + resolution + "，请切换分辨率或模型。", true
		case wrappedVideo && status == http.StatusBadRequest &&
			strings.HasPrefix(explicit.Message, "This model requires referencing uploaded images in prompt using @image1"):
			return "模型要求用 @image1 等标记引用上传的参考图，本次提交已被拒绝。", true
		case wrappedVideo && status == http.StatusBadRequest &&
			(strings.HasPrefix(explicit.Message, "This model requires referencing uploaded videos in prompt using @video1") ||
				strings.HasPrefix(explicit.Message, "This model requires referencing uploaded audios in prompt using @audio1")):
			return "模型要求在提示词中用 @video1 或 @audio1 引用对应素材，本次提交已被拒绝。", true
		case wrappedVideo && status == http.StatusBadRequest && explicit.Code == "invalid_request" &&
			studioVideoRatioRejection.MatchString(explicit.Message):
			return "模型不接受所选画幅比例，请改用自动比例或切换模型。", true
		case wrappedVideo && status == http.StatusBadRequest && explicit.Code == "invalid_request" &&
			strings.HasPrefix(explicit.Message, "本站已不再接收请求内携带的参考文件") &&
			strings.Contains(explicit.Message, "/v1/videos/uploads"):
			return "参考文件提交方式不受支持，视频任务未被接受。请重新生成。", true
		case job.Kind == "video" && status == http.StatusBadRequest &&
			explicit.Code == "invalid_request" &&
			strings.HasPrefix(explicit.Message, "input_reference \u53ea\u80fd\u63d0\u4f9b\u4e00\u4e2a\u9996\u5e27") &&
			strings.Contains(explicit.Message, "\u591a\u56fe\u8bf7\u4f7f\u7528 images"):
			return "\u53c2\u8003\u56fe\u53c2\u6570\u683c\u5f0f\u4e0d\u5339\u914d\uff1a\u9996\u5e27\u53ea\u80fd\u4e00\u5f20\uff0c\u591a\u56fe\u8bf7\u4f7f\u7528\u591a\u56fe\u53c2\u8003\u3002\u4efb\u52a1\u672a\u88ab\u63a5\u53d7\u3002", true
		case job.Kind == "video" && status == http.StatusBadRequest &&
			explicit.Code == "invalid_request" && strings.HasPrefix(explicit.Message, "prompt must contain 1 to 5000 characters"):
			return "提示词不能超过 5000 个字符，请缩短后重新提交。", true
		case job.Kind == "video" && status == http.StatusBadRequest &&
			(strings.Contains(explicit.Message, "invalid JSON request body") || explicit.Message == "生成请求 JSON 无效。"):
			return "视频请求格式与渠道接口不匹配，任务未被接受。", true
		case job.Kind == "video" && status == http.StatusNotFound && explicit.Message == "video model is not available":
			return "所选视频模型在该渠道不可用，请更换模型。", true
		case job.Kind == "image" && status == http.StatusServiceUnavailable && explicit.Message == "No available compatible accounts":
			return "渠道当前没有兼容此模型的生图账号。", true
		case status == 503 && explicit.Code == "no_eligible_account":
			return "渠道当前没有可用的生成容量，请稍后重试。", true
		case status == 400 && (explicit.Code == "request_body_format" || strings.HasPrefix(explicit.Message, "unsupported sd25 video parameter")):
			return "渠道拒绝了提交参数，任务未被接受。", true
		case status == 400 && explicit.Code == "invalid_request" && strings.HasPrefix(explicit.Message, "Invalid task protocol request"):
			return "渠道不接受本次任务的请求格式。", true
		case status == 451 && strings.Contains(strings.ToLower(explicit.Message), "filtered"):
			return "渠道内容审核未通过。", true
		}
	}
	if wrappedVideo && studioVideoRejection(status, nested) {
		return "video request rejected", true
	}
	if (status >= 500 && !(wrappedVideo && status == http.StatusServiceUnavailable)) || (status != 0 && status < 400) {
		return "", true
	}
	// Legacy video receipts have no HTTP marker, but their submission wrapper
	// and known rejection code together provide explicit non-acceptance.
	for depth := 0; depth < 5; depth++ {
		switch envelope.Code {
		case "task_not_found":
			if wrappedVideo && status == http.StatusNotFound && strings.Contains(common.JsonRawMessageToString(envelope.Message), "not available for this group") {
				return "所选视频模型当前不在上游分组中。", true
			}
		case "request_conflict":
			if wrappedVideo && status == http.StatusConflict && strings.Contains(common.JsonRawMessageToString(envelope.Message), "没货啦") {
				return "上游当前没有该视频模型的可用容量。", true
			}
		case "content_policy_violation":
			if job.Kind == "image" && status == http.StatusBadRequest {
				return studioImagePolicyFailure, true
			}
		case "insufficient_user_quota":
			if !wrappedVideo && (status == http.StatusForbidden || status == http.StatusPaymentRequired) {
				if reason := studioStationFailureMessage(status, common.JsonRawMessageToString(envelope.Message)); reason != "" {
					return reason, true
				}
				return "余额不足，请充值后重试。", true
			}
			if wrappedVideo && status == http.StatusForbidden {
				return "上游渠道余额不足，无法受理本次视频任务。", true
			}
			if job.Kind == "video" && (status == http.StatusPaymentRequired || (status == 0 && wrappedVideo)) {
				return "upstream account has insufficient quota for this video request", true
			}
		case "model_not_found":
			if job.Kind == "video" && (status == http.StatusBadRequest || status == http.StatusNotFound ||
				(wrappedVideo && (status == 0 || status == http.StatusServiceUnavailable))) {
				return "selected video model is unavailable upstream", true
			}
		}
		if job.Kind == "video" && (status == http.StatusBadRequest || status == http.StatusUnprocessableEntity || (status == 0 && wrappedVideo)) {
			var detail string
			if common.Unmarshal(envelope.Detail, &detail) == nil &&
				strings.Contains(detail, "duration/seconds=") &&
				strings.Contains(detail, "\u4e0d\u652f\u6301\u65f6\u957f") &&
				strings.Contains(detail, "\u53ef\u7528\u503c") {
				return "selected video model does not support the requested duration", true
			}
		}
		next := envelope.Error
		if common.JsonRawMessageToString(next) == "" && envelope.Code == "fail_to_fetch_task" {
			next = envelope.Message
		}
		if len(next) == 0 {
			break
		}
		if common.GetJsonType(next) == "string" {
			var text string
			if common.Unmarshal(next, &text) != nil {
				break
			}
			next = []byte(text)
		}
		envelope.Code, envelope.Error, envelope.Message, envelope.Detail = "", nil, nil, nil
		if common.Unmarshal(next, &envelope) != nil {
			break
		}
	}
	return "", true
}

var studioVideoRatioRejection = regexp.MustCompile(`(?i)^(?:(?:aspect_ratio|ratio|画幅比例|宽高比).{0,70}(?:must be|not supported|unsupported|invalid|不支持|无效|必须|仅支持)|(?:invalid|unsupported) (?:video )?(?:aspect[_ ]ratio|ratio)\b)`)
var studioResolutionRejected = regexp.MustCompile(`^unsupported resolution "([0-9]{1,4}[pPkK])"$`)

func studioAccountQuotaRejected(source io.Reader) bool {
	var reply struct {
		Code  string `json:"code"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	return common.DecodeJson(source, &reply) == nil &&
		(reply.Code == string(types.ErrorCodeInsufficientUserQuota) || reply.Error.Code == string(types.ErrorCodeInsufficientUserQuota))
}

// studioSubmissionRejection explains a rejected submission instead of discarding
// the cause. A guard rejection never reaches the upstream, so "generation request
// was rejected" alone made a refused submission look like an upstream failure.
// The stable prefix stays first because both clients already recognize it.
func studioSubmissionRejection(body *os.File, writer *studioResponseFile) (string, bool) {
	const prefix = "generation request was rejected"
	if writer.err != nil {
		return prefix + ": " + studioDetailText(writer.err.Error()), false
	}
	detail := studioResponseDetail(body)
	if station := studioStationFailureMessage(writer.status, detail); station != "" {
		return station, true
	}
	if detail == "" {
		return fmt.Sprintf("%s (HTTP %d)", prefix, writer.status), false
	}
	return fmt.Sprintf("%s (HTTP %d): %s", prefix, writer.status, detail), false
}

// studioResponseDetail returns the human readable part of the captured reply.
func studioResponseDetail(body *os.File) string {
	if _, err := body.Seek(0, io.SeekStart); err != nil {
		return ""
	}
	raw, err := io.ReadAll(io.LimitReader(body, 16384))
	if err != nil || len(raw) == 0 {
		return ""
	}
	var payload map[string]any
	if common.DecodeJson(bytes.NewReader(raw), &payload) != nil {
		return studioDetailText(string(raw))
	}
	var candidates []any
	if nested, ok := payload["error"].(map[string]any); ok {
		candidates = append(candidates, nested["message"])
	}
	candidates = append(candidates, payload["message"])
	for _, candidate := range candidates {
		if text, ok := candidate.(string); ok && strings.TrimSpace(text) != "" {
			return studioDetailText(text)
		}
	}
	return ""
}

// studioDetailText keeps job.Error on one line with a bounded length.
func studioDetailText(text string) string {
	words := strings.Fields(text)
	runes := []rune(strings.Join(words, " "))
	if len(runes) > 240 {
		return string(runes[:240]) + "…"
	}
	return string(runes)
}

// studioStationFailureMessage returns the Chinese text for failures this site
// decided on, so users can act on them instead of reading 请联系站长. A failure
// produced by the upstream stays as captured: the client translates it and keeps
// the original above the translation.
func studioStationFailureMessage(status int, detail string) string {
	lower := strings.ToLower(detail)
	switch {
	case strings.Contains(lower, "insufficient_user_quota") || strings.Contains(detail, "预扣费额度失败"):
		if amounts := studioMoneyAmounts(detail); len(amounts) == 2 {
			return fmt.Sprintf("余额不足，本次需要 %s，当前剩余 %s，请充值后重试。", amounts[1], amounts[0])
		}
		return "余额不足，请充值后重试。"
	case strings.Contains(lower, "model_not_found"):
		return "该模型已经下架，暂时无法使用，请更换其他模型。"
	case strings.Contains(lower, "no available channel"):
		return "该模型当前不可用，请稍后再试或更换其他模型。"
	case strings.Contains(detail, "请求体格式无法解析") || strings.Contains(lower, "invalid json request body"):
		return "请求格式不符合该模型的接口要求，请重新填写参数后重试。"
	case status == http.StatusUnavailableForLegalReasons || strings.Contains(lower, "prohibited use policy"):
		return "状态码 451：内容被上游安全策略拦截（违反 Google 生成式 AI 禁止使用政策）。被拦截的结果不计费，请修改提示词后重试。"
	}
	return ""
}

// studioMoneyAmounts extracts the money values in the order the reply mentions
// them, keeping the currency symbol and rounding half-up to cents.
func studioMoneyAmounts(text string) []string {
	matches := studioMoneyPattern.FindAllStringSubmatch(text, 2)
	amounts := make([]string, 0, len(matches))
	for _, match := range matches {
		rounded, ok := studioRoundCents(match[2])
		if !ok {
			continue
		}
		amounts = append(amounts, match[1]+rounded)
	}
	return amounts
}

// studioRoundCents rounds a decimal string half-up to two digits. It works on
// the digits so 34.425 becomes 34.43 instead of the 34.42 a float would give.
func studioRoundCents(value string) (string, bool) {
	parts := strings.SplitN(value, ".", 2)
	whole := parts[0]
	fraction := ""
	if len(parts) == 2 {
		fraction = parts[1]
	}
	cents := 0
	for i := 0; i < 2; i++ {
		cents *= 10
		if i >= len(fraction) {
			continue
		}
		digit := int(fraction[i] - '0')
		if digit < 0 || digit > 9 {
			return "", false
		}
		cents += digit
	}
	if len(fraction) > 2 && fraction[2] >= '5' {
		cents++
	}
	if cents >= 100 {
		cents -= 100
		units, err := strconv.Atoi(whole)
		if err != nil {
			return "", false
		}
		whole = strconv.Itoa(units + 1)
	}
	return fmt.Sprintf("%s.%02d", whole, cents), true
}

var studioMoneyPattern = regexp.MustCompile(`([¥$＄￥])\s?([0-9]+(?:\.[0-9]+)?)`)

type studioImageItem struct {
	URL           string `json:"url"`
	Base64        string `json:"b64_json"`
	RevisedPrompt string `json:"revised_prompt,omitempty"`
}

func studioImageAssetsReady(id string) bool {
	file, err := os.Open(service.VideoStudioJobPath(id, "result.json"))
	if err != nil {
		return false
	}
	defer file.Close()
	var result struct {
		Data []studioImageItem `json:"data"`
	}
	if common.DecodeJson(file, &result) != nil || len(result.Data) == 0 || len(result.Data) > dto.MaxImageN {
		return false
	}
	for index, item := range result.Data {
		if item.Base64 != "" || item.URL != videoStudioPrefix+"/jobs/"+id+"/assets/"+strconv.Itoa(index) {
			return false
		}
		info, err := os.Lstat(service.VideoStudioJobPath(id, "image-"+strconv.Itoa(index)))
		if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
			return false
		}
	}
	return true
}

func storeStudioImageResult(job *model.StudioJob, source io.Reader) error {
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := common.DecodeJson(source, &envelope); err != nil {
		return err
	}
	var response struct {
		Data []studioImageItem `json:"data"`
	}
	if common.GetJsonType(envelope.Data) == "object" {
		response.Data = make([]studioImageItem, 1)
		if err := common.Unmarshal(envelope.Data, &response.Data[0]); err != nil {
			return err
		}
	} else if err := common.Unmarshal(envelope.Data, &response.Data); err != nil {
		return err
	}
	envelope.Data = nil
	// Keep both output formats in their original order. The relay calculates
	// billable count separately, since matching URL/base64 pairs can be split.
	items := response.Data[:0]
	for _, item := range response.Data {
		if strings.TrimSpace(item.URL) != "" || strings.TrimSpace(item.Base64) != "" {
			items = append(items, item)
		}
	}
	response.Data = items
	if len(response.Data) == 0 || len(response.Data) > dto.MaxImageN {
		return errors.New("invalid image count in generation response")
	}
	limit := int64(constant.MaxFileDownloadMB) * 1024 * 1024
	for i := range response.Data {
		item := &response.Data[i]
		name := fmt.Sprintf("image-%d", i)
		if item.Base64 != "" {
			if err := service.StoreStudioFile(job.ID, name, base64.NewDecoder(base64.StdEncoding, strings.NewReader(item.Base64)), limit); err != nil {
				return err
			}
		} else if strings.HasPrefix(item.URL, "data:image/") {
			parts := strings.SplitN(item.URL, ",", 2)
			if len(parts) != 2 || !strings.HasSuffix(parts[0], ";base64") {
				return errors.New("unsupported image data URL")
			}
			if err := service.StoreStudioFile(job.ID, name, base64.NewDecoder(base64.StdEncoding, strings.NewReader(parts[1])), limit); err != nil {
				return err
			}
		} else {
			response, err := service.DoDownloadRequest(item.URL, "video studio image result")
			if err != nil {
				// A transport error can contain the complete signed URL.
				return errors.New("image result download failed")
			}
			if err := service.StoreStudioImageResponse(job.ID, name, response, limit); err != nil {
				return err
			}
		}
		item.URL = videoStudioPrefix + "/jobs/" + job.ID + "/assets/" + fmt.Sprint(i)
		item.Base64 = ""
	}
	data, err := common.Marshal(response)
	if err != nil {
		return err
	}
	return service.StoreStudioFile(job.ID, "result.json", bytes.NewReader(data), 0)
}

// Task.FailReason may contain private provider details. StudioJob.Error is
// returned directly to clients, including when an interrupted job is recovered.
func studioTaskFailureMessage(reason string) string {
	lower := strings.ToLower(reason)
	if strings.Contains(lower, "timed out") || strings.Contains(lower, "timeout") || strings.Contains(reason, "超时") {
		return "video generation timed out"
	}
	if public := studioPublicFailureReason("video", reason); public != "" {
		return public
	}
	return "video generation failed"
}

func syncStudioVideoResult(ctx context.Context, job *model.StudioJob, task *model.Task) error {
	if task.Status == model.TaskStatusFailure {
		job.Status, job.Error = model.StudioJobFailed, studioTaskFailureMessage(task.FailReason)
		return nil
	}
	if task.Status != model.TaskStatusSuccess {
		return nil
	}
	file, err := os.CreateTemp(service.VideoStudioJobPath(job.ID, ""), ".video-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	writer := &studioResponseFile{file: file, header: make(http.Header), limit: service.StudioRelayResponseLimit(job.Kind == "image")}
	router := gin.New()
	router.GET("/videos/:task_id/content", func(c *gin.Context) {
		c.Set("id", job.UserID)
		VideoProxy(c)
		if writer.err == nil && c.Errors.Last() != nil {
			writer.err = c.Errors.Last().Err
		}
	})
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "/videos/"+job.TaskID+"/content", nil)
	if err != nil {
		return err
	}
	router.ServeHTTP(writer, request)
	if writer.err != nil {
		return writer.err
	}
	if writer.status != http.StatusOK {
		return fmt.Errorf("video content returned %d", writer.status)
	}
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if info.Size() == 0 {
		return errors.New("empty video result")
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), service.VideoStudioJobPath(job.ID, "video")); err != nil {
		return err
	}
	job.Status, job.Error = model.StudioJobSucceeded, ""
	return nil
}
