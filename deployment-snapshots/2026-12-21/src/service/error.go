package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
)

func MidjourneyErrorWrapper(code int, desc string) *taskdto.MidjourneyResponse {
	return &taskdto.MidjourneyResponse{
		Code:        code,
		Description: desc,
	}
}

func MidjourneyErrorWithStatusCodeWrapper(code int, desc string, statusCode int) *taskdto.MidjourneyResponseWithStatusCode {
	return &taskdto.MidjourneyResponseWithStatusCode{
		StatusCode: statusCode,
		Response:   *MidjourneyErrorWrapper(code, desc),
	}
}

//// OpenAIErrorWrapper wraps an error into an OpenAIErrorWithStatusCode
//func OpenAIErrorWrapper(err error, code string, statusCode int) *dto.OpenAIErrorWithStatusCode {
//	text := err.Error()
//	lowerText := strings.ToLower(text)
//	if !strings.HasPrefix(lowerText, "get file base64 from url") && !strings.HasPrefix(lowerText, "mime type is not supported") {
//		if strings.Contains(lowerText, "post") || strings.Contains(lowerText, "dial") || strings.Contains(lowerText, "http") {
//			common.SysLog(fmt.Sprintf("error: %s", text))
//			text = "请求上游地址失败"
//		}
//	}
//	openAIError := dto.OpenAIError{
//		Message: text,
//		Type:    "new_api_error",
//		Code:    code,
//	}
//	return &dto.OpenAIErrorWithStatusCode{
//		Error:      openAIError,
//		StatusCode: statusCode,
//	}
//}
//
//func OpenAIErrorWrapperLocal(err error, code string, statusCode int) *dto.OpenAIErrorWithStatusCode {
//	openaiErr := OpenAIErrorWrapper(err, code, statusCode)
//	openaiErr.LocalError = true
//	return openaiErr
//}

func ClaudeErrorWrapper(err error, code string, statusCode int) *dto.ClaudeErrorWithStatusCode {
	text := err.Error()
	lowerText := strings.ToLower(text)
	if !strings.HasPrefix(lowerText, "get file base64 from url") {
		if strings.Contains(lowerText, "post") || strings.Contains(lowerText, "dial") || strings.Contains(lowerText, "http") {
			common.SysLog(common.LogText("error: %s", text))
			text = "request to the upstream address failed"
		}
	}
	claudeError := types.ClaudeError{
		Message: text,
		Type:    "new_api_error",
	}
	return &dto.ClaudeErrorWithStatusCode{
		Error:      claudeError,
		StatusCode: statusCode,
	}
}

func ClaudeErrorWrapperLocal(err error, code string, statusCode int) *dto.ClaudeErrorWithStatusCode {
	claudeErr := ClaudeErrorWrapper(err, code, statusCode)
	claudeErr.LocalError = true
	return claudeErr
}

type studioErrorKey struct{}

type studioErrorCapture struct {
	model   string
	cause   *types.NewAPIError
	status  int
	body    []byte
	deliver func() error
}

// Only the internal image job runner opts in. Keep the original wire body tied
// to its attempt so an earlier rejection cannot shadow a later result.
func WithStudioImageErrors(ctx context.Context, model string, deliver func() error) context.Context {
	return context.WithValue(ctx, studioErrorKey{}, &studioErrorCapture{model: strings.ToLower(model), deliver: deliver})
}

// Ordinary HTTP callers receive the response directly. For a Studio request,
// the file writer is only the relay capture; require the actual assets too.
func DeliverStudioImage(ctx context.Context) error {
	if capture, _ := ctx.Value(studioErrorKey{}).(*studioErrorCapture); capture != nil && capture.deliver != nil {
		return capture.deliver()
	}
	return nil
}

