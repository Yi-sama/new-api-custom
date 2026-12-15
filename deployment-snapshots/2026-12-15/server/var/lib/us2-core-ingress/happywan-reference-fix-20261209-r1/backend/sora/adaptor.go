package sora

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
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
	"github.com/tidwall/sjson"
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
	ResultURLs         []string `json:"result_urls,omitempty"`
	ID                 string   `json:"id"`
	TaskID             string   `json:"task_id,omitempty"` //兼容旧接口
	Object             string   `json:"object"`
	Model              string   `json:"model"`
	Status             string   `json:"status"`
	Progress           int      `json:"progress"`
	CreatedAt          int64    `json:"created_at"`
	CompletedAt        int64    `json:"completed_at,omitempty"`
	ExpiresAt          int64    `json:"expires_at,omitempty"`
	Seconds            string   `json:"seconds,omitempty"`
	Size               string   `json:"size,omitempty"`
	RemixedFromVideoID string   `json:"remixed_from_video_id,omitempty"`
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
		return validateZBCVideoSubmission(c, info)
	}
	return relaycommon.ValidateMultipartDirect(c, info)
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
	if value, ok := c.Get(heyRouteBillingKey); ok {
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
	if value, _ := c.Get(gwayBillingKey); value != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return nil
}

func (a *TaskAdaptor) BuildRequestBody(c *gin.Context, info *relaycommon.RelayInfo) (io.Reader, error) {
	if value, _ := c.Get(zenveoFieldsKey); value != nil && strings.HasPrefix(c.GetHeader("Content-Type"), "application/json") {
		fields := value.(map[string]any)
		fields["model"] = info.UpstreamModelName
		raw, err := common.Marshal(fields)
		return bytes.NewReader(raw), err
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
		var bodyMap map[string]interface{}
		if err := common.Unmarshal(cachedBody, &bodyMap); err == nil {
			bodyMap["model"] = info.UpstreamModelName
			if value, ok := c.Get(heyRouteBillingKey); ok {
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
		zenveoValue, zenveo := c.Get(zenveoFieldsKey)
		zenveo = zenveo && zenveoValue != nil
		if zenveo {
			for key, value := range zenveoValue.(map[string]any) {
				if key == "model" {
					continue
				}
				text := fmt.Sprint(value)
				if key == "images" || key == "videos" || key == "audios" {
					raw, err := common.Marshal(value)
					if err != nil {
						return nil, err
					}
					text = string(raw)
				}
				if err := writer.WriteField(key, text); err != nil {
					return nil, err
				}
			}
		}
		value, heyRoute := c.Get(heyRouteBillingKey)
		if heyRoute {
			billing := value.(heyRouteBilling)
			writer.WriteField("seconds", strconv.Itoa(billing.Seconds))
			if billing.Resolution != "" {
				writer.WriteField("resolution", billing.Resolution)
			}
		}
		for key, values := range formData.Value {
			if zenveo {
				continue
			}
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
			// Studio uses input_reference for image uploads; Zenveo expects
			// repeated images parts, not multiple single-first-frame parts.
			if zenveo && (fieldName == "input_reference" || fieldName == "images[]") {
				fieldName = "images"
			}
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

// DoResponse handles upstream response, returns taskID etc.
func (a *TaskAdaptor) DoResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (taskID string, taskData []byte, taskErr *dto.TaskError) {
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		taskErr = service.TaskErrorWrapper(err, "read_response_body_failed", http.StatusInternalServerError)
		return
	}
	_ = resp.Body.Close()

	// Parse Sora response
	var dResp responseTask
	if err := common.Unmarshal(responseBody, &dResp); err != nil {
		taskErr = service.TaskErrorWrapper(errors.Wrapf(err, "body: %s", responseBody), "unmarshal_response_body_failed", http.StatusInternalServerError)
		return
	}

	upstreamID := dResp.ID
	if upstreamID == "" {
		upstreamID = dResp.TaskID
	}
	if upstreamID == "" {
		taskErr = service.TaskErrorWrapper(fmt.Errorf("task_id is empty"), "invalid_response", http.StatusInternalServerError)
		return
	}

	// 使用公开 task_xxxx ID 返回给客户端
	dResp.ID = info.PublicTaskID
	dResp.TaskID = info.PublicTaskID
	c.JSON(http.StatusOK, dResp)
	return upstreamID, responseBody, nil
}

// FetchTask fetch task status
func (a *TaskAdaptor) FetchTask(baseUrl, key string, body map[string]any, proxy string) (*http.Response, error) {
	taskID, ok := body["task_id"].(string)
	if !ok {
		return nil, fmt.Errorf("invalid task_id")
	}

	uri := fmt.Sprintf("%s/v1/videos/%s", baseUrl, taskID)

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

func (a *TaskAdaptor) ParseTaskResult(respBody []byte) (*relaycommon.TaskInfo, error) {
	// Optional progress must not prevent a status update when the upstream uses fractional or text values.
	var resTask struct {
		responseTask
		ReportedProgress any `json:"progress"`
		// Status polling does not interpret duration; providers use both strings and numbers.
		ReportedSeconds json.RawMessage `json:"seconds"`
	}
	if err := common.Unmarshal(respBody, &resTask); err != nil {
		return nil, errors.Wrap(err, "unmarshal task result failed")
	}

	taskResult := relaycommon.TaskInfo{
		Code: 0,
	}

	switch resTask.Status {
	case "queued", "pending":
		taskResult.Status = model.TaskStatusQueued
	case "processing", "in_progress":
		taskResult.Status = model.TaskStatusInProgress
	case "completed":
		taskResult.Status = model.TaskStatusSuccess
		if len(resTask.ResultURLs) > 0 {
			taskResult.Url = resTask.ResultURLs[0]
		}
	case "failed", "cancelled":
		taskResult.Status = model.TaskStatusFailure
		if resTask.Error != nil {
			taskResult.Reason = resTask.Error.Message
		} else {
			taskResult.Reason = "task failed"
		}
	default:
	}
	if progress, ok := resTask.ReportedProgress.(float64); ok && progress > 0 && progress < 100 {
		taskResult.Progress = fmt.Sprintf("%g%%", progress)
	}

	return &taskResult, nil
}

func (a *TaskAdaptor) ConvertToOpenAIVideo(task *model.Task) ([]byte, error) {
	data := task.Data
	var err error
	if data, err = sjson.SetBytes(data, "id", task.TaskID); err != nil {
		return nil, errors.Wrap(err, "set id failed")
	}
	return data, nil
}
