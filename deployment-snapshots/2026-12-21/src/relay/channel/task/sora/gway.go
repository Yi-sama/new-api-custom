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
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/yisama/video"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const gwayBillingKey = "gway_video_billing"

type gwayVideoProfile = model.GwayVideoProfile

type gwayVideoBilling struct {
	Fields       map[string]any
	Quantity     int
	UnitPrice    float64
	Quote        *model.GwayVideoQuote
	StudioUpload bool
}

func (a *TaskAdaptor) isGway() bool {
	return video.IsGway(a.baseURL)
}

func normalizeGwayVideo(fields map[string]any, profile gwayVideoProfile) (gwayVideoBilling, error) {
	return normalizeGwayVideoWithRates(fields, profile, nil)
}

func normalizeGwayVideoWithRates(fields map[string]any, profile gwayVideoProfile, rates *model.GwayVideoRates) (gwayVideoBilling, error) {
	return normalizeGwayVideoRequest(fields, profile, rates, false)
}

func videoProfile(p model.GwayVideoProfile) video.Profile {
	return video.Profile{
		Currency: p.Currency, BillingUnit: p.BillingUnit,
		Durations: p.Durations, Resolutions: p.Resolutions, AspectRatios: p.AspectRatios,
		RequireDuration: p.RequireDuration, MaxSeconds: relaycommon.MaxTaskDurationSeconds,
	}
}

func normalizeGwayVideoRequest(fields map[string]any, profile gwayVideoProfile, rates *model.GwayVideoRates, uploadedVideo bool) (gwayVideoBilling, error) {
	selection, err := video.NormalizeGway(fields, videoProfile(profile), common.UnmarshalJsonStr)
	if err != nil {
		return gwayVideoBilling{}, err
	}
	name, resolution, seconds := selection.Name, selection.Resolution, selection.Seconds
	if rates != nil {
		reference, err := video.GwayHasReferenceVideo(fields, common.UnmarshalJsonStr)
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
	upload, managed := fields[video.GwayStudioUploadKey]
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
	info.Action = constant.TaskActionTextToVideo
	return nil
}

var gwayUploadLimits = video.GwayUploadLimits{
	MaxFiles: model.GwayMaxReferenceFiles, MaxFileBytes: model.GwayMaxReferenceFileSize,
}

func validateGwayStudioVideoForm(c *gin.Context, fields map[string]any, profile gwayVideoProfile) (bool, error) {
	studio := video.GwayStudioProfile{
		GwayUploadLimits: gwayUploadLimits, Modes: profile.Modes, AspectRatios: profile.AspectRatios,
		FrameRatio: profile.Reference.FrameRatio, Images: profile.Reference.Images,
		Videos: profile.Reference.Videos, Audios: profile.Reference.Audios,
	}
	mode, err := studio.Normalize(fields)
	if err != nil {
		return false, err
	}
	form, err := common.ParseMultipartFormReusable(c)
	if err != nil {
		return false, err
	}
	defer form.RemoveAll()
	return studio.ValidateFiles(mode, form)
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
	err = video.MapGwayReferences(billing.Fields, form, billing.StudioUpload, gwayUploadLimits, common.UnmarshalJsonStr,
		func(file *multipart.FileHeader, kind string) (string, error) {
			return a.uploadGwayMedia(c, info, file, kind)
		})
	if err != nil {
		return nil, err
	}
	return buildGwayVideoBody(billing, info.UpstreamModelName)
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
	var result video.GwayUploadResult
	if err := common.DecodeJson(io.LimitReader(response.Body, 1<<20), &result); err != nil {
		return "", fmt.Errorf("invalid Gway reference upload response: %w", err)
	}
	return result.ReferenceURL()
}
