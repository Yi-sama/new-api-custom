package sora

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/yisama/video"
	"github.com/gin-gonic/gin"
)

const zbcSubmissionKey = "zbc_video_submission"
const zbcMultipartMemory = 8 << 20

type zbcVideoBody = video.ZBCBody

type zbcVideoSubmission struct {
	body           zbcVideoBody
	jsonFields     map[string]json.RawMessage
	formFields     map[string][]string
	references     []video.ZBCReference
	preparedModel  string
	preparedPrompt string
}

func isZBCVideoRoute(info *relaycommon.RelayInfo) bool {
	return info.ChannelMeta != nil && model.IsZBCAPIVideoRoute(info.ChannelId, info.ChannelBaseUrl)
}

func validateZBCVideoSubmission(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	submission, err := parseZBCVideoSubmission(c)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_zbc_video_request", http.StatusBadRequest)
	}
	body := &submission.body
	durations, err := model.ZBCAPIVideoTaskDurations(body.Model)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_zbc_video_request", http.StatusBadRequest)
	}
	if !slices.Contains(durations, body.Seconds) {
		return service.TaskErrorWrapperLocal(fmt.Errorf("ZBC video seconds must match this model's supported durations"), "invalid_zbc_video_request", http.StatusBadRequest)
	}
	info.Action = constant.TaskActionTextToVideo
	if body.HasReferences(submission.references) {
		info.Action = constant.TaskActionImageToVideo
	}
	c.Set("task_request", relaycommon.TaskSubmitReq{
		Model: body.Model, Prompt: body.Prompt, Duration: body.Seconds, Images: body.Images,
	})
	c.Set(zbcSubmissionKey, submission)
	return nil
}

func parseZBCVideoSubmission(c *gin.Context) (*zbcVideoSubmission, error) {
	submission := &zbcVideoSubmission{}
	body := &submission.body
	mediaType, _, _ := mime.ParseMediaType(c.GetHeader("Content-Type"))
	switch mediaType {
	case "application/json":
		if err := common.UnmarshalBodyReusable(c, &submission.jsonFields); err != nil {
			return nil, fmt.Errorf("invalid ZBC video JSON: %w", err)
		}
		for key, target := range map[string]any{
			"model": &body.Model, "prompt": &body.Prompt,
			"images": &body.Images, "videos": &body.Videos, "audios": &body.Audios,
		} {
			if raw := submission.jsonFields[key]; len(raw) != 0 {
				if err := common.Unmarshal(raw, target); err != nil {
					return nil, fmt.Errorf("invalid %s field for ZBC video", key)
				}
			}
		}
		var durations []string
		for _, key := range []string{"seconds", "duration"} {
			if raw, ok := submission.jsonFields[key]; ok {
				var seconds string
				if err := common.Unmarshal(raw, &seconds); err != nil {
					seconds = string(raw)
				}
				durations = append(durations, seconds)
			}
		}
		if len(durations) == 0 {
			return nil, errors.New("ZBC video requires seconds or duration")
		}
		if err := body.Normalize(durations[0], relaycommon.MaxTaskDurationSeconds, durations[1:]...); err != nil {
			return nil, err
		}
	case "multipart/form-data":
		if err := c.Request.ParseMultipartForm(zbcMultipartMemory); err != nil {
			return nil, fmt.Errorf("invalid ZBC video form: %w", err)
		}
		submission.formFields = c.Request.MultipartForm.Value
		var err error
		submission.body, submission.references, err = video.ParseZBCForm(c.Request.MultipartForm, relaycommon.MaxTaskDurationSeconds)
		if err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("ZBC video requires JSON or a video form")
	}
	return submission, nil
}

