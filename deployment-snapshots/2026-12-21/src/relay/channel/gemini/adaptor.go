package gemini

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	appconstant "github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"

	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
)

type Adaptor struct {
}

func (a *Adaptor) ConvertGeminiRequest(c *gin.Context, info *relaycommon.RelayInfo, request *dto.GeminiChatRequest) (any, error) {
	if err := relayconvert.ApplyGeminiThinkingConfigChecked(request, info); err != nil {
		return nil, err
	}
	if len(request.Contents) > 0 {
		for i, content := range request.Contents {
			if i == 0 {
				if request.Contents[0].Role == "" {
					request.Contents[0].Role = "user"
				}
			}
			for _, part := range content.Parts {
				if part.FileData != nil {
					if part.FileData.MimeType == "" && strings.Contains(part.FileData.FileUri, "www.youtube.com") {
						part.FileData.MimeType = "video/webm"
					}
				}
			}
		}
	}
	return request, nil
}

func (a *Adaptor) ConvertClaudeRequest(c *gin.Context, info *relaycommon.RelayInfo, req *dto.ClaudeRequest) (any, error) {
	result, err := service.ConvertRequest(c, info, types.RelayFormatGemini, req)
	if err != nil {
		return nil, err
	}
	geminiRequest, ok := result.Value.(*dto.GeminiChatRequest)
	if !ok {
		return nil, fmt.Errorf("expected Gemini generateContent request, got %T", result.Value)
	}
	return geminiRequest, nil
}

func (a *Adaptor) ConvertAudioRequest(c *gin.Context, info *relaycommon.RelayInfo, request dto.AudioRequest) (io.Reader, error) {
	//TODO implement me
	return nil, errors.New("not implemented")
}

func (a *Adaptor) ConvertImageRequest(c *gin.Context, info *relaycommon.RelayInfo, request dto.ImageRequest) (any, error) {
	nanoBanana := strings.HasPrefix(info.UpstreamModelName, "nano-banana")
	if !nanoBanana && !strings.HasPrefix(info.UpstreamModelName, "imagen") {
		return nil, errors.New("image generation requires an imagen or nano-banana model")
	}

	// convert size to aspect ratio but allow user to specify aspect ratio
	aspectRatio := "1:1" // default aspect ratio
	size := strings.TrimSpace(request.Size)
	if size != "" {
		if strings.Contains(size, ":") {
			aspectRatio = size
		} else {
			switch strings.ToLower(size) {
			case "256x256", "512x512", "1024x1024":
				aspectRatio = "1:1"
			case "1536x1024":
				aspectRatio = "3:2"
			case "1024x1536":
				aspectRatio = "2:3"
			case "1024x1792":
				aspectRatio = "9:16"
			case "1792x1024":
				aspectRatio = "16:9"
			}
		}
	}

	if nanoBanana {
		if len(request.Mask) > 0 {
			return nil, errors.New("nano-banana masks are not supported")
		}
		if lo.FromPtrOr(request.N, uint(1)) != 1 {
			return nil, errors.New("nano-banana image generation requires n=1")
		}
		if lo.FromPtrOr(request.Stream, false) {
			return nil, errors.New("nano-banana Images streaming is not supported")
		}
		switch request.ResponseFormat {
		case "", "b64_json", "url":
		default:
			return nil, errors.New("response_format must be b64_json or url")
		}

		imageSize := "1K"
		switch strings.ToUpper(request.Quality) {
		case "", "AUTO", "STANDARD", "LOW", "MEDIUM", "1K":
		case "HD", "HIGH", "2K":
			imageSize = "2K"
		case "4K":
			imageSize = "4K"
		default:
			return nil, errors.New("unsupported nano-banana image quality")
		}
		switch strings.ToUpper(size) {
		case "", "AUTO", "1K", "256X256", "512X512", "1024X1024",
			"1536X1024", "1024X1536", "1024X1792", "1792X1024":
		case "2K", "2048X2048":
			imageSize = "2K"
		case "4K", "4096X4096":
			imageSize = "4K"
		default:
			switch size {
			case "1:1", "2:3", "3:2", "3:4", "4:3", "4:5", "5:4", "9:16", "16:9", "21:9":
			default:
				return nil, errors.New("unsupported nano-banana image size or aspect ratio")
			}
		}
		imageConfig, err := common.Marshal(map[string]string{
			"aspectRatio": aspectRatio,
			"imageSize":   imageSize,
		})
		if err != nil {
			return nil, err
		}
		parts, err := nanoBananaImageParts(c, request)
		if err != nil {
			return nil, err
		}
		if info.RelayMode == constant.RelayModeImagesEdits && len(parts) == 1 {
			return nil, errors.New("nano-banana image editing requires a reference image")
		}
		return dto.GeminiChatRequest{
			Contents: []dto.GeminiChatContent{{
				Role:  "user",
				Parts: parts,
			}},
			GenerationConfig: dto.GeminiChatGenerationConfig{
				ResponseModalities: []string{"TEXT", "IMAGE"},
				ImageConfig:        imageConfig,
			},
		}, nil
	}

	// build gemini imagen request
	geminiRequest := dto.GeminiImageRequest{
		Instances: []dto.GeminiImageInstance{
			{
				Prompt: request.Prompt,
			},
		},
		Parameters: dto.GeminiImageParameters{
			SampleCount:      int(lo.FromPtrOr(request.N, uint(1))),
			AspectRatio:      aspectRatio,
			PersonGeneration: "allow_adult", // default allow adult
		},
	}

	// Set imageSize when quality parameter is specified
	// Map quality parameter to imageSize (only supported by Standard and Ultra models)
	// quality values: auto, high, medium, low (for gpt-image-1), hd, standard (for dall-e-3)
	// imageSize values: 1K (default), 2K
	// https://ai.google.dev/gemini-api/docs/imagen
	// https://platform.openai.com/docs/api-reference/images/create
	if request.Quality != "" {
		imageSize := "1K" // default
		switch request.Quality {
		case "hd", "high":
			imageSize = "2K"
		case "2K":
			imageSize = "2K"
		case "standard", "medium", "low", "auto", "1K":
			imageSize = "1K"
		default:
			// unknown quality value, default to 1K
			imageSize = "1K"
		}
		geminiRequest.Parameters.ImageSize = imageSize
	}

	return geminiRequest, nil
}

