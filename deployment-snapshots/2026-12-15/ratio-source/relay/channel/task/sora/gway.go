package sora

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const gwayBillingKey = "gway_video_billing"
const gwayStudioUploadKey = "studio_video_upload"

type gwayVideoProfile = model.GwayVideoProfile

type gwayVideoBilling struct {
	Fields       map[string]any
	Quantity     int
	UnitPrice    float64
	Quote        *model.GwayVideoQuote
	StudioUpload bool
}

func (a *TaskAdaptor) isGway() bool {
	u, err := url.Parse(a.baseURL)
	return err == nil && (u.Hostname() == "gway.dev" || u.Hostname() == "www.gway.dev" ||
		u.Hostname() == "6606.ai" || u.Hostname() == "www.6606.ai" ||
		u.Hostname() == "api.6606.ai" || u.Hostname() == "cf.6606.ai" ||
		u.Hostname() == "chuangwujie.com" || u.Hostname() == "www.chuangwujie.com")
}

func normalizeGwayVideo(fields map[string]any, profile gwayVideoProfile) (gwayVideoBilling, error) {
	return normalizeGwayVideoWithRates(fields, profile, nil)
}

func normalizeGwayVideoWithRates(fields map[string]any, profile gwayVideoProfile, rates *model.GwayVideoRates) (gwayVideoBilling, error) {
	return normalizeGwayVideoRequest(fields, profile, rates, false)
}

type videoSelection struct {
	name       string
	seconds    int
	resolution string
}

// Gway and Zenveo share input fields, but use independent price sources.
func normalizeVideoFields(fields map[string]any, profile model.GwayVideoProfile) (videoSelection, error) {
	fail := func(message string) (videoSelection, error) {
		return videoSelection{}, errors.New(message)
	}
	if (profile.Currency != "CNY" && profile.Currency != "USD") || (profile.BillingUnit != "second" && profile.BillingUnit != "request") ||
		len(profile.Durations) == 0 || len(profile.Resolutions) == 0 {
		return fail("video billing profile is not configured")
	}
	if metadata, exists := fields["metadata"]; exists {
		if text, ok := metadata.(string); ok {
			var decoded map[string]any
			if err := common.UnmarshalJsonStr(text, &decoded); err != nil {
				return fail("metadata must be a JSON object")
			}
			metadata = decoded
		}
		values, ok := metadata.(map[string]any)
		if !ok {
			return fail("metadata must be an object")
		}
		for key, value := range values {
			if current, exists := fields[key]; exists && fmt.Sprint(current) != fmt.Sprint(value) {
				return fail("conflicting top-level and metadata video fields")
			}
			fields[key] = value
		}
		delete(fields, "metadata")
	}
	name, _ := fields["model"].(string)
	prompt, _ := fields["prompt"].(string)
	if name == "" || strings.TrimSpace(prompt) == "" {
		return fail("model and prompt are required")
	}
	if n, exists := fields["n"]; exists && fmt.Sprint(n) != "1" {
		return fail("video requests support exactly one output")
	}
	seconds, explicit := profile.Durations[0], false
	for _, key := range []string{"seconds", "duration"} {
		if value, exists := fields[key]; exists {
			n, err := strconv.Atoi(fmt.Sprint(value))
			if err != nil || n < 1 || n > relaycommon.MaxTaskDurationSeconds || !slices.Contains(profile.Durations, n) {
				return fail("unsupported video duration")
			}
			if explicit && seconds != n {
				return fail("seconds and duration must match")
			}
			seconds, explicit = n, true
		}
	}
	if profile.RequireDuration && !explicit {
		return fail("this video model requires an explicit duration")
	}
	resolution := profile.Resolutions[0]
	if value, exists := fields["resolution"]; exists {
		text, ok := value.(string)
		if !ok {
			return fail("resolution must be a string")
		}
		if text != "" {
			resolution = strings.ToLower(strings.TrimSpace(text))
		}
	}
	if !slices.Contains(profile.Resolutions, resolution) {
		return fail("unsupported video resolution")
	}
	fields["duration"], fields["resolution"] = seconds, resolution
	delete(fields, "seconds")
	if reference, exists := fields["input_reference"]; exists {
		if _, hasImages := fields["images"]; hasImages {
			return fail("use either input_reference or images")
		}
		if text, ok := reference.(string); ok {
			fields["images"] = []string{text}
		} else {
			fields["images"] = reference
		}
		delete(fields, "input_reference")
	}
	return videoSelection{name: name, seconds: seconds, resolution: resolution}, nil
}

