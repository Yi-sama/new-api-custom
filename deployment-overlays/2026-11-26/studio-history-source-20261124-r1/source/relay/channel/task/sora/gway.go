package sora

import (
	"bytes"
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
)

const gwayBillingKey = "gway_video_billing"

type gwayVideoProfile struct {
	Currency        string   `json:"currency"`
	BillingUnit     string   `json:"billing_unit"`
	Durations       []int    `json:"durations"`
	Resolutions     []string `json:"resolutions"`
	RequireDuration bool     `json:"require_duration"`
}

type gwayVideoBilling struct {
	Fields    map[string]any
	Quantity  int
	UnitPrice float64
}

func (a *TaskAdaptor) isGway() bool {
	u, err := url.Parse(a.baseURL)
	return err == nil && (u.Hostname() == "gway.dev" || u.Hostname() == "www.gway.dev")
}

func normalizeGwayVideo(fields map[string]any, profile gwayVideoProfile) (gwayVideoBilling, error) {
	fail := func(message string) (gwayVideoBilling, error) {
		return gwayVideoBilling{}, fmt.Errorf("%s", message)
	}
	if (profile.Currency != "CNY" && profile.Currency != "USD") || (profile.BillingUnit != "second" && profile.BillingUnit != "request") ||
		len(profile.Durations) == 0 || len(profile.Resolutions) == 0 {
		return fail("Gway video billing profile is not configured")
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
		return fail("Gway video requests support exactly one output")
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
		return fail("this Gway model requires an explicit duration")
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
	base, baseFound := ratio_setting.GetModelPrice(name, false)
	price, priceFound := ratio_setting.GetModelPrice(name+"-"+resolution, false)
	if !baseFound || !priceFound || base <= 0 || price <= 0 ||
		math.IsNaN(base) || math.IsInf(base, 0) || math.IsNaN(price) || math.IsInf(price, 0) {
		return fail("Gway video price is not configured")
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
	quantity := 1
	if profile.BillingUnit == "second" {
		quantity = seconds
	}
	return gwayVideoBilling{Fields: fields, Quantity: quantity, UnitPrice: price}, nil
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
	var meta model.Model
	if err := model.DB.Where("model_name = ? AND status = ?", name, 1).First(&meta).Error; err != nil {
		return fail(fmt.Errorf("Gway model catalog is not configured"))
	}
	var parameters struct {
		Provider string           `json:"provider"`
		Video    gwayVideoProfile `json:"video"`
	}
	if err := common.UnmarshalJsonStr(meta.Parameters, &parameters); err != nil || parameters.Provider != "gway" {
		return fail(fmt.Errorf("Gway model billing profile is not configured"))
	}
	billing, err := normalizeGwayVideo(fields, parameters.Video)
	if err != nil {
		return fail(err)
	}
	c.Set(gwayBillingKey, billing)
	c.Set("task_request", relaycommon.TaskSubmitReq{
		Model: name, Prompt: fmt.Sprint(fields["prompt"]), Seconds: fmt.Sprint(fields["duration"]),
	})
	info.Action = constant.TaskActionTextGenerate
	return nil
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
	if len(files) > 20 {
		return nil, fmt.Errorf("Gway supports at most 20 uploaded references")
	}
	if len(files) > 0 {
		if _, exists := billing.Fields["images"]; exists {
			return nil, fmt.Errorf("use either uploaded input_reference files or images")
		}
		for _, file := range files {
			if file.Size <= 0 || file.Size > 32<<20 {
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
	if err := writer.WriteField("kind", "image"); err != nil {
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
