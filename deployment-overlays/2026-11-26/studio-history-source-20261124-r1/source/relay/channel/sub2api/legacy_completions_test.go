package sub2api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLegacyCompletionsRoundTrip(t *testing.T) {
	service.InitHttpClient()
	previousTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = previousTimeout })
	for _, stream := range []bool{false, true} {
		for _, forceFormat := range []bool{false, true} {
			name := "JSON"
			if stream {
				name = "SSE"
			}
			if forceFormat {
				name += " forced"
			}
			t.Run(name, func(t *testing.T) {
				upstreamRequests := make(chan map[string]any, 1)
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path != "/v1/chat/completions" {
						http.NotFound(w, r)
						return
					}
					body, err := io.ReadAll(r.Body)
					if err != nil {
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					var payload map[string]any
					if common.Unmarshal(body, &payload) != nil {
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					upstreamRequests <- payload
					w.Header().Set("Content-Type", "application/json")
					data := `{"id":"chatcmpl-legacy","object":"chat.completion","created":123,"model":"gpt-6.1-sol","choices":[{"index":0,"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`
					if stream {
						w.Header().Set("Content-Type", "text/event-stream")
						data = "data: " + `{"id":"chatcmpl-legacy","object":"chat.completion.chunk","created":123,"model":"gpt-6.1-sol","choices":[{"index":0,"delta":{"role":"assistant","content":"hello"},"finish_reason":null}]}` + "\n\n" +
							"data: " + `{"id":"chatcmpl-legacy","object":"chat.completion.chunk","created":123,"model":"gpt-6.1-sol","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}` + "\n\n" +
							"data: " + `{"id":"chatcmpl-legacy","object":"chat.completion.chunk","created":123,"model":"gpt-6.1-sol","choices":[],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}` + "\n\ndata: [DONE]\n\n"
					}
					_, _ = io.WriteString(w, data)
				}))
				defer upstream.Close()
				body := `{"model":"gpt-6.1-sol","prompt":["question"],"messages":[{"role":"system","content":"preserve system"}],"max_tokens":0,"temperature":0,"top_p":0,"n":1,"echo":false,"best_of":1}`
				recorder := httptest.NewRecorder()
				ctx, _ := gin.CreateTestContext(recorder)
				ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/completions", strings.NewReader(body))
				ctx.Request.Header.Set("Content-Type", "application/json")
				info := &relaycommon.RelayInfo{
					IsStream: stream, ShouldIncludeUsage: true, StartTime: time.Now(),
					RelayMode: relayconstant.RelayModeCompletions, RelayFormat: types.RelayFormatOpenAI,
					RequestURLPath: "/v1/completions", OriginModelName: "gpt-6.1-sol",
					ChannelMeta: &relaycommon.ChannelMeta{
						ChannelType: constant.ChannelTypeSub2API, ChannelBaseUrl: upstream.URL,
						UpstreamModelName: "gpt-6.1-sol",
						ChannelSetting:    dto.ChannelSettings{ForceFormat: forceFormat},
					},
				}
				adaptor := &Adaptor{}
				adaptor.Init(info)
				rawResponse, err := adaptor.DoRequest(ctx, info, strings.NewReader(body))
				require.NoError(t, err)
				response := rawResponse.(*http.Response)
				require.Equal(t, http.StatusOK, response.StatusCode, "legacy request must use an available upstream path")
				payload := <-upstreamRequests
				assert.NotContains(t, payload, "prompt")
				assert.NotContains(t, payload, "echo")
				assert.NotContains(t, payload, "best_of")
				assert.Equal(t, float64(0), payload["max_tokens"])
				assert.Equal(t, float64(0), payload["temperature"])
				assert.Equal(t, float64(0), payload["top_p"])
				assert.Equal(t, []any{
					map[string]any{"role": "system", "content": "preserve system"},
					map[string]any{"role": "user", "content": "question"},
				}, payload["messages"])
				previousWriter := ctx.Writer
				usage, apiErr := adaptor.DoResponse(ctx, response, info)
				require.Nil(t, apiErr)
				require.NotNil(t, usage)
				assert.Equal(t, 5, usage.(*dto.Usage).TotalTokens)
				assert.Equal(t, relayconstant.RelayModeCompletions, info.RelayMode)
				assert.Same(t, previousWriter, ctx.Writer)
				if stream {
					assert.Contains(t, recorder.Body.String(), `"object":"text_completion"`)
					assert.Contains(t, recorder.Body.String(), `"text":"hello"`)
					assert.NotContains(t, recorder.Body.String(), `"delta"`)
					assert.NotContains(t, recorder.Body.String(), `"message"`)
					assert.Equal(t, 1, strings.Count(recorder.Body.String(), "data: [DONE]"))
				} else {
					var result map[string]any
					require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &result))
					assert.Equal(t, "text_completion", result["object"])
					choice := result["choices"].([]any)[0].(map[string]any)
					assert.Equal(t, "hello", choice["text"])
					assert.NotContains(t, choice, "message")
					assert.Equal(t, "stop", choice["finish_reason"])
					assert.Empty(t, recorder.Header().Get("Content-Length"))
				}
			})
		}
	}
}

func TestLegacyCompletionsRejectUnsupportedWithoutUpstreamCall(t *testing.T) {
	service.InitHttpClient()
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer upstream.Close()
	for _, body := range []string{
		`{"model":"m","prompt":["first","second"]}`,
		`{"model":"m","prompt":[1,2]}`,
		`{"model":"m","prompt":"hello","echo":true}`,
		`{"model":"m","prompt":"hello","best_of":2}`,
		`{"model":"m","prompt":"hello","n":0}`,
		`{"model":"m","prompt":"hello","suffix":"world"}`,
	} {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/completions", strings.NewReader(body))
		ctx.Request.Header.Set("Content-Type", "application/json")
		info := &relaycommon.RelayInfo{
			RelayMode: relayconstant.RelayModeCompletions,
			ChannelMeta: &relaycommon.ChannelMeta{
				ChannelType: constant.ChannelTypeSub2API, ChannelBaseUrl: upstream.URL,
			},
		}
		// Simulate the ordinary DTO dropping legacy-only fields.
		var request dto.GeneralOpenAIRequest
		require.NoError(t, common.Unmarshal([]byte(body), &request))
		emitted, err := common.Marshal(request)
		require.NoError(t, err)
		result, err := (&Adaptor{}).DoRequest(ctx, info, strings.NewReader(string(emitted)))
		require.Error(t, err)
		assert.Nil(t, result)
		var apiErr *types.NewAPIError
		require.ErrorAs(t, err, &apiErr)
		assert.Equal(t, http.StatusBadRequest, apiErr.StatusCode)
	}
	assert.Zero(t, calls)
}