func normalizeGwayVideoRequest(fields map[string]any, profile gwayVideoProfile, rates *model.GwayVideoRates, uploadedVideo bool) (gwayVideoBilling, error) {
	selection, err := normalizeVideoFields(fields, profile)
	if err != nil {
		return gwayVideoBilling{}, err
	}
	name, resolution, seconds := selection.name, selection.resolution, selection.seconds
	if rates != nil {
		reference, err := gwayHasReferenceVideo(fields)
		if err != nil {
			return gwayVideoBilling{}, err
		}
		quote, ok := rates.Quote(name, resolution, seconds, reference || uploadedVideo)
		if !ok {
			return gwayVideoBilling{}, errors.New("Gway video price is unavailable for the selected resolution and references")
		}
		return gwayVideoBilling{Fields: fields, Quantity: quote.Quantity, UnitPrice: quote.UnitPrice.InexactFloat64(), Quote: &quote}, nil
	}
	base, baseFound := ratio_setting.GetRawModelPrice(name, false)
	price, priceFound := ratio_setting.GetRawModelPrice(name+"-"+resolution, false)
	if !baseFound || !priceFound || base <= 0 || price <= 0 ||
		math.IsNaN(base) || math.IsInf(base, 0) || math.IsNaN(price) || math.IsInf(price, 0) {
		return gwayVideoBilling{}, errors.New("Gway video price is not configured")
	}
	quantity := 1
	if profile.BillingUnit == "second" {
		quantity = seconds
	}
	return gwayVideoBilling{Fields: fields, Quantity: quantity, UnitPrice: common.RoundUnitPriceFloat(price, profile.BillingUnit)}, nil
}

func gwayHasReferenceVideo(fields map[string]any) (bool, error) {
	hasVideo := false
	for _, key := range []string{"videos", "materials"} {
		value := fields[key]
		if value == nil {
			continue
		}
		var entries []any
		switch v := value.(type) {
		case []any:
			entries = v
		case string:
			if err := common.UnmarshalJsonStr(v, &entries); err != nil {
				return false, fmt.Errorf("Gway %s must be a JSON array", key)
			}
			fields[key] = entries
		default:
			return false, fmt.Errorf("Gway %s must be an array", key)
		}
		if key == "videos" {
			hasVideo = hasVideo || len(entries) > 0
			continue
		}
		for _, entry := range entries {
			material, _ := entry.(map[string]any)
			kind, _ := material["type"].(string)
			switch kind {
			case "video":
				hasVideo = true
			case "image", "audio":
			default:
				return false, fmt.Errorf("Gway material type must be image, video or audio")
			}
		}
	}
	return hasVideo, nil
}

func (a *TaskAdaptor) validateGwayRequest(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	fail := func(err error) *dto.TaskError {
		return service.TaskErrorWrapperLocal(err, "invalid_gway_video_request", http.StatusBadRequest)
	}
	contentType := c.GetHeader("Content-Type")
	if info.Action == constant.TaskActionRemix ||
		(!strings.HasPrefix(contentType, "application/json") && !strings.HasPrefix(contentType, "multipart/form-data")) {
		return fail(fmt.Errorf("Gway video generation requires JSON or multipart/form-data; remix is not supported"))
	}
	var fields map[string]any
	if err := common.UnmarshalBodyReusable(c, &fields); err != nil {
		return fail(err)
	}
	name, _ := fields["model"].(string)
	synced := info.ChannelMeta != nil && model.IsGwayVideoPriceRoute(info.ChannelId, info.ChannelType, info.ChannelBaseUrl)
	var rates *model.GwayVideoRates
	if synced {
		rates = model.GwayVideoRatesFor(name)
		if rates == nil {
			return fail(fmt.Errorf("Gway video price is unavailable for this model"))
		}
	}
	var meta model.Model
	metaErr := model.DB.Where("model_name = ?", name).First(&meta).Error
	if (metaErr != nil && !(synced && errors.Is(metaErr, gorm.ErrRecordNotFound))) || (metaErr == nil && meta.Status != 1) {
		return fail(fmt.Errorf("Gway model catalog is not configured"))
	}
	var parameters struct {
		Provider string           `json:"provider"`
		Video    gwayVideoProfile `json:"video"`
	}
	if metaErr == nil && (common.UnmarshalJsonStr(meta.Parameters, &parameters) != nil || parameters.Provider != "gway") {
		return fail(fmt.Errorf("Gway model billing profile is not configured"))
	}
	profile := parameters.Video
	if synced {
		profile = rates.Profile(profile)
	}
	upload, managed := fields[gwayStudioUploadKey]
	var uploadedVideo bool
	if managed {
		if !synced || upload != "gway" || !strings.HasPrefix(contentType, "multipart/form-data") {
			return fail(fmt.Errorf("Studio video uploads are not supported for this channel"))
		}
		var err error
		uploadedVideo, err = validateGwayStudioVideoForm(c, fields, profile)
		if err != nil {
			return fail(err)
		}
	}
	billing, err := normalizeGwayVideoRequest(fields, profile, rates, uploadedVideo)
	if err != nil {
		return fail(err)
	}
	billing.StudioUpload = managed
	c.Set(gwayBillingKey, billing)
	if billing.Quote != nil {
		c.Set(model.GwayVideoQuoteContextKey, *billing.Quote)
	}
	c.Set("task_request", relaycommon.TaskSubmitReq{
		Model: name, Prompt: fmt.Sprint(fields["prompt"]), Seconds: fmt.Sprint(fields["duration"]),
	})
	info.Action = constant.TaskActionTextGenerate
	return nil
}

