package sora

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel"
	taskcommon "github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
	"github.com/pkg/errors"
)

// ============================
// Request / Response structures
// ============================

type ContentItem struct {
	Type     string    `json:"type"`                // "text" or "image_url"
	Text     string    `json:"text,omitempty"`      // for text type
	ImageURL *ImageURL `json:"image_url,omitempty"` // for image_url type
}

type ImageURL struct {
	URL string `json:"url"`
}

type responseTask struct {
	ResultURLs         []string        `json:"result_urls,omitempty"`
	ID                 string          `json:"id"`
	TaskID             string          `json:"task_id,omitempty"` //兼容旧接口
	Object             string          `json:"object"`
	Model              string          `json:"model"`
	Status             string          `json:"status"`
	Progress           any             `json:"progress"`
	CreatedAt          int64           `json:"created_at"`
	CompletedAt        int64           `json:"completed_at,omitempty"`
	ExpiresAt          int64           `json:"expires_at,omitempty"`
	Seconds            json.RawMessage `json:"seconds,omitempty"`
	Size               string          `json:"size,omitempty"`
	RemixedFromVideoID string          `json:"remixed_from_video_id,omitempty"`
	Error              *struct {
		Message string `json:"message"`
		Code    string `json:"code"`
	} `json:"error,omitempty"`
}

// ============================
// Adaptor implementation
// ============================

type TaskAdaptor struct {
	taskcommon.BaseBilling
	ChannelType int
	apiKey      string
	baseURL     string
}

var (
	_ channel.TaskAdaptor          = (*TaskAdaptor)(nil)
	_ channel.OpenAIVideoConverter = (*TaskAdaptor)(nil)
)

func (a *TaskAdaptor) Init(info *relaycommon.RelayInfo) {
	a.ChannelType = info.ChannelType
	a.baseURL = info.ChannelBaseUrl
	a.apiKey = info.ApiKey
}

func validateRemixRequest(c *gin.Context) *dto.TaskError {
	var req relaycommon.TaskSubmitReq
	if err := common.UnmarshalBodyReusable(c, &req); err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}
	if strings.TrimSpace(req.Prompt) == "" {
		return service.TaskErrorWrapperLocal(fmt.Errorf("field prompt is required"), "invalid_request", http.StatusBadRequest)
	}
	// 存储原始请求到 context，与 ValidateMultipartDirect 路径保持一致
	c.Set("task_request", req)
	return nil
}

func (a *TaskAdaptor) ValidateRequestAndSetAction(c *gin.Context, info *relaycommon.RelayInfo) (taskErr *dto.TaskError) {
	c.Set(zenveoFieldsKey, nil)
	c.Set(model.ZenveoVideoQuoteContextKey, nil)
	c.Set(gwayBillingKey, nil)
	c.Set(model.GwayVideoQuoteContextKey, nil)
	if previous, _ := c.Get(heyRouteBillingKey); previous != nil {
		c.Set(heyRouteBillingKey, nil)
	}
	c.Set(zbcSubmissionKey, nil)
	if a.isZenveo() {
		return a.validateZenveoRequest(c, info)
	}
	if a.isGway() {
		return a.validateGwayRequest(c, info)
	}
	if a.isHeyRoute() {
		return a.validateHeyRouteRequest(c, info)
	}
	if info.Action == constant.TaskActionRemix {
		return validateRemixRequest(c)
	}
	if isZBCVideoRoute(info) && !(strings.HasSuffix(info.OriginModelName, "-zy") &&
		strings.HasPrefix(c.GetHeader("Content-Type"), "multipart/form-data")) {
		if err := validateZBCVideoSubmission(c, info); err != nil {
			return err
		}
		// rc.52 normally maps before validation. The host also calls this
		// idempotent hook when it has to resolve the model afterwards.
		return a.ValidateMappedTask(c, info)
	}
	if err := relaycommon.ValidateMultipartDirect(c, info); err != nil {
		return err
	}
	// The shared validator checks duration first; the multiplier below uses
	// seconds first. A valid duration must not mask an invalid seconds field.
	req, err := relaycommon.GetTaskRequest(c)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}
	if req.Seconds != "" {
		seconds, err := strconv.Atoi(req.Seconds)
		if err != nil || seconds < 1 || seconds > relaycommon.MaxTaskDurationSeconds || (req.Duration != 0 && req.Duration != seconds) {
			return service.TaskErrorWrapperLocal(fmt.Errorf("seconds must be between 1 and %d and match duration", relaycommon.MaxTaskDurationSeconds), "invalid_seconds", http.StatusBadRequest)
		}
	}
	return nil
}