// CaptureStudioImageError records an explicit error incorrectly delivered with
// HTTP 200. Mixed responses may also contain a generated asset or signed URL.
// Keep the provider's original error field, never the asset in that case.
func CaptureStudioImageError(ctx context.Context, cause *types.NewAPIError, body []byte) {
	capture, _ := ctx.Value(studioErrorKey{}).(*studioErrorCapture)
	if capture == nil || cause == nil || !utf8.Valid(body) {
		return
	}
	var envelope struct {
		Error json.RawMessage `json:"error"`
		Data  json.RawMessage `json:"data"`
	}
	if common.Unmarshal(body, &envelope) != nil || len(envelope.Error) == 0 {
		return
	}
	if len(envelope.Data) != 0 && string(envelope.Data) != "null" && string(envelope.Data) != "[]" {
		body = append(append([]byte(`{"error":`), envelope.Error...), '}')
	}
	capture.status, capture.body, capture.cause = http.StatusBadGateway, body, cause
}

func StudioImageError(ctx context.Context, cause *types.NewAPIError) (int, []byte) {
	capture, _ := ctx.Value(studioErrorKey{}).(*studioErrorCapture)
	if capture == nil || cause == nil || capture.cause != cause {
		return 0, nil
	}
	return capture.status, capture.body
}

// An HTTP status by itself is not proof that the provider rejected a job.
// Only recognize the explicit rejection shapes returned by our image routes.
func StudioImageRejection(model string, status int, body []byte) bool {
	if status == http.StatusUnavailableForLegalReasons {
		return strings.HasPrefix(model, "gemini-")
	}
	if status != 400 && status != 403 && status != 404 && status != 405 && status != 413 && status != 422 {
		return false
	}
	var env struct {
		Error json.RawMessage `json:"error"`
	}
	var detail struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if common.Unmarshal(body, &env) == nil && len(env.Error) != 0 {
		if common.Unmarshal(env.Error, &detail) != nil && common.Unmarshal(env.Error, &detail.Message) != nil {
			return false
		}
	} else if common.Unmarshal(body, &detail) != nil {
		detail.Message = strings.TrimSpace(string(body))
	}
	switch status {
	case 400, 422:
		return (strings.HasPrefix(model, "gpt-image-") && (detail.Code == "content_policy_violation" || detail.Code == "moderation_blocked")) ||
			detail.Code == "request_body_format" || detail.Code == "invalid_image" || detail.Code == "invalid_image_format"
	case 403:
		return detail.Code == "permission_denied" || strings.HasPrefix(detail.Message, "No permission to access group ")
	case 404:
		return detail.Code == "model_not_found" || detail.Message == "Route not found" ||
			strings.Contains(detail.Message, "is not supported by any configured account in this group")
	case 405:
		return detail.Message == "Web image generation failed" || strings.EqualFold(detail.Message, "Method Not Allowed")
	case 413:
		return detail.Code == "request_too_large" || detail.Code == "request_body_too_large" || detail.Code == "image_too_large"
	}
	return false
}

func RelayErrorHandler(ctx context.Context, resp *http.Response, showBodyWhenFail bool) (newApiErr *types.NewAPIError) {
	newApiErr = types.InitOpenAIError(types.ErrorCodeBadResponseStatusCode, resp.StatusCode)

	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return
	}
	CloseResponseBodyGracefully(resp)
	if capture, _ := ctx.Value(studioErrorKey{}).(*studioErrorCapture); capture != nil &&
		len(responseBody) > 0 && utf8.Valid(responseBody) && StudioImageRejection(capture.model, resp.StatusCode, responseBody) {
		defer func() {
			capture.cause, capture.status, capture.body = newApiErr, resp.StatusCode, responseBody
		}()
	}
	var errResponse dto.GeneralErrorResponse
	responseBodyText := string(responseBody)
	responseBodyPreview := common.LocalLogPreview(responseBodyText)
	buildErrWithBody := func(message string) error {
		if message == "" {
			return fmt.Errorf("bad response status code %d, body: %s", resp.StatusCode, responseBodyText)
		}
		return fmt.Errorf("bad response status code %d, message: %s, body: %s", resp.StatusCode, message, responseBodyText)
	}

	err = common.Unmarshal(responseBody, &errResponse)
	if err != nil {
		if showBodyWhenFail {
			newApiErr.Err = buildErrWithBody("")
		} else {
			logger.LogError(ctx, common.LogText("bad response status code %d, body: %s", resp.StatusCode, responseBodyPreview))
			newApiErr.Err = fmt.Errorf("bad response status code %d", resp.StatusCode)
		}
		return
	}

	if common.GetJsonType(errResponse.Error) == "object" {
		// General format error (OpenAI, Anthropic, Gemini, etc.)
		oaiError := errResponse.TryToOpenAIError()
		if oaiError != nil {
			newApiErr = types.WithOpenAIError(*oaiError, resp.StatusCode)
			if showBodyWhenFail {
				newApiErr.Err = buildErrWithBody(newApiErr.Error())
			}
			return
		}
	}
	message := errResponse.ToMessage()
	if message == "" {
		// The body parsed as JSON but carried no usable error message; log the
		// raw body so the upstream failure remains diagnosable.
		logger.LogError(ctx, common.LogText("bad response status code %d with empty error message, body: %s", resp.StatusCode, responseBodyPreview))
	}
	newApiErr = types.NewOpenAIError(errors.New(message), types.ErrorCodeBadResponseStatusCode, resp.StatusCode)
	if showBodyWhenFail {
		newApiErr.Err = buildErrWithBody(newApiErr.Error())
	}
	return
}