type gwayUploadField struct{ form, output, kind, role string }

var gwayStudioUploadFields = []gwayUploadField{
	{"input_reference", "images", "image", ""},
	{"first_frame", "images", "image", "first_frame"},
	{"end_frame", "images", "image", "end_frame"},
	{"reference_video", "videos", "video", ""},
	{"reference_audio", "audios", "audio", ""},
}

func validateGwayStudioVideoForm(c *gin.Context, fields map[string]any, profile gwayVideoProfile) (bool, error) {
	for _, key := range []string{"metadata", "parameters", "images", "videos", "audios", "materials", "input_reference", "ratio"} {
		if _, exists := fields[key]; exists {
			return false, fmt.Errorf("Studio video upload cannot be combined with %s", key)
		}
	}
	mode, _ := fields["mode"].(string)
	if !slices.Contains(profile.Modes, mode) {
		return false, fmt.Errorf("video mode is not available for this model")
	}
	ratio, _ := fields["aspect_ratio"].(string)
	if mode == "frames" && profile.Reference.FrameRatio != "" {
		ratio = profile.Reference.FrameRatio
		delete(fields, "size")
	} else if ratio != "" && !slices.Contains(profile.AspectRatios, ratio) {
		return false, fmt.Errorf("video aspect ratio is not available for this model")
	}
	delete(fields, "aspect_ratio")
	if ratio != "" {
		fields["ratio"] = ratio
	}
	delete(fields, gwayStudioUploadKey)
	delete(fields, "mode")
	form, err := common.ParseMultipartFormReusable(c)
	if err != nil {
		return false, err
	}
	defer form.RemoveAll()
	images, videos, audios, total := 0, 0, 0, 0
	for key, files := range form.File {
		idx := slices.IndexFunc(gwayStudioUploadFields, func(spec gwayUploadField) bool { return spec.form == key })
		if idx < 0 {
			return false, fmt.Errorf("unsupported Studio video reference field")
		}
		spec := gwayStudioUploadFields[idx]
		if (mode == "frames") != (spec.role != "") {
			return false, fmt.Errorf("reference files do not match the selected video mode")
		}
		for _, file := range files {
			if file.Size <= 0 || file.Size > model.GwayMaxReferenceFileSize ||
				!strings.HasPrefix(file.Header.Get("Content-Type"), spec.kind+"/") {
				return false, fmt.Errorf("each %s reference must have the matching media type and be at most 32 MiB", spec.kind)
			}
			total++
			switch spec.kind {
			case "image":
				images++
			case "video":
				videos++
			case "audio":
				audios++
			}
		}
	}
	if mode == "text" && total != 0 {
		return false, fmt.Errorf("text video cannot contain reference files")
	}
	if mode == "frames" && (len(form.File["first_frame"]) != 1 || len(form.File["end_frame"]) != 1) {
		return false, fmt.Errorf("first and end frame are both required")
	}
	if images > profile.Reference.Images || videos > profile.Reference.Videos ||
		audios > profile.Reference.Audios || total > model.GwayMaxReferenceFiles {
		return false, fmt.Errorf("reference count exceeds this model's supported media limits")
	}
	return videos > 0, nil
}

func buildGwayVideoBody(billing gwayVideoBilling, upstreamModel string) (io.Reader, error) {
	billing.Fields["model"] = upstreamModel
	data, err := common.Marshal(billing.Fields)
	if err != nil {
		return nil, err
	}
	return bytes.NewReader(data), nil
}