// EstimateBilling 根据用户请求的 seconds 和 size 计算 OtherRatios。
func (a *TaskAdaptor) EstimateBilling(c *gin.Context, info *relaycommon.RelayInfo) map[string]float64 {
	if value, _ := c.Get(model.ZenveoVideoQuoteContextKey); value != nil {
		return nil
	}
	if value, _ := c.Get(gwayBillingKey); value != nil {
		billing := value.(gwayVideoBilling)
		if billing.Quote != nil {
			return nil // The synchronized quote is already a complete charge.
		}
		return map[string]float64{
			"quantity":   float64(billing.Quantity),
			"resolution": billing.UnitPrice / info.PriceData.ModelPrice,
		}
	}
	if value, _ := c.Get(heyRouteBillingKey); value != nil {
		billing := value.(heyRouteBilling)
		return map[string]float64{
			"seconds":    float64(billing.Seconds),
			"resolution": billing.UnitPrice / info.PriceData.ModelPrice,
		}
	}
	// remix 路径的 OtherRatios 已在 ResolveOriginTask 中设置
	if info.Action == constant.TaskActionRemix {
		return nil
	}

	// The generic duration/size multipliers do not apply to a flat catalog price.
	if info.PriceData.UsePrice && model.DB != nil {
		for _, price := range model.GetPricing() {
			if price.ModelName == info.OriginModelName && price.VideoPricing != nil && price.VideoPricing.Unit == "request" {
				return nil
			}
		}
	}

	req, err := relaycommon.GetTaskRequest(c)
	if err != nil {
		return nil
	}

	seconds, _ := strconv.Atoi(req.Seconds)
	if seconds == 0 {
		seconds = req.Duration
	}
	if seconds <= 0 {
		seconds = 4
	}

	size := req.Size
	if size == "" {
		size = "720x1280"
	}

	ratios := map[string]float64{
		"seconds": float64(seconds),
		"size":    1,
	}
	if size == "1792x1024" || size == "1024x1792" {
		ratios["size"] = 1.666667
		return taskcommon.VideoBillingRatios(info, ratios, map[string][2]int64{"size": {5, 3}})
	}
	return taskcommon.VideoBillingRatios(info, ratios)
}

func (a *TaskAdaptor) BuildRequestURL(info *relaycommon.RelayInfo) (string, error) {
	if info.Action == constant.TaskActionRemix {
		return fmt.Sprintf("%s/v1/videos/%s/remix", a.baseURL, info.OriginTaskID), nil
	}
	return fmt.Sprintf("%s/v1/videos", a.baseURL), nil
}

// BuildRequestHeader sets required headers.
func (a *TaskAdaptor) BuildRequestHeader(c *gin.Context, req *http.Request, info *relaycommon.RelayInfo) error {
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	req.Header.Set("Content-Type", c.Request.Header.Get("Content-Type"))
	if isZBCVideoRoute(info) {
		if info.PublicTaskID == "" {
			return fmt.Errorf("ZBC video submission is missing its operation ID")
		}
		req.Header.Set("Idempotency-Key", info.PublicTaskID)
		if submission, _ := c.Get(zbcSubmissionKey); submission != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		return nil
	}
	if value, _ := c.Get(zenveoFieldsKey); value != nil {
		req.Header.Set("Content-Type", "application/json")
		return nil
	}
	if value, _ := c.Get(gwayBillingKey); value != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return nil
}