func ResetStatusCode(newApiErr *types.NewAPIError, statusCodeMappingStr string) {
	if newApiErr == nil {
		return
	}
	if statusCodeMappingStr == "" || statusCodeMappingStr == "{}" {
		return
	}
	statusCodeMapping := make(map[string]any)
	err := common.Unmarshal([]byte(statusCodeMappingStr), &statusCodeMapping)
	if err != nil {
		return
	}
	if newApiErr.StatusCode == http.StatusOK {
		return
	}
	codeStr := strconv.Itoa(newApiErr.StatusCode)
	if value, ok := statusCodeMapping[codeStr]; ok {
		intCode, ok := parseStatusCodeMappingValue(value)
		if !ok {
			return
		}
		newApiErr.StatusCode = intCode
	}
}

func parseStatusCodeMappingValue(value any) (int, bool) {
	switch v := value.(type) {
	case string:
		if v == "" {
			return 0, false
		}
		statusCode, err := strconv.Atoi(v)
		if err != nil {
			return 0, false
		}
		return statusCode, true
	case float64:
		if v != math.Trunc(v) {
			return 0, false
		}
		return int(v), true
	case int:
		return v, true
	case json.Number:
		statusCode, err := strconv.Atoi(v.String())
		if err != nil {
			return 0, false
		}
		return statusCode, true
	default:
		return 0, false
	}
}

func TaskErrorWrapperLocal(err error, code string, statusCode int) *taskdto.TaskError {
	openaiErr := TaskErrorWrapper(err, code, statusCode)
	openaiErr.LocalError = true
	return openaiErr
}

// TaskErrorWrapper masks the upstream addresses of the task channel in network
// errors; see common.MaskSensitiveInfo.
func TaskErrorWrapper(err error, code string, statusCode int, upstreamURLs ...string) *taskdto.TaskError {
	text := err.Error()
	lowerText := strings.ToLower(text)
	if strings.Contains(lowerText, "post") || strings.Contains(lowerText, "dial") || strings.Contains(lowerText, "http") {
		common.SysLog(common.LogText("error: %s", text))
		//text = "请求上游地址失败"
		text = common.MaskSensitiveInfo(text, upstreamURLs...)
	}
	//避免暴露内部错误
	taskError := &taskdto.TaskError{
		Code:       code,
		Message:    text,
		StatusCode: statusCode,
		Error:      err,
	}

	return taskError
}

// TaskErrorFromAPIError 将 PreConsumeBilling 返回的 NewAPIError 转换为 TaskError。
func TaskErrorFromAPIError(apiErr *types.NewAPIError) *taskdto.TaskError {
	if apiErr == nil {
		return nil
	}
	return &taskdto.TaskError{
		Code:       string(apiErr.GetErrorCode()),
		Message:    apiErr.Err.Error(),
		StatusCode: apiErr.StatusCode,
		Error:      apiErr.Err,
	}
}
