package sora

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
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

const zenveoFieldsKey = "zenveo_video_fields"

// Reference files are accepted at /v1/media only. Do not change the reusable
// canvas request, or carry signed links into another submission attempt.
func (a *TaskAdaptor) buildZenveoVideoBody(c *gin.Context, info *relaycommon.RelayInfo, validated map[string]any) (io.Reader, error) {
	fields := maps.Clone(validated)
	fields["model"] = info.UpstreamModelName
	if strings.HasPrefix(c.GetHeader("Content-Type"), "multipart/form-data") {
		form, err := common.ParseMultipartFormReusable(c)
		if err != nil {
			return nil, err
		}
		err = video.MapZenveoUploads(fields, form, func(file *multipart.FileHeader) (string, error) {
			return a.uploadVideoReference(c, info, file)
		})
		if err != nil {
			return nil, err
		}
	}
	raw, err := common.Marshal(fields)
	if err != nil {
		return nil, err
	}
	return bytes.NewReader(raw), nil
}

func (a *TaskAdaptor) isZenveo() bool {
	return video.IsZenveo(a.baseURL)
}

func (a *TaskAdaptor) validateZenveoRequest(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	fail := func(err error) *dto.TaskError {
		return service.TaskErrorWrapperLocal(err, "invalid_zenveo_video_request", http.StatusBadRequest)
	}
	if info.ChannelMeta == nil || !model.IsZenveoVideoRoute(info.ChannelId, a.baseURL) ||
		info.Action == constant.TaskActionRemix {
		return fail(fmt.Errorf("unsupported Zenveo video route"))
	}
	var fields map[string]any
	if err := common.UnmarshalBodyReusable(c, &fields); err != nil {
		return fail(err)
	}
	name, _ := fields["model"].(string)
	if err := video.ValidateZenveoPrompt(fields, service.VideoStudioPromptLimit(name, "video")); err != nil {
		return fail(err)
	}
	var meta model.Model
	if err := model.DB.Where("model_name = ? AND status = 1", name).First(&meta).Error; err != nil {
		return fail(fmt.Errorf("Zenveo model is unavailable"))
	}
	var p struct {
		Provider        string                 `json:"provider"`
		Video           model.GwayVideoProfile `json:"video"`
		Limits          map[string]int         `json:"reference_limits"`
		FixedResolution bool                   `json:"fixed_resolution"`
	}
	if common.UnmarshalJsonStr(meta.Parameters, &p) != nil || p.Provider != "zenveo" {
		return fail(fmt.Errorf("Zenveo model profile is unavailable"))
	}
	studio := common.GetContextKeyString(c, constant.ContextKeyStudioJobID) != ""
	selection, err := video.NormalizeZenveo(fields, video.ZenveoProfile{
		Profile: videoProfile(p.Video), Limits: p.Limits, FixedResolution: p.FixedResolution,
	}, studio, common.UnmarshalJsonStr)
	if err != nil {
		return fail(err)
	}
	measure := func(data []byte) (float64, error) {
		return common.GetAudioDuration(c.Request.Context(), bytes.NewReader(data), ".mp4")
	}
	referenceSeconds := 0.0
	for _, link := range selection.Videos {
		if err := service.ValidateSSRFProtectedFetchURL(link); err != nil {
			return fail(err)
		}
		client := *service.GetSSRFProtectedHTTPClient()
		client.Timeout = 25 * time.Second
		resp, err := client.Get(link)
		if err != nil {
			return fail(fmt.Errorf("cannot read reference video: %w", err))
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, video.ZenveoMaxReferenceBytes+1))
		resp.Body.Close()
		if readErr != nil || resp.StatusCode != http.StatusOK || len(data) > video.ZenveoMaxReferenceBytes {
			return fail(fmt.Errorf("reference video must be accessible and at most 64 MiB"))
		}
		seconds, err := video.ZenveoReferenceDuration(measure(data))
		if err != nil {
			return fail(err)
		}
		referenceSeconds += seconds
	}
	if strings.HasPrefix(c.GetHeader("Content-Type"), "multipart/form-data") {
		form, err := common.ParseMultipartFormReusable(c)
		if err != nil {
			return fail(err)
		}
		referenceSeconds, err = selection.ValidateUploads(form, referenceSeconds, measure)
		if err != nil {
			return fail(err)
		}
	}
	quote, err := model.ZenveoVideoPrice(&meta, selection.Resolution, selection.Seconds, referenceSeconds)
	if err != nil {
		return fail(err)
	}
	c.Set(zenveoFieldsKey, fields)
	c.Set(model.ZenveoVideoQuoteContextKey, quote)
	c.Set("task_request", relaycommon.TaskSubmitReq{Model: name, Prompt: fmt.Sprint(fields["prompt"]), Duration: selection.Seconds})
	info.Action = constant.TaskActionTextToVideo
	return nil
}