func (a *TaskAdaptor) BuildRequestBody(c *gin.Context, info *relaycommon.RelayInfo) (io.Reader, error) {
	if value, _ := c.Get(zenveoFieldsKey); value != nil {
		return a.buildZenveoVideoBody(c, info, value.(map[string]any))
	}
	if value, _ := c.Get(gwayBillingKey); value != nil {
		return a.buildGwayRequestBody(c, info, value.(gwayVideoBilling))
	}
	if value, _ := c.Get(zbcSubmissionKey); value != nil {
		return a.buildZBCVideoBody(c, info, value.(*zbcVideoSubmission))
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return nil, errors.Wrap(err, "get_request_body_failed")
	}
	cachedBody, err := storage.Bytes()
	if err != nil {
		return nil, errors.Wrap(err, "read_body_bytes_failed")
	}
	contentType := c.GetHeader("Content-Type")

	if strings.HasPrefix(contentType, "application/json") {
		var bodyMap map[string]any
		if err := common.Unmarshal(cachedBody, &bodyMap); err == nil {
			bodyMap["model"] = info.UpstreamModelName
			if value, _ := c.Get(heyRouteBillingKey); value != nil {
				billing := value.(heyRouteBilling)
				bodyMap["seconds"] = strconv.Itoa(billing.Seconds)
				delete(bodyMap, "duration")
				if billing.Resolution != "" {
					bodyMap["resolution"] = billing.Resolution
				}
			}
			if newBody, err := common.Marshal(bodyMap); err == nil {
				return bytes.NewReader(newBody), nil
			}
		}
		return bytes.NewReader(cachedBody), nil
	}

	if strings.Contains(contentType, "multipart/form-data") {
		formData, err := common.ParseMultipartFormReusable(c)
		if err != nil {
			return bytes.NewReader(cachedBody), nil
		}
		var buf bytes.Buffer
		writer := multipart.NewWriter(&buf)
		writer.WriteField("model", info.UpstreamModelName)
		value, _ := c.Get(heyRouteBillingKey)
		billing, heyRoute := value.(heyRouteBilling)
		if heyRoute {
			writer.WriteField("seconds", strconv.Itoa(billing.Seconds))
			if billing.Resolution != "" {
				writer.WriteField("resolution", billing.Resolution)
			}
		}
		for key, values := range formData.Value {
			// Studio's mode selector is not a field in this model's multipart API.
			if key == "mode" && isZBCVideoRoute(info) && (info.UpstreamModelName == "sd-2.5-fullblood-zy" ||
				info.UpstreamModelName == "sd-2.5-fullblood-line1-zy" || info.UpstreamModelName == "sd-2.5-fullblood-line2-zy") {
				continue
			}
			if key == "model" || (heyRoute && (key == "seconds" || key == "duration" || key == "resolution")) {
				continue
			}
			for _, v := range values {
				writer.WriteField(key, v)
			}
		}
		for fieldName, fileHeaders := range formData.File {
			for _, fh := range fileHeaders {
				f, err := fh.Open()
				if err != nil {
					continue
				}
				ct := fh.Header.Get("Content-Type")
				if ct == "" || ct == "application/octet-stream" {
					buf512 := make([]byte, 512)
					n, _ := io.ReadFull(f, buf512)
					ct = http.DetectContentType(buf512[:n])
					// Re-open after sniffing so the full content is copied below
					f.Close()
					f, err = fh.Open()
					if err != nil {
						continue
					}
				}
				h := make(textproto.MIMEHeader)
				h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, fieldName, fh.Filename))
				h.Set("Content-Type", ct)
				part, err := writer.CreatePart(h)
				if err != nil {
					f.Close()
					continue
				}
				io.Copy(part, f)
				f.Close()
			}
		}
		writer.Close()
		c.Request.Header.Set("Content-Type", writer.FormDataContentType())
		return &buf, nil
	}

	return common.NewReplayableBodyReader(storage), nil
}

// DoRequest delegates to common helper.
func (a *TaskAdaptor) DoRequest(c *gin.Context, info *relaycommon.RelayInfo, requestBody io.Reader) (*http.Response, error) {
	return channel.DoTaskApiRequest(a, c, info, requestBody)
}

// The host owns the response body and presents ClientResponse only after it
// has persisted the task and settled the reservation.
func (a *TaskAdaptor) ParseResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (*channel.TaskSubmitResponse, *dto.TaskError) {
	// RelayTaskSubmit only hands us accepted (2xx) responses. A broken reply
	// does not mean it is safe to submit another generation.
	invalid := func(err error, code string) *dto.TaskError {
		taskErr := service.TaskErrorWrapper(err, code, http.StatusBadGateway, common.UpstreamAddresses(c)...)
		taskErr.NoRetry = true
		return taskErr
	}
	if resp == nil || resp.Body == nil {
		return nil, invalid(errors.New("empty video submission response"), "invalid_response")
	}
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, invalid(err, "read_response_body_failed")
	}
	var dResp responseTask
	if err := common.Unmarshal(responseBody, &dResp); err != nil {
		return nil, invalid(errors.New("invalid video submission JSON"), "unmarshal_response_body_failed")
	}
	upstreamID := strings.TrimSpace(dResp.ID)
	if upstreamID == "" {
		upstreamID = strings.TrimSpace(dResp.TaskID)
	}
	if upstreamID == "" {
		return nil, invalid(errors.New("task_id is empty"), "invalid_response")
	}
	if info == nil || info.TaskRelayInfo == nil || info.PublicTaskID == "" {
		return nil, invalid(errors.New("missing public video task ID"), "invalid_response")
	}
	result := &channel.TaskSubmitResponse{UpstreamTaskID: upstreamID, TaskData: responseBody}
	if state := dResp.taskInfo(); state.Status == model.TaskStatusSuccess || state.Status == model.TaskStatusFailure {
		result.Immediate = state
	}
	dResp.ID, dResp.TaskID = info.PublicTaskID, info.PublicTaskID
	if dResp.Progress == nil {
		dResp.Progress = 0
	}
	result.ClientResponse = dResp
	return result, nil
}