func nanoBananaImageParts(c *gin.Context, request dto.ImageRequest) ([]dto.GeminiPart, error) {
	var references []string
	for _, raw := range [][]byte{request.Image, request.Images} {
		if len(raw) == 0 {
			continue
		}
		if common.GetJsonType(raw) == "array" {
			var images []string
			if err := common.Unmarshal(raw, &images); err != nil {
				return nil, errors.New("invalid nano-banana reference images")
			}
			references = append(references, images...)
		} else {
			var image string
			if err := common.Unmarshal(raw, &image); err != nil || image == "" {
				return nil, errors.New("invalid nano-banana reference image")
			}
			references = append(references, image)
		}
		if len(references) > dto.MaxImageN {
			return nil, errors.New("nano-banana reference image limit exceeded")
		}
	}
	limit := int64(appconstant.MaxFileDownloadMB) * 1024 * 1024
	if c != nil && c.Request != nil && c.Request.MultipartForm != nil {
		form := c.Request.MultipartForm
		if _, exists := form.Value["mask"]; exists || len(form.File["mask"]) > 0 {
			return nil, errors.New("nano-banana masks are not supported")
		}
		for field := range form.File {
			if field != "image" && field != "image[]" {
				return nil, errors.New("unsupported nano-banana reference file field")
			}
		}
		var uploadedBytes int64
		for _, field := range []string{"image", "image[]"} {
			for _, header := range form.File[field] {
				if header == nil || header.Size > limit-uploadedBytes || len(references) >= dto.MaxImageN {
					return nil, errors.New("nano-banana reference image limit exceeded")
				}
				file, err := header.Open()
				if err != nil {
					return nil, errors.New("could not open nano-banana reference image")
				}
				data, err := io.ReadAll(io.LimitReader(file, limit-uploadedBytes+1))
				file.Close()
				uploadedBytes += int64(len(data))
				if err != nil || uploadedBytes > limit {
					return nil, errors.New("could not read nano-banana reference image within the download limit")
				}
				mime := http.DetectContentType(data)
				references = append(references, "data:"+mime+";base64,"+base64.StdEncoding.EncodeToString(data))
			}
		}
	}
	parts := []dto.GeminiPart{{Text: request.Prompt}}
	var total int64
	for _, reference := range references {
		if reference == "" || int64(len(reference)) > limit*4/3+1024 {
			return nil, errors.New("invalid nano-banana reference image or download limit exceeded")
		}
		cached, err := service.LoadFileSource(c, types.NewFileSourceFromData(reference, ""), "nano-banana reference image")
		if err != nil {
			return nil, errors.New("could not load nano-banana reference image")
		}
		if c == nil {
			defer cached.Close()
		}
		if cached.Size > limit-total {
			return nil, errors.New("nano-banana reference images exceed the download limit")
		}
		total += cached.Size
		switch cached.MimeType {
		case "image/png", "image/jpeg", "image/webp", "image/heic", "image/heif":
		default:
			return nil, errors.New("unsupported nano-banana reference image format")
		}
		data, err := cached.GetBase64Data()
		if err != nil || data == "" {
			return nil, errors.New("could not read nano-banana reference image")
		}
		parts = append(parts, dto.GeminiPart{InlineData: &dto.GeminiInlineData{MimeType: cached.MimeType, Data: data}})
	}
	return parts, nil
}

