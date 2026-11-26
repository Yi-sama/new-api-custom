package sub2api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
)

func (a *Adaptor) GetRequestURL(info *relaycommon.RelayInfo) (string, error) {
	if info.RelayMode == relayconstant.RelayModeCompletions {
		return relaycommon.GetFullRequestURL(info.ChannelBaseUrl, "/v1/chat/completions", info.ChannelType), nil
	}
	return a.Adaptor.GetRequestURL(info)
}

func (a *Adaptor) DoRequest(c *gin.Context, info *relaycommon.RelayInfo, body io.Reader) (any, error) {
	if info.RelayMode == relayconstant.RelayModeCompletions {
		// Inspect the original too: the shared chat DTO omits legacy-only fields.
		var original map[string]json.RawMessage
		if err := common.UnmarshalBodyReusable(c, &original); err != nil {
			return nil, types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		}
		payload, err := io.ReadAll(body)
		if err == nil {
			payload, err = completionRequestToChat(payload, original)
		}
		if err != nil {
			return nil, types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		}
		body = bytes.NewReader(payload)
	}
	// Use this adaptor, not the embedded receiver, so its URL override is used.
	return channel.DoApiRequest(a, c, info, body)
}

func completionRequestToChat(payload []byte, original map[string]json.RawMessage) ([]byte, error) {
	var request map[string]json.RawMessage
	if err := common.Unmarshal(payload, &request); err != nil {
		return nil, err
	}
	for _, fields := range []map[string]json.RawMessage{original, request} {
		var options struct {
			Echo     bool            `json:"echo"`
			BestOf   *int            `json:"best_of"`
			N        *int            `json:"n"`
			Logprobs json.RawMessage `json:"logprobs"`
			Suffix   *string         `json:"suffix"`
		}
		data, err := common.Marshal(fields)
		if err != nil {
			return nil, err
		}
		if err := common.Unmarshal(data, &options); err != nil {
			return nil, err
		}
		if options.Echo || options.BestOf != nil && *options.BestOf != 1 ||
			options.N != nil && *options.N != 1 ||
			options.Suffix != nil && *options.Suffix != "" ||
			len(options.Logprobs) > 0 && string(options.Logprobs) != "null" && string(options.Logprobs) != "false" {
			return nil, fmt.Errorf("Sub2API legacy completion conversion supports one text prompt, n=1, best_of=1, echo=false and no suffix or logprobs")
		}
	}

	var prompt any
	if value, ok := request["prompt"]; ok {
		if err := common.Unmarshal(value, &prompt); err != nil {
			return nil, err
		}
	}
	if list, ok := prompt.([]any); ok && len(list) == 1 {
		prompt = list[0]
	}
	if text, ok := prompt.(string); ok {
		var existing []dto.Message
		if len(request["messages"]) > 0 {
			if err := common.Unmarshal(request["messages"], &existing); err != nil {
				return nil, err
			}
		}
		messages, err := common.Marshal(append(existing, dto.Message{Role: "user", Content: text}))
		if err != nil {
			return nil, err
		}
		request["messages"] = messages
	} else if prompt != nil || len(request["messages"]) == 0 || string(request["messages"]) == "null" {
		return nil, fmt.Errorf("Sub2API legacy completion conversion requires a text prompt or a single-element text array")
	}
	for _, key := range []string{"prompt", "echo", "best_of", "suffix", "logprobs"} {
		delete(request, key)
	}
	return common.Marshal(request)
}

func (a *Adaptor) DoResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (any, *types.NewAPIError) {
	if info.RelayMode != relayconstant.RelayModeCompletions {
		return a.Adaptor.DoResponse(c, resp, info)
	}
	writer := &completionResponseWriter{ResponseWriter: c.Writer, stream: info.IsStream}
	previousWriter, previousMode := c.Writer, info.RelayMode
	c.Writer, info.RelayMode = writer, relayconstant.RelayModeChatCompletions
	defer func() { c.Writer, info.RelayMode = previousWriter, previousMode }()

	// Reuse chat parsing, token accounting, error handling and stream cancellation.
	usage, apiErr := a.Adaptor.DoResponse(c, resp, info)
	if apiErr != nil {
		return usage, apiErr
	}
	if err := writer.finish(); err != nil {
		return usage, types.NewErrorWithStatusCode(err, types.ErrorCodeBadResponseBody, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
	}
	return usage, nil
}

type completionResponseWriter struct {
	gin.ResponseWriter
	stream bool
	buffer bytes.Buffer
	err    error
}

func (w *completionResponseWriter) WriteHeader(code int) {
	w.Header().Del("Content-Length")
	w.ResponseWriter.WriteHeader(code)
}

func (w *completionResponseWriter) WriteString(value string) (int, error) {
	return w.Write([]byte(value))
}

func (w *completionResponseWriter) Write(data []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	w.buffer.Write(data)
	if !w.stream {
		return len(data), nil
	}
	for {
		index := bytes.Index(w.buffer.Bytes(), []byte("\n\n"))
		if index < 0 {
			break
		}
		frame := append([]byte(nil), w.buffer.Next(index+2)...)
		if bytes.HasPrefix(frame, []byte("data:")) {
			payload := bytes.TrimSpace(frame[5:])
			if string(payload) != "[DONE]" {
				converted, err := chatResponseToCompletion(payload, true)
				if err != nil {
					w.err = err
					return 0, err
				}
				frame = append(append([]byte("data: "), converted...), '\n', '\n')
			}
		}
		if _, err := w.ResponseWriter.Write(frame); err != nil {
			w.err = err
			return 0, err
		}
	}
	return len(data), nil
}

func (w *completionResponseWriter) Flush() {
	if !w.stream {
		w.err = w.finish()
	}
	if w.err == nil {
		w.ResponseWriter.Flush()
	}
}

func (w *completionResponseWriter) finish() error {
	if w.err != nil || w.buffer.Len() == 0 {
		return w.err
	}
	if w.stream {
		return fmt.Errorf("incomplete legacy completion stream frame")
	}
	payload, err := chatResponseToCompletion(w.buffer.Bytes(), false)
	if err != nil {
		return err
	}
	w.buffer.Reset()
	w.Header().Del("Content-Length")
	_, err = w.ResponseWriter.Write(payload)
	return err
}

func chatResponseToCompletion(payload []byte, stream bool) ([]byte, error) {
	var response map[string]json.RawMessage
	if err := common.Unmarshal(payload, &response); err != nil {
		return nil, err
	}
	if _, ok := response["error"]; ok {
		return payload, nil
	}
	var choices []map[string]json.RawMessage
	if err := common.Unmarshal(response["choices"], &choices); err != nil {
		return nil, err
	}
	field := "message"
	if stream {
		field = "delta"
	}
	for _, choice := range choices {
		var message struct {
			Content *string `json:"content"`
		}
		if err := common.Unmarshal(choice[field], &message); err != nil {
			return nil, err
		}
		text := ""
		if message.Content != nil {
			text = *message.Content
		}
		encoded, err := common.Marshal(text)
		if err != nil {
			return nil, err
		}
		choice["text"] = encoded
		choice["logprobs"] = json.RawMessage("null")
		delete(choice, field)
	}
	encoded, err := common.Marshal(choices)
	if err != nil {
		return nil, err
	}
	response["choices"] = encoded
	response["object"] = json.RawMessage(`"text_completion"`)
	return common.Marshal(response)
}
