package openai

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"

	"github.com/MoeForge/moego/ojson"
	"github.com/gin-gonic/gin"
)

// OpenaiImageHandler handles non-streaming OpenAI image responses
// (generations/edits), returning the parsed usage for billing.
func OpenaiImageHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	defer service.CloseResponseBodyGracefully(resp)

	responseBody, usage, apiErr := readOpenAIImageJSON(c, info, resp)
	if apiErr != nil {
		return nil, apiErr
	}
	service.IOCopyBytesGracefully(c, resp, responseBody)
	return usage, nil
}

func emptyOpenAIImageError() *types.NewAPIError {
	return types.NewOpenAIError(errors.New("upstream returned no generated image"),
		types.ErrorCodeEmptyResponse, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
}

// Compatible providers sometimes omit error.type or include an empty error
// on success. Check the original field before the DTO assigns a string error
// its synthetic type, and preserve the provider's message and code verbatim.
func openAIImageProviderError(field any) *types.OpenAIError {
	switch value := field.(type) {
	case string:
		if strings.TrimSpace(value) == "" {
			return nil
		}
	case bool:
		if !value {
			return nil
		}
	case []any:
		if len(value) == 0 {
			return nil
		}
	}
	providerErr := dto.GetOpenAIError(field)
	if providerErr == nil {
		return nil
	}
	if strings.TrimSpace(providerErr.Type) != "" || strings.TrimSpace(providerErr.Message) != "" {
		return providerErr
	}
	code, isString := providerErr.Code.(string)
	if providerErr.Code == nil || (isString && strings.TrimSpace(code) == "") {
		return nil
	}
	return providerErr
}

// Decode error fields independently of usage. Malformed usage must not hide
// an explicit error, and a top-level progress message alone is not an error.
type openAIImageStreamEvent struct {
	Type    string `json:"type"`
	Error   any    `json:"error"`
	Message any    `json:"message"`
	Code    any    `json:"code"`
}

func (event openAIImageStreamEvent) providerError() *types.NewAPIError {
	providerErr := openAIImageProviderError(event.Error)
	if providerErr == nil {
		switch strings.ToLower(strings.TrimSpace(event.Type)) {
		case "error", "upstream_error":
			providerErr = &types.OpenAIError{Type: event.Type}
		default:
			return nil
		}
	}
	message, _ := event.Message.(string)
	providerErr.Message = cmp.Or(providerErr.Message, message, "upstream image stream returned an error")
	if providerErr.Code == nil {
		providerErr.Code = event.Code
	}
	if providerErr.Code == nil {
		providerErr.Code = types.ErrorCodeBadResponse
	}
	return types.WithOpenAIError(*providerErr, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
}

// Validate before either JSON passthrough or SSE conversion commits a success.
// UpdateImageCount intentionally ignores zero, so an empty result must take
// the relay's failure/refund path instead of settling the reservation.
func readOpenAIImageJSON(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) ([]byte, *dto.Usage, *types.NewAPIError) {
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, types.NewOpenAIError(err, types.ErrorCodeReadResponseBodyFailed, http.StatusInternalServerError)
	}
	if len(bytes.TrimSpace(responseBody)) == 0 {
		return nil, nil, emptyOpenAIImageError()
	}

	// Only decode usage/error to avoid copying large b64_json strings.
	var usageResp dto.SimpleResponse
	if err := common.Unmarshal(responseBody, &usageResp); err != nil {
		return nil, nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
	}
	if providerErr := openAIImageProviderError(usageResp.Error); providerErr != nil {
		cause := types.WithOpenAIError(*providerErr, resp.StatusCode, types.ErrOptionWithSkipRetry())
		if resp.StatusCode == http.StatusOK && c.Request != nil {
			service.CaptureStudioImageError(c.Request.Context(), cause, responseBody)
		}
		return nil, nil, cause
	}
	count := openaiImageResponseCount(responseBody)
	if count == 0 {
		return nil, nil, emptyOpenAIImageError()
	}
	info.UpdateImageCount(count)
	normalizeOpenAIUsage(&usageResp.Usage)
	applyUsagePostProcessing(info, &usageResp.Usage, responseBody)
	return responseBody, &usageResp.Usage, nil
}

// openaiImageResponseCount counts billable images in an OpenAI-format image
// response body. An object-shaped data is one image when it carries url or
// b64_json. For arrays the count is the larger of the url-bearing and the
// b64_json-bearing entry counts: a standard response uses one response_format
// so this equals the entry count, an upstream that splits one image into a url
// entry and a b64_json entry bills once, and entries without any image payload
// bill nothing. A zero result means the upstream returned no image.
func openaiImageResponseCount(responseBody []byte) int64 {
	data := ojson.GetBytesNoCopy(responseBody, "data")
	if data.IsObject() {
		if openaiImageDataHasField(data, "url") || openaiImageDataHasField(data, "b64_json") {
			return 1
		}
		return 0
	}
	if !data.IsArray() {
		return 0
	}
	var urls, b64s int64
	data.ForEach(func(_, item ojson.Result) bool {
		if openaiImageDataHasField(item, "url") {
			urls++
		}
		if openaiImageDataHasField(item, "b64_json") {
			b64s++
		}
		return true
	})
	return max(urls, b64s)
}

// openaiImageDataHasField reports whether an image data entry carries a
// non-empty string value for field.
func openaiImageDataHasField(item ojson.Result, field string) bool {
	value := item.Get(field)
	return value.Type == ojson.String && strings.TrimSpace(value.Str) != ""
}

// normalizeOpenAIUsage maps the OpenAI Images usage shape (input_tokens /
// output_tokens / input_tokens_details / output_tokens_details) onto the
// canonical prompt/completion fields. It is used only on the OpenAI image
// relay paths (generations/edits, streaming and non-streaming): the image
// API never returns prompt_tokens / completion_tokens, so the overwrite (=)
// semantics here are equivalent to the previous additive (+=) behavior while
// avoiding any future double-counting if both field sets are ever populated.
// Do not reuse this on chat/embedding paths without revisiting the overwrite
// semantics.
func normalizeOpenAIUsage(usage *dto.Usage) {
	if usage == nil {
		return
	}
	if usage.InputTokens != 0 {
		usage.PromptTokens = usage.InputTokens
	}
	if usage.OutputTokens != 0 {
		usage.CompletionTokens = usage.OutputTokens
	}
	if usage.InputTokensDetails != nil {
		usage.PromptTokensDetails = usage.InputTokensDetails.Clone()
	}
	if usage.OutputTokensDetails != nil {
		usage.CompletionTokenDetails = *usage.OutputTokensDetails
	}
	if usage.TotalTokens == 0 {
		usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	}
}

func OpenaiImageStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		logger.LogError(c, common.LogText("invalid image stream response"))
		return nil, types.NewOpenAIError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}

	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return OpenaiImageHandler(c, info, resp)
	}
	if !strings.Contains(contentType, "text/event-stream") {
		return openaiImageJSONAsStreamHandler(c, info, resp)
	}
	// Reuse the shared streaming engine (helper.StreamScannerHandler) so the
	// image streaming path gets the same ping keepalive, streaming-timeout
	// watchdog, client-disconnect detection, panic recovery and goroutine
	// cleanup as every other relay stream. The scanner delivers only the
	// "data:" payload, so the SSE "event:" line is rebuilt from the JSON "type"
	// field (real OpenAI image events keep event == type).
	usage := &dto.Usage{}
	var lastStreamData []byte
	var completedImages int64
	var writeFailed bool
	var streamErr *types.NewAPIError

	helper.StreamScannerHandler(c, resp, info, func(data string, sr *helper.StreamResult) {
		raw := common.StringToByteSlice(data)
		lastStreamData = raw
		var event openAIImageStreamEvent
		if common.Unmarshal(raw, &event) == nil {
			if providerErr := event.providerError(); providerErr != nil {
				sr.Error(errors.New(providerErr.Error()))
				if streamErr == nil {
					streamErr = providerErr
				}
			}
			if event.Type == "image_generation.completed" || event.Type == "image_edit.completed" {
				// Do not emit a failed frame as a completed image. Keep scanning
				// so client disconnects retain their existing billing semantics.
				if streamErr != nil {
					return
				}
				image := ojson.Parse(data)
				if !openaiImageDataHasField(image, "url") && !openaiImageDataHasField(image, "b64_json") {
					return
				}
				completedImages++
			}
		}
		var chunk struct {
			Usage dto.Usage `json:"usage"`
		}
		if err := common.Unmarshal(raw, &chunk); err == nil {
			normalizeOpenAIUsage(&chunk.Usage)
			if service.ValidUsage(&chunk.Usage) {
				usage = &chunk.Usage
			}
		}
		if err := writeOpenaiImageStreamChunk(c, event.Type, data); err != nil {
			writeFailed = true
			sr.Stop(err)
		}
	})

	// Only trust completedImages when upstream finished the stream (done/eof).
	// On client-side aborts (client_gone, or handler_stop from a failed client
	// write) the counter undercounts what upstream actually generated and
	// charged, so keep the requested n — otherwise a client could pay for one
	// image by disconnecting right after the first completed event. The abort
	// guard only blocks lowering the charge: if completed events already
	// exceed the recorded n, bill the higher actual count regardless.
	if info.StreamStatus != nil {
		// The scanner may see [DONE] before a queued client write fails.
		upstreamFinished := !writeFailed && (info.StreamStatus.EndReason == relaycommon.StreamEndReasonDone ||
			info.StreamStatus.EndReason == relaycommon.StreamEndReasonEOF)
		if upstreamFinished && (streamErr != nil || completedImages == 0) {
			if streamErr == nil {
				streamErr = emptyOpenAIImageError()
			}
			info.StreamStatus.MarkFailed(string(streamErr.GetErrorCode()), string(streamErr.GetErrorType()), streamErr.StatusCode)
			return nil, streamErr
		}
		if upstreamFinished || completedImages > int64(info.RequestedImageCount()) {
			info.UpdateImageCount(completedImages)
		}
		// Re-emit the scanner's [DONE] only after checking for an empty stream.
		if upstreamFinished && info.StreamStatus.EndReason == relaycommon.StreamEndReasonDone {
			helper.Done(c)
		}
	}
	applyUsagePostProcessing(info, usage, lastStreamData)
	return usage, nil
}