// imagenDefaultSampleCount is the number of images Imagen generates when a
// request names none, as Google's GenAI SDK documents it ("currently 4").
const imagenDefaultSampleCount = 4

// OutboundImageCount reads the image count of an image request body:
// Imagen generates parameters.sampleCount images, and its default without
// one.
func (a *Adaptor) OutboundImageCount(body []byte) (*uint, error) {
	var request struct {
		Instances  any `json:"instances"`
		Parameters struct {
			SampleCount *uint `json:"sampleCount"`
		} `json:"parameters"`
	}
	if err := common.Unmarshal(body, &request); err != nil {
		return nil, err
	}
	if request.Parameters.SampleCount == nil && request.Instances != nil {
		return common.GetPointer(uint(imagenDefaultSampleCount)), nil
	}
	return request.Parameters.SampleCount, nil
}

func (a *Adaptor) Init(info *relaycommon.RelayInfo) {

}

func (a *Adaptor) GetRequestURL(info *relaycommon.RelayInfo) (string, error) {

	version := model_setting.GetGeminiVersionSetting(info.UpstreamModelName)

	if strings.HasPrefix(info.UpstreamModelName, "imagen") {
		return fmt.Sprintf("%s/%s/models/%s:predict", info.ChannelBaseUrl, version, info.UpstreamModelName), nil
	}

	if strings.HasPrefix(info.UpstreamModelName, "text-embedding") ||
		strings.HasPrefix(info.UpstreamModelName, "embedding") ||
		strings.HasPrefix(info.UpstreamModelName, "gemini-embedding") {
		action := "embedContent"
		if info.IsGeminiBatchEmbedding {
			action = "batchEmbedContents"
		}
		return fmt.Sprintf("%s/%s/models/%s:%s", info.ChannelBaseUrl, version, info.UpstreamModelName, action), nil
	}

	action := "generateContent"
	if info.IsStream {
		action = "streamGenerateContent?alt=sse"
		if info.RelayMode == constant.RelayModeGemini {
			info.DisablePing = true
		}
	}
	return fmt.Sprintf("%s/%s/models/%s:%s", info.ChannelBaseUrl, version, info.UpstreamModelName, action), nil
}

func (a *Adaptor) SetupRequestHeader(c *gin.Context, req *http.Header, info *relaycommon.RelayInfo) error {
	channel.SetupApiRequestHeader(info, c, req)
	if (info.RelayMode == constant.RelayModeImagesGenerations || info.RelayMode == constant.RelayModeImagesEdits) &&
		strings.HasPrefix(info.UpstreamModelName, "nano-banana") {
		req.Set("Content-Type", "application/json")
	}
	req.Set("x-goog-api-key", info.ApiKey)
	return nil
}

func (a *Adaptor) ConvertOpenAIRequest(c *gin.Context, info *relaycommon.RelayInfo, request *dto.GeneralOpenAIRequest) (any, error) {
	if request == nil {
		return nil, errors.New("request is nil")
	}
	result, err := service.ConvertRequest(c, info, types.RelayFormatGemini, request)
	if err != nil {
		return nil, err
	}
	return result.Value, nil
}

func (a *Adaptor) ConvertRerankRequest(c *gin.Context, relayMode int, request dto.RerankRequest) (any, error) {
	return nil, nil
}