func (a *TaskAdaptor) FetchTask(baseURL, key string, task *model.Task, proxy string) (*http.Response, error) {
	if task == nil {
		return nil, errors.New("missing video task")
	}
	taskID := strings.TrimSpace(task.GetUpstreamTaskID())
	if taskID == "" || taskID == "." || taskID == ".." {
		return nil, fmt.Errorf("invalid task_id")
	}
	uri := strings.TrimRight(baseURL, "/") + "/v1/videos/" + url.PathEscape(taskID)

	req, err := http.NewRequest(http.MethodGet, uri, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", "Bearer "+key)

	client, err := service.GetHttpClientWithProxy(proxy)
	if err != nil {
		return nil, fmt.Errorf("new proxy http client failed: %w", err)
	}
	return client.Do(req)
}

func (a *TaskAdaptor) GetModelList() []string {
	return ModelList
}

func (a *TaskAdaptor) GetChannelName() string {
	return ChannelName
}

func (a *TaskAdaptor) ParseTaskResult(_ *model.Task, _ *http.Response, respBody []byte) (*relaycommon.TaskInfo, error) {
	// The poller already read the body and classified HTTP failures.
	var resTask responseTask
	if err := common.Unmarshal(respBody, &resTask); err != nil {
		return nil, errors.Wrap(err, "unmarshal task result failed")
	}
	return resTask.taskInfo(), nil
}

func (resTask responseTask) taskInfo() *relaycommon.TaskInfo {
	taskResult := &relaycommon.TaskInfo{}
	switch resTask.Status {
	case "queued", "pending":
		taskResult.Status = model.TaskStatusQueued
	case "processing", "in_progress":
		taskResult.Status = model.TaskStatusInProgress
	case "completed":
		taskResult.Status = model.TaskStatusSuccess
		taskResult.Progress = taskcommon.ProgressComplete
		if len(resTask.ResultURLs) > 0 {
			taskResult.Url = resTask.ResultURLs[0]
		}
	case "failed", "cancelled", "canceled":
		taskResult.Status = model.TaskStatusFailure
		taskResult.Progress = taskcommon.ProgressComplete
		if resTask.Error != nil && resTask.Error.Message != "" {
			taskResult.Reason = resTask.Error.Message
		} else {
			taskResult.Reason = "task failed"
		}
	}
	// Progress may be fractional or textual; neither should block a status update.
	if progress, ok := resTask.Progress.(float64); taskResult.Progress == "" && ok && progress > 0 && progress < 100 {
		taskResult.Progress = fmt.Sprintf("%g%%", progress)
	}
	return taskResult
}

func (a *TaskAdaptor) ConvertToOpenAIVideo(task *model.Task) ([]byte, error) {
	if task == nil || task.TaskID == "" {
		return nil, errors.New("missing public video task ID")
	}
	// Keep provider extensions and numeric precision, but never expose either
	// upstream ID field or rewrite the stored response used for polling.
	var fields map[string]json.RawMessage
	if len(task.Data) != 0 {
		if err := common.Unmarshal(task.Data, &fields); err != nil {
			return nil, errors.Wrap(err, "unmarshal video task failed")
		}
	}
	if fields == nil {
		video := task.ToOpenAIVideo()
		video.TaskID = task.TaskID
		return common.Marshal(video)
	}
	id, err := common.Marshal(task.TaskID)
	if err != nil {
		return nil, err
	}
	fields["id"], fields["task_id"] = id, id
	return common.Marshal(fields)
}
