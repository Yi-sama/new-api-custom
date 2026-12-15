package sora

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

const zenveoFieldsKey = "zenveo_video_fields"
const zenveoMaxReferenceBytes = 64 << 20

var zenveoUploadFields = []struct{ field, target string }{
	{"input_reference", "images"}, {"images", "images"}, {"images[]", "images"},
	{"reference_video", "videos"}, {"videos", "videos"}, {"videos[]", "videos"},
	{"reference_audio", "audios"}, {"audios", "audios"}, {"audios[]", "audios"},
}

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
		for _, spec := range zenveoUploadFields {
			for _, file := range form.File[spec.field] {
				link, err := a.uploadVideoReference(c, info, file)
				if err != nil {
					return nil, err
				}
				links, _ := fields[spec.target].([]string)
				fields[spec.target] = append(links, link)
			}
		}
	}
	raw, err := common.Marshal(fields)
	if err != nil {
		return nil, err
	}
	return bytes.NewReader(raw), nil
}

func (a *TaskAdaptor) isZenveo() bool {
	u, err := url.Parse(a.baseURL)
	return err == nil && u.Scheme == "https" && u.Host == "zenveo.vip" && u.User == nil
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
	if limit := service.VideoStudioPromptLimit(name, "video"); limit > 0 {
		prompt, _ := fields["prompt"].(string)
		if strings.TrimSpace(prompt) == "" || utf8.RuneCountInString(prompt) > limit {
			return fail(fmt.Errorf("prompt must contain 1 to %d characters", limit))
		}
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
	profile := p.Video
	_, hasSeconds := fields["seconds"]
	_, hasDuration := fields["duration"]
	unspecifiedDuration := profile.BillingUnit == "request" && len(profile.Durations) == 0 && !profile.RequireDuration
	if unspecifiedDuration {
		// Per-request billing does not establish a provider duration range.
		var metadata map[string]any
		switch v := fields["metadata"].(type) {
		case map[string]any:
			metadata = v
		case string:
			if err := common.UnmarshalJsonStr(v, &metadata); err != nil {
				return fail(err)
			}
		}
		_, metaSeconds := metadata["seconds"]
		_, metaDuration := metadata["duration"]
		hasSeconds = hasSeconds || metaSeconds
		hasDuration = hasDuration || metaDuration
		for n := 1; n <= relaycommon.MaxTaskDurationSeconds; n++ {
			profile.Durations = append(profile.Durations, n)
		}
	}
	selection, err := normalizeVideoFields(fields, profile)
	if err != nil {
		return fail(err)
	}
	if aspect, present := fields["aspect_ratio"]; present {
		value, valid := aspect.(string)
		if !valid || value == "" || (fields["ratio"] != nil && fields["ratio"] != value) {
			return fail(fmt.Errorf("invalid or conflicting video aspect ratio"))
		}
		fields["ratio"] = value
		delete(fields, "aspect_ratio")
	}
	if p.FixedResolution && fields["ratio"] == "auto" && len(profile.AspectRatios) == 0 && common.GetContextKeyString(c, constant.ContextKeyStudioJobID) != "" {
		delete(fields, "ratio")
	}
	if !p.FixedResolution && fields["ratio"] == nil {
		fields["ratio"] = "16:9"
	}
	if mode, exists := fields["mode"]; exists {
		if mode != "text" && mode != "reference" {
			return fail(fmt.Errorf("unsupported Zenveo video mode"))
		}
		delete(fields, "mode")
	}
	for key := range fields {
		switch key {
		case "model", "prompt", "duration", "resolution", "ratio", "aspect_ratio", "images", "videos", "audios", "watermark", "seed", "n":
		default:
			return fail(fmt.Errorf("unsupported Zenveo field: %s", key))
		}
	}
	// Never accept client-supplied duration or tariff overrides for references.
	for _, key := range []string{"reference_video_seconds", "video_seconds", "video_count", "parameters"} {
		if _, exists := fields[key]; exists {
			return fail(fmt.Errorf("unsupported Zenveo field: %s", key))
		}
	}
	var references []string
	limits := map[string]int{"images": 50, "videos": 10, "audios": 10}
	for key, value := range p.Limits {
		if value >= 0 {
			limits[key] = value
		}
	}
	for _, group := range []struct {
		key string
		max int
	}{{"images", limits["images"]}, {"videos", limits["videos"]}, {"audios", limits["audios"]}} {
		value := fields[group.key]
		if value == nil {
			continue
		}
		var entries []any
		switch v := value.(type) {
		case []any:
			entries = v
		case []string:
			for _, item := range v {
				entries = append(entries, item)
			}
		case string:
			if err := common.UnmarshalJsonStr(v, &entries); err != nil {
				return fail(fmt.Errorf("%s must be an array", group.key))
			}
		default:
			return fail(fmt.Errorf("%s must be an array", group.key))
		}
		if len(entries) > group.max {
			return fail(fmt.Errorf("too many %s references", group.key))
		}
		links := make([]string, 0, len(entries))
		for _, entry := range entries {
			link, ok := entry.(string)
			if !ok || !isZBCReferenceURL(link) {
				return fail(fmt.Errorf("%s references must be HTTPS URLs", group.key))
			}
			links = append(links, link)
		}
		fields[group.key] = links
		if group.key == "videos" {
			references = links
		}
	}
	// These aliases are not the provider's documented JSON reference arrays.
	for _, key := range []string{"materials", "video", "reference_video", "video_url", "input_video", "input_video_reference"} {
		if _, exists := fields[key]; exists {
			return fail(fmt.Errorf("use videos for Zenveo video reference URLs"))
		}
	}
	referenceSeconds := 0.0
	for _, link := range references {
		if err := service.ValidateSSRFProtectedFetchURL(link); err != nil {
			return fail(err)
		}
		client := *service.GetSSRFProtectedHTTPClient()
		client.Timeout = 25 * time.Second
		resp, err := client.Get(link)
		if err != nil {
			return fail(fmt.Errorf("cannot read reference video: %w", err))
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, zenveoMaxReferenceBytes+1))
		resp.Body.Close()
		if readErr != nil || resp.StatusCode != http.StatusOK || len(data) > zenveoMaxReferenceBytes {
			return fail(fmt.Errorf("reference video must be accessible and at most 64 MiB"))
		}
		seconds, err := zenveoReferenceDuration(c, data)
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
		counts := map[string]int{"images": lenStringArray(fields["images"]), "videos": len(references), "audios": lenStringArray(fields["audios"])}
		for key, files := range form.File {
			kind := ""
			for _, spec := range zenveoUploadFields {
				if spec.field == key {
					kind = spec.target
					break
				}
			}
			if kind == "" {
				return fail(fmt.Errorf("unsupported reference upload field: %s", key))
			}
			counts[kind] += len(files)
			for _, file := range files {
				if file.Size <= 0 || file.Size > zenveoMaxReferenceBytes {
					return fail(fmt.Errorf("reference uploads must be nonempty and at most 64 MiB"))
				}
				if kind != "videos" {
					continue
				}
				stream, err := file.Open()
				if err != nil {
					return fail(err)
				}
				data, readErr := io.ReadAll(io.LimitReader(stream, zenveoMaxReferenceBytes+1))
				stream.Close()
				if readErr != nil || len(data) > zenveoMaxReferenceBytes {
					return fail(fmt.Errorf("cannot read reference video upload"))
				}
				seconds, err := zenveoReferenceDuration(c, data)
				if err != nil {
					return fail(err)
				}
				referenceSeconds += seconds
			}
		}
		if counts["images"] > limits["images"] || counts["videos"] > limits["videos"] || counts["audios"] > limits["audios"] {
			return fail(fmt.Errorf("too many Zenveo references for this model"))
		}
	}
	seconds := selection.seconds
	if unspecifiedDuration && !hasSeconds && !hasDuration {
		seconds = 0
	}
	quote, err := model.ZenveoVideoPrice(&meta, selection.resolution, seconds, referenceSeconds)
	if err != nil {
		return fail(err)
	}
	if seconds > 0 {
		fields["seconds"] = fmt.Sprint(seconds)
	}
	delete(fields, "duration")
	if p.FixedResolution {
		delete(fields, "resolution")
	}
	c.Set(zenveoFieldsKey, fields)
	c.Set(model.ZenveoVideoQuoteContextKey, quote)
	c.Set("task_request", relaycommon.TaskSubmitReq{Model: name, Prompt: fmt.Sprint(fields["prompt"]), Duration: seconds})
	info.Action = constant.TaskActionTextGenerate
	return nil
}

func lenStringArray(value any) int {
	values, _ := value.([]string)
	return len(values)
}

func zenveoReferenceDuration(c *gin.Context, data []byte) (float64, error) {
	seconds, err := common.GetAudioDuration(c.Request.Context(), bytes.NewReader(data), ".mp4")
	if err != nil || !(seconds > 0 && seconds <= 45) || math.IsInf(seconds, 0) {
		return 0, fmt.Errorf("reference videos must be readable MP4 files of at most 45 seconds")
	}
	return seconds, nil
}
