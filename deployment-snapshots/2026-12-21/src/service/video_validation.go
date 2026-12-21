package service

import (
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// RecordLocalVideoValidation records a terminal submission rejection, never a channel failure.
func RecordLocalVideoValidation(c *gin.Context, taskErr *taskdto.TaskError) {
	if !constant.ErrorLogEnabled || taskErr == nil || !taskErr.LocalError ||
		(taskErr.StatusCode != http.StatusBadRequest && taskErr.StatusCode != http.StatusRequestEntityTooLarge) {
		return
	}
	if c == nil || c.Request == nil || c.Request.URL == nil || c.Request.Method != http.MethodPost {
		return
	}
	path := c.Request.URL.Path
	switch path {
	case "/v1/videos", "/v1/video/generations", "/pg/videos", "/pg/video/generations":
	default:
		return
	}
	userID := common.GetContextKeyInt(c, constant.ContextKeyUserId)
	if userID <= 0 || common.GetContextKeyBool(c, constant.ContextKeyUpstreamRequestAttempted) || c.GetString(common.UpstreamRequestIdKey) != "" {
		return
	}
	code, content := localVideoValidationReason(taskErr)
	if code == "" {
		return
	}
	modelName := localVideoLogLabel(c, common.GetContextKeyString(c, constant.ContextKeyOriginalModel))
	tokenName := localVideoLogLabel(c, c.GetString("token_name"))
	other := model.NewLogOther()
	other.SetPublic("request_path", path)
	other.SetPublic("status_code", taskErr.StatusCode)
	other.SetPublic("error_type", "local_video_validation")
	other.SetPublic("error_code", code)
	other.SetAdmin("channel_id", 0)
	model.RecordErrorLog(c, userID, 0, modelName, tokenName, content,
		common.GetContextKeyInt(c, constant.ContextKeyTokenId), 0, false,
		common.GetContextKeyString(c, constant.ContextKeyUsingGroup), other)
}

// Both labels also appear in the process log. Omit suspicious values rather than truncating them.
func localVideoLogLabel(c *gin.Context, label string) string {
	if len(label) > 255 || strings.ContainsAny(label, "\r\n\x00?") || strings.Contains(label, "://") || strings.HasPrefix(label, "sk-") {
		return ""
	}
	for _, key := range []constant.ContextKey{constant.ContextKeyTokenKey, constant.ContextKeyChannelKey} {
		if secret := common.GetContextKeyString(c, key); secret != "" && strings.Contains(label, secret) {
			return ""
		}
	}
	return label
}

func localVideoValidationReason(taskErr *taskdto.TaskError) (string, string) {
	// Some adaptors also mark rejected upstream responses (task_failed) local.
	// Admit only submission validators, never arbitrary task, auth or billing errors.
	code := taskErr.Code
	switch code {
	case "invalid_request", "invalid_video_request", "invalid_zbc_video_request",
		"invalid_gway_video_request", "invalid_zenveo_video_request":
		code = videoParameterCode(taskErr.Message)
	}
	switch code {
	case "read_request_body_failed", "invalid_json", "invalid_multipart_form", "bad_request_body", "request_body_too_large":
		if taskErr.StatusCode == http.StatusBadRequest {
			return "video_invalid_body", "Video request body could not be parsed."
		}
		return "video_body_too_large", "Video request body exceeds the size limit."
	case "missing_model":
		return "video_missing_model", "Video model is required."
	case "video_prompt_too_long":
		return "video_prompt_too_long", "Video prompt exceeds the character limit."
	case "video_invalid_reference", "invalid_reference":
		return "video_invalid_reference", "Invalid video reference material or marker."
	case "invalid_prompt":
		return "video_invalid_prompt", "Invalid or missing video prompt."
	case "invalid_seconds", "invalid_duration":
		return "video_invalid_duration", "Video duration is not supported."
	case "invalid_model", "model_mapping_failed":
		return "video_invalid_model", "Video model is unavailable for this request."
	case "invalid_size", "invalid_resolution":
		return "video_invalid_resolution", "Video resolution is not supported."
	case "invalid_aspect_ratio", "invalid_ratio":
		return "video_invalid_aspect_ratio", "Video aspect ratio is not supported."
	case "invalid_format":
		return "video_invalid_format", "Video request format is not supported."
	case "invalid_request":
		return "video_invalid_request", "Video submission failed local validation."
	default:
		return "", ""
	}
}

// Older validators share one code for several checks. Only use the message
// for classification; never include any part of it in the log.
func videoParameterCode(message string) string {
	msg := strings.ToLower(message[:min(len(message), 256)])
	switch {
	case strings.Contains(msg, "price is"), strings.Contains(msg, "tariff"), strings.Contains(msg, "billing profile"),
		strings.Contains(msg, "quota"), strings.Contains(msg, "unauthorized"), strings.Contains(msg, "authentication"):
		return ""
	case strings.Contains(msg, "reference"), strings.Contains(msg, "material"), strings.Contains(msg, "first and end frame"),
		strings.Contains(msg, "images"), strings.Contains(msg, "videos"), strings.Contains(msg, "audios"),
		strings.Contains(msg, "参考"):
		return "invalid_reference"
	case strings.Contains(msg, "prompt"):
		return "invalid_prompt"
	case strings.Contains(msg, "aspect ratio"), strings.Contains(msg, "aspect_ratio"):
		return "invalid_aspect_ratio"
	case strings.Contains(msg, "duration profile"):
		return "invalid_model"
	case strings.Contains(msg, "seconds"), strings.Contains(msg, "duration"):
		return "invalid_duration"
	case strings.Contains(msg, "resolution"):
		return "invalid_resolution"
	case strings.Contains(msg, "model"):
		return "invalid_model"
	case strings.Contains(msg, "json"), strings.Contains(msg, "form"), strings.Contains(msg, "content-type"):
		return "invalid_format"
	default:
		return "invalid_request"
	}
}