func (a *TaskAdaptor) buildGwayRequestBody(c *gin.Context, info *relaycommon.RelayInfo, billing gwayVideoBilling) (io.Reader, error) {
	billing.Fields = maps.Clone(billing.Fields)
	if !strings.HasPrefix(c.GetHeader("Content-Type"), "multipart/form-data") {
		return buildGwayVideoBody(billing, info.UpstreamModelName)
	}
	form, err := common.ParseMultipartFormReusable(c)
	if err != nil {
		return nil, fmt.Errorf("parse Gway reference files: %w", err)
	}
	defer form.RemoveAll()
	if billing.StudioUpload {
		for _, spec := range gwayStudioUploadFields {
			for _, file := range form.File[spec.form] {
				ref, err := a.uploadGwayMedia(c, info, file, spec.kind)
				if err != nil {
					return nil, err
				}
				item := map[string]string{"url": ref}
				if spec.role != "" {
					item["type"] = spec.role
				}
				items, _ := billing.Fields[spec.output].([]map[string]string)
				billing.Fields[spec.output] = append(items, item)
			}
		}
		return buildGwayVideoBody(billing, info.UpstreamModelName)
	}
	for _, key := range []string{"images", "videos", "audios", "materials"} {
		if text, ok := billing.Fields[key].(string); ok {
			var references []any
			if err := common.UnmarshalJsonStr(text, &references); err != nil {
				return nil, fmt.Errorf("Gway %s must be a JSON array", key)
			}
			billing.Fields[key] = references
		}
	}
	for field, files := range form.File {
		if field != "input_reference" && len(files) > 0 {
			return nil, fmt.Errorf("unsupported Gway reference file field: %s", field)
		}
	}
	files := form.File["input_reference"]
	if len(files) > model.GwayMaxReferenceFiles {
		return nil, fmt.Errorf("Gway supports at most 20 uploaded references")
	}
	if len(files) > 0 {
		if _, exists := billing.Fields["images"]; exists {
			return nil, fmt.Errorf("use either uploaded input_reference files or images")
		}
		for _, file := range files {
			if file.Size <= 0 || file.Size > model.GwayMaxReferenceFileSize {
				return nil, fmt.Errorf("Gway reference files must be nonempty and at most 32 MiB")
			}
		}
		references := make([]string, 0, len(files))
		for _, file := range files {
			reference, err := a.uploadGwayReference(c, info, file)
			if err != nil {
				return nil, err
			}
			references = append(references, reference)
		}
		billing.Fields["images"] = references
	}
	return buildGwayVideoBody(billing, info.UpstreamModelName)
}

func (a *TaskAdaptor) uploadGwayReference(c *gin.Context, info *relaycommon.RelayInfo, header *multipart.FileHeader) (string, error) {
	return a.uploadGwayMedia(c, info, header, "image")
}

func (a *TaskAdaptor) uploadGwayMedia(c *gin.Context, info *relaycommon.RelayInfo, header *multipart.FileHeader, kind string) (string, error) {
	file, err := header.Open()
	if err != nil {
		return "", fmt.Errorf("open Gway reference: %w", err)
	}
	defer file.Close()
	var prefix [512]byte
	n, err := io.ReadFull(file, prefix[:])
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return "", fmt.Errorf("read Gway reference: %w", err)
	}
	contentType := header.Header.Get("Content-Type")
	if contentType == "" || contentType == "application/octet-stream" {
		contentType = http.DetectContentType(prefix[:n])
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("kind", kind); err != nil {
		return "", err
	}
	partHeader := make(textproto.MIMEHeader)
	partHeader.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": "file", "filename": header.Filename}))
	partHeader.Set("Content-Type", contentType)
	part, err := writer.CreatePart(partHeader)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(part, io.MultiReader(bytes.NewReader(prefix[:n]), file)); err != nil {
		return "", fmt.Errorf("copy Gway reference: %w", err)
	}
	if err := writer.Close(); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, strings.TrimRight(a.baseURL, "/")+"/v1/media/upload", &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	client, err := service.GetHttpClientWithProxySettings(info.ChannelSetting.Proxy, info.ChannelSetting)
	if err != nil {
		return "", err
	}
	response, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("upload Gway reference: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Gway reference upload returned HTTP %d", response.StatusCode)
	}
	var result struct {
		Success bool `json:"success"`
		Data    struct {
			Items []struct {
				URL string `json:"url"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := common.DecodeJson(io.LimitReader(response.Body, 1<<20), &result); err != nil {
		return "", fmt.Errorf("invalid Gway reference upload response: %w", err)
	}
	if !result.Success || len(result.Data.Items) != 1 {
		return "", fmt.Errorf("Gway reference upload did not return one successful item")
	}
	reference := result.Data.Items[0].URL
	parsed, err := url.Parse(reference)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return "", fmt.Errorf("Gway reference upload returned an invalid URL")
	}
	return reference, nil
}