func (a *Adaptor) ConvertEmbeddingRequest(c *gin.Context, info *relaycommon.RelayInfo, request dto.EmbeddingRequest) (any, error) {
	if request.Input == nil {
		return nil, errors.New("input is required")
	}
	// Gemini embeds text only. The request estimate billed for this channel
	// counts image, video and text parts, so a part must fail the request
	// instead of being dropped and charged without reaching Gemini.
	if items, ok := request.Input.([]any); ok && slices.ContainsFunc(items, func(item any) bool {
		_, isPart := item.(map[string]any)
		return isPart
	}) {
		return nil, types.NewErrorWithStatusCode(
			errors.New("gemini embedding models accept only plain text input; images, videos and other content parts are not supported"),
			types.ErrorCodeInvalidRequest,
			http.StatusBadRequest,
			types.ErrOptionWithSkipRetry(),
		)
	}

	inputs := request.ParseInput()
	if len(inputs) == 0 {
		return nil, errors.New("input is empty")
	}
	// We always build a batch-style payload with `requests`, so ensure we call the
	// batch endpoint upstream to avoid payload/endpoint mismatches.
	info.IsGeminiBatchEmbedding = true
	// process all inputs
	geminiRequests := make([]map[string]any, 0, len(inputs))
	for _, input := range inputs {
		geminiRequest := map[string]any{
			"model": fmt.Sprintf("models/%s", info.UpstreamModelName),
			"content": dto.GeminiChatContent{
				Parts: []dto.GeminiPart{
					{
						Text: input,
					},
				},
			},
		}

		// set specific parameters for different models
		// https://ai.google.dev/api/embeddings?hl=zh-cn#method:-models.embedcontent
		switch info.UpstreamModelName {
		case "text-embedding-004", "gemini-embedding-exp-03-07", "gemini-embedding-001":
			// Only newer models introduced after 2024 support OutputDimensionality
			dimensions := lo.FromPtrOr(request.Dimensions, 0)
			if dimensions > 0 {
				geminiRequest["outputDimensionality"] = dimensions
			}
		}
		geminiRequests = append(geminiRequests, geminiRequest)
	}

	return map[string]any{
		"requests": geminiRequests,
	}, nil
}

func (a *Adaptor) ConvertOpenAIResponsesRequest(c *gin.Context, info *relaycommon.RelayInfo, request dto.OpenAIResponsesRequest) (any, error) {
	result, err := service.ConvertRequest(c, info, types.RelayFormatGemini, &request)
	if err != nil {
		return nil, err
	}
	geminiRequest, ok := result.Value.(*dto.GeminiChatRequest)
	if !ok {
		return nil, fmt.Errorf("expected Gemini generateContent request, got %T", result.Value)
	}
	return geminiRequest, nil
}

func (a *Adaptor) DoRequest(c *gin.Context, info *relaycommon.RelayInfo, requestBody io.Reader) (any, error) {
	return channel.DoApiRequest(a, c, info, requestBody)
}

func (a *Adaptor) DoResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (usage any, err *types.NewAPIError) {
	if info.RelayMode == constant.RelayModeResponses {
		if info.IsStream {
			return GeminiResponsesStreamHandler(c, info, resp)
		}
		return GeminiResponsesHandler(c, info, resp)
	}

	if info.RelayMode == constant.RelayModeGemini {
		if strings.Contains(info.RequestURLPath, ":embedContent") ||
			strings.Contains(info.RequestURLPath, ":batchEmbedContents") {
			return NativeGeminiEmbeddingHandler(c, resp, info)
		}
		if info.IsStream {
			return GeminiTextGenerationStreamHandler(c, info, resp)
		} else {
			return GeminiTextGenerationHandler(c, info, resp)
		}
	}

	if strings.HasPrefix(info.UpstreamModelName, "imagen") {
		return GeminiImageHandler(c, info, resp)
	}

	if (info.RelayMode == constant.RelayModeImagesGenerations || info.RelayMode == constant.RelayModeImagesEdits) &&
		strings.HasPrefix(info.UpstreamModelName, "nano-banana") {
		return GeminiNanoBananaImageHandler(c, info, resp)
	}

	// check if the model is an embedding model
	if strings.HasPrefix(info.UpstreamModelName, "text-embedding") ||
		strings.HasPrefix(info.UpstreamModelName, "embedding") ||
		strings.HasPrefix(info.UpstreamModelName, "gemini-embedding") {
		return GeminiEmbeddingHandler(c, info, resp)
	}

	if info.IsStream {
		return GeminiChatStreamHandler(c, info, resp)
	} else {
		return GeminiChatHandler(c, info, resp)
	}

}

func (a *Adaptor) GetModelList() []string {
	return ModelList
}

func (a *Adaptor) GetChannelName() string {
	return ChannelName
}