// writeOpenaiImageStreamChunk rebuilds the SSE frame for an image stream chunk:
// it emits an "event:" line derived from the JSON "type" field (when present)
// followed by the verbatim "data:" payload, mirroring helper.ResponseChunkData.
func writeOpenaiImageStreamChunk(c *gin.Context, eventType, data string) error {
	if eventName := strings.TrimSpace(eventType); eventName != "" {
		return helper.ResponseChunkData(c, dto.ResponsesStreamResponse{Type: eventName}, data)
	}
	return helper.StringData(c, data)
}

func openaiImageJSONAsStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	defer service.CloseResponseBodyGracefully(resp)

	responseBody, usage, apiErr := readOpenAIImageJSON(c, info, resp)
	if apiErr != nil {
		return nil, apiErr
	}

	helper.SetEventStreamHeaders(c)
	c.Status(http.StatusOK)

	created := ojson.GetBytes(responseBody, "created").Int()
	if created == 0 {
		created = time.Now().Unix()
	}
	if info != nil {
		info.SetFirstResponseTime()
	}

	validUsage := service.ValidUsage(usage)
	var usageJSON []byte
	if validUsage {
		var err error
		usageJSON, err = common.Marshal(usage)
		if err != nil {
			return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
		}
	}

	// ojson.Result.Array returns the element list for an array and a single
	// element for an object-shaped data. The results share memory with
	// responseBody, which stays unchanged here, so the fields are forwarded
	// without copying. Entries without url or b64_json carry no image and are
	// not forwarded.
	emitted := 0
	for _, image := range ojson.GetBytesNoCopy(responseBody, "data").Array() {
		if !openaiImageDataHasField(image, "url") && !openaiImageDataHasField(image, "b64_json") {
			continue
		}
		payload := ojson.NewDocString(`{"type":"image_generation.completed"}`)
		if err := payload.Set("created_at", created); err != nil {
			return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
		}
		if validUsage {
			if err := payload.SetRawBytes("usage", usageJSON); err != nil {
				return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
			}
		}
		// The event keeps its field order with b64_json last. The Doc writes
		// the event once, so the large blob is copied only into the output.
		for _, field := range []string{"url", "revised_prompt", "b64_json"} {
			value := image.Get(field)
			if value.Type != ojson.String || value.Raw == `""` {
				continue
			}
			if err := payload.SetRaw(field, value.Raw); err != nil {
				return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
			}
		}
		if writeErr := helper.ResponseChunkData(c, dto.ResponsesStreamResponse{Type: "image_generation.completed"}, payload.String()); writeErr != nil {
			if info != nil && info.StreamStatus != nil {
				info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonClientGone, writeErr)
			}
			return usage, nil
		}
		emitted++
	}
	if err := writeOpenaiImageStreamDone(c); err != nil {
		if info != nil && info.StreamStatus != nil {
			info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonClientGone, err)
		}
		return usage, nil
	}
	if info != nil {
		info.ReceivedResponseCount += emitted
		if info.StreamStatus == nil {
			info.StreamStatus = relaycommon.NewStreamStatus()
		}
		info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonDone, nil)
	}
	return usage, nil
}

func writeOpenaiImageStreamDone(c *gin.Context) error {
	return helper.StringData(c, "[DONE]")
}