// Validate against the mapped ID before billing and again before any upload.
// Only remove redundant fields from the outgoing copy, never the retry source.
func (s *zbcVideoSubmission) mappedFields(name string) (map[string]json.RawMessage, *dto.TaskError) {
	fields := maps.Clone(s.jsonFields)
	var fixed string
	switch name {
	case "happywan-480-nv", "happywan-720-nv", "happywan-1080-nv":
		hasVideo := s.body.HasVideoReference(s.references)
		// Native JSON also passes through fields outside the typed body.
		for _, key := range []string{"video", "video[]", "videos[]", "reference_video"} {
			switch string(fields[key]) {
			case "", "null", `""`, "[]":
			default:
				hasVideo = true
			}
		}
		if hasVideo {
			return nil, service.TaskErrorWrapperLocal(errors.New("当前模型不支持参考视频，请移除参考视频或选择其他模型。"), "video_invalid_reference", http.StatusBadRequest)
		}
		return fields, nil
	case "sd2.0-gw-jm-mini-480p-lj":
		raw := fields["generate_audio"]
		if (len(raw) != 0 && string(raw) != "null") || len(s.formFields["generate_audio"]) > 0 {
			return nil, service.TaskErrorWrapperLocal(errors.New("当前模型不支持 generate_audio，请移除此参数。"), "invalid_zbc_video_request", http.StatusBadRequest)
		}
		delete(fields, "generate_audio")
		fixed = "480p"
	case "sd2.0-gw-jm-mini-720p-lj":
		fixed = "720p"
	default:
		return fields, nil
	}
	// The model ID fixes resolution. Do not discard a requested orientation
	// or a conflicting size: callers can express orientation via aspect_ratio.
	sizes := s.formFields["size"]
	if raw := fields["size"]; len(raw) != 0 {
		var size string
		if common.Unmarshal(raw, &size) != nil {
			return nil, service.TaskErrorWrapperLocal(errors.New("size must be a string"), "invalid_size", http.StatusBadRequest)
		}
		sizes = []string{size}
	}
	for _, size := range sizes {
		if size = strings.TrimSpace(size); size != "" && !strings.EqualFold(size, fixed) {
			return nil, service.TaskErrorWrapperLocal(fmt.Errorf("当前模型固定为 %s，请移除 size 并使用 aspect_ratio 指定画幅。", fixed), "invalid_size", http.StatusBadRequest)
		}
	}
	delete(fields, "size")
	return fields, nil
}

func (a *TaskAdaptor) ValidateMappedTask(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	value, _ := c.Get(zbcSubmissionKey)
	submission, _ := value.(*zbcVideoSubmission)
	if submission == nil {
		return nil
	}
	if _, err := submission.mappedFields(info.UpstreamModelName); err != nil {
		return err
	}
	if !video.ZBCRequiresMentions(info.UpstreamModelName) {
		return nil
	}
	// Match the single-image fields accepted by ValidateMultipartDirect.
	fields := submission.jsonFields
	if fields["input_reference"] != nil || fields["image"] != nil {
		next := *submission
		for _, key := range []string{"input_reference", "image"} {
			raw := fields[key]
			if len(raw) == 0 {
				continue
			}
			var link string
			if common.Unmarshal(raw, &link) != nil {
				return service.TaskErrorWrapperLocal(video.ErrZBCInvalidImageURL, "video_invalid_reference", http.StatusBadRequest)
			}
			if err := next.body.MergeImageAlias(link); err != nil {
				return service.TaskErrorWrapperLocal(err, "video_invalid_reference", http.StatusBadRequest)
			}
		}
		next.jsonFields = maps.Clone(fields)
		delete(next.jsonFields, "input_reference")
		delete(next.jsonFields, "image")
		if len(next.body.Images) > 0 && len(submission.body.Images) == 0 {
			encoded, err := common.Marshal(next.body.Images)
			if err != nil {
				return service.TaskErrorWrapperLocal(err, "video_invalid_reference", http.StatusBadRequest)
			}
			next.jsonFields["images"] = encoded
			next.preparedModel, next.preparedPrompt = "", ""
			info.Action = constant.TaskActionImageToVideo
			c.Set("task_request", relaycommon.TaskSubmitReq{
				Model: next.body.Model, Prompt: next.body.Prompt, Duration: next.body.Seconds, Images: next.body.Images,
			})
		}
		submission = &next
		c.Set(zbcSubmissionKey, submission)
	}
	_, err := submission.referencePrompt(info.UpstreamModelName)
	return err
}

// Share the materialized prompt between pre-billing validation and serialization.
// Keep the parsed request intact for accounting and for other channel mappings.
func (s *zbcVideoSubmission) referencePrompt(name string) (string, *dto.TaskError) {
	if !video.ZBCRequiresMentions(name) || !s.body.HasReferences(s.references) {
		return s.body.Prompt, nil
	}
	if s.preparedModel == name {
		return s.preparedPrompt, nil
	}
	prompt, err := s.body.StudioPrompt(s.references)
	if err != nil {
		code := "video_invalid_reference"
		if errors.Is(err, video.ErrZBCPromptTooLong) {
			code = "video_prompt_too_long"
		}
		return "", service.TaskErrorWrapperLocal(err, code, http.StatusBadRequest)
	}
	s.preparedModel, s.preparedPrompt = name, prompt
	return prompt, nil
}

func (a *TaskAdaptor) buildZBCVideoBody(c *gin.Context, info *relaycommon.RelayInfo, submission *zbcVideoSubmission) (io.Reader, error) {
	if info.PublicTaskID == "" {
		return nil, fmt.Errorf("ZBC video submission is missing its operation ID")
	}
	body := submission.body
	body.Model = info.UpstreamModelName
	fields, taskErr := submission.mappedFields(body.Model)
	if taskErr != nil {
		return nil, taskErr.Error
	}
	prompt, taskErr := submission.referencePrompt(body.Model)
	if taskErr != nil {
		return nil, taskErr.Error
	}
	body.Prompt = prompt
	if fields != nil {
		// Native JSON callers may send provider fields that the Studio form does not expose.
		if prompt != submission.body.Prompt {
			encoded, err := common.Marshal(body.Prompt)
			if err != nil {
				return nil, err
			}
			fields["prompt"] = encoded
		}
		delete(fields, "duration")
		mappedModel, err := common.Marshal(body.Model)
		if err != nil {
			return nil, err
		}
		fields["model"] = mappedModel
		fields["seconds"] = json.RawMessage(strconv.Itoa(body.Seconds))
		raw, err := common.Marshal(fields)
		return bytes.NewReader(raw), err
	}
	err := body.MapUploads(submission.references, func(file *multipart.FileHeader) (string, error) {
		return a.uploadVideoReference(c, info, file)
	})
	if err != nil {
		return nil, err
	}
	raw, err := common.Marshal(body)
	if err != nil {
		return nil, err
	}
	return bytes.NewReader(raw), nil
}

func (a *TaskAdaptor) uploadVideoReference(c *gin.Context, info *relaycommon.RelayInfo, header *multipart.FileHeader) (string, error) {
	file, err := header.Open()
	if err != nil {
		return "", fmt.Errorf("open video reference: %w", err)
	}
	defer file.Close()

	contentType, _, _ := mime.ParseMediaType(header.Header.Get("Content-Type"))
	if contentType == "" || contentType == "application/octet-stream" {
		var probe [512]byte
		n, err := io.ReadFull(file, probe[:])
		if err != nil && err != io.ErrUnexpectedEOF {
			return "", fmt.Errorf("read video reference: %w", err)
		}
		contentType = http.DetectContentType(probe[:n])
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return "", fmt.Errorf("rewind video reference: %w", err)
		}
	}

	// Stream the file between the multipart headers and trailer instead of buffering the full upload.
	var edge bytes.Buffer
	form := multipart.NewWriter(&edge)
	part := make(textproto.MIMEHeader)
	part.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": "file", "filename": header.Filename}))
	part.Set("Content-Type", contentType)
	if _, err := form.CreatePart(part); err != nil {
		return "", err
	}
	prefix := bytes.Clone(edge.Bytes())
	edge.Reset()
	if err := form.Close(); err != nil {
		return "", err
	}
	payload := io.MultiReader(bytes.NewReader(prefix), file, bytes.NewReader(edge.Bytes()))
	req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, strings.TrimRight(a.baseURL, "/")+"/v1/media", payload)
	if err != nil {
		return "", err
	}
	req.ContentLength = int64(len(prefix)+edge.Len()) + header.Size
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	if isZBCVideoRoute(info) {
		req.Header.Set("Idempotency-Key", info.PublicTaskID)
	}
	client, err := service.GetHttpClientWithProxySettings(info.ChannelSetting.Proxy, info.ChannelSetting)
	if err != nil {
		return "", err
	}
	uploadClient := *client
	uploadClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := uploadClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("upload video reference: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return "", fmt.Errorf("video reference upload returned HTTP %d", resp.StatusCode)
	}
	var result struct {
		URL       string          `json:"url"`
		ExpiresAt json.RawMessage `json:"expires_at"`
	}
	if err := common.DecodeJson(io.LimitReader(resp.Body, 1<<20), &result); err != nil {
		return "", fmt.Errorf("video reference upload did not return an HTTPS URL")
	}
	zenveo := a.isZenveo()
	var expiry int64
	if zenveo && common.Unmarshal(result.ExpiresAt, &expiry) != nil {
		expiry = 0
	}
	return video.ValidateMediaUpload(result.URL, zenveo, expiry, time.Now().Unix())
}
