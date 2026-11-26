package common

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	hostcommon "github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTokenFastModeSupportedRequestsOnly(t *testing.T) {
	originalGroups := setting.FastModeAllowedGroups2JSONString()
	t.Cleanup(func() { require.NoError(t, setting.UpdateFastModeAllowedGroupsByJSONString(originalGroups)) })
	require.NoError(t, setting.UpdateFastModeAllowedGroupsByJSONString(`["gpt-paid"]`))
	for _, tc := range []struct {
		name    string
		model   string
		channel int
		mode    int
		enabled bool
		want    bool
	}{
		{"default off", "gpt-6.1-sol", constant.ChannelTypeOpenAI, relayconstant.RelayModeResponses, false, false},
		{"responses", "gpt-6.1-sol", constant.ChannelTypeOpenAI, relayconstant.RelayModeResponses, true, true},
		{"codex", "gpt-5.6-sol", constant.ChannelTypeCodex, relayconstant.RelayModeResponses, true, true},
		{"sub2api responses", "gpt-6.1-sol", constant.ChannelTypeSub2API, relayconstant.RelayModeResponses, true, true},
		{"sub2api chat", "gpt-6.1-sol", constant.ChannelTypeSub2API, relayconstant.RelayModeChatCompletions, true, true},
		{"sub2api off", "gpt-6.1-sol", constant.ChannelTypeSub2API, relayconstant.RelayModeResponses, false, false},
		{"chat snapshot", "gpt-4.1-2025-04-14", constant.ChannelTypeOpenAI, relayconstant.RelayModeChatCompletions, true, true},
		{"image", "gpt-image-2", constant.ChannelTypeOpenAI, relayconstant.RelayModeImagesGenerations, true, false},
		{"embedding", "text-embedding-3-small", constant.ChannelTypeOpenAI, relayconstant.RelayModeEmbeddings, true, false},
		{"other provider", "claude-opus-5", constant.ChannelTypeOpenAI, relayconstant.RelayModeChatCompletions, true, false},
		{"fine tune", "ft:gpt-4.1:org:name:id", constant.ChannelTypeOpenAI, relayconstant.RelayModeChatCompletions, true, false},
		{"compact", "gpt-6.1-sol", constant.ChannelTypeOpenAI, relayconstant.RelayModeResponsesCompact, true, false},
		{"realtime", "gpt-4o-realtime-preview", constant.ChannelTypeOpenAI, relayconstant.RelayModeRealtime, true, false},
		{"non OpenAI channel", "gpt-6.1-sol", constant.ChannelTypeAnthropic, relayconstant.RelayModeChatCompletions, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info := &RelayInfo{TokenFastMode: tc.enabled, RelayMode: tc.mode, UsingGroup: "gpt-paid",
				ChannelMeta: &ChannelMeta{ChannelType: tc.channel, UpstreamModelName: tc.model}}
			info.ConfigureFastMode()
			assert.Equal(t, tc.want, info.FastMode)
			assert.Equal(t, 1.0, info.FastModeBillingRatio(), "capability alone is not a chargeable Fast response")
		})
	}
}

func TestTokenFastModeUsesSelectedGroupAndResetsOnRetry(t *testing.T) {
	originalGroups := setting.FastModeAllowedGroups2JSONString()
	t.Cleanup(func() { require.NoError(t, setting.UpdateFastModeAllowedGroupsByJSONString(originalGroups)) })
	require.NoError(t, setting.UpdateFastModeAllowedGroupsByJSONString(`["gpt-paid"]`))
	info := &RelayInfo{
		TokenFastMode: true, TokenGroup: "auto", UserGroup: "default", UsingGroup: "gpt-paid",
		RelayMode:   relayconstant.RelayModeResponses,
		ChannelMeta: &ChannelMeta{ChannelType: constant.ChannelTypeOpenAI, UpstreamModelName: "gpt-6.1-sol"},
	}
	info.ConfigureFastMode()
	require.True(t, info.FastMode)
	info.FastModeRequested = true
	info.FastModeTier = "priority"
	info.FastModeProtocol = "codex-oauth-priority-v1"
	info.UsingGroup = "other"
	info.ConfigureFastMode()
	assert.False(t, info.FastMode)
	assert.False(t, info.FastModeRequested)
	assert.Empty(t, info.FastModeTier)
	assert.Empty(t, info.FastModeProtocol)
	assert.Equal(t, 1.0, info.FastModeBillingRatio())
	reader := strings.NewReader(`{"model":"gpt-6.1-sol","input":"hello"}`)
	body, closer, err := info.FastModeRequestBody(reader)
	require.NoError(t, err)
	assert.Same(t, reader, body, "disallowed groups must not receive injected priority")
	assert.Nil(t, closer)
	info.TokenGroup = "gpt-paid"
	info.UsingGroup = "auto"
	info.ConfigureFastMode()
	assert.False(t, info.FastMode, "the Key group must not override the selected group")
	info.UsingGroup = "gpt-paid"
	require.NoError(t, setting.UpdateFastModeAllowedGroupsByJSONString(`[]`))
	info.ConfigureFastMode()
	assert.False(t, info.FastMode, "empty selection disables all Fast requests")
}

func TestTokenFastModeFinalBodyAndDowngrade(t *testing.T) {
	info := &RelayInfo{FastMode: true}
	info.PriceData.AddOtherRatio("fast_mode", 1.5)
	raw := `{"model":"gpt-6.1-sol","service_tier":"flex","store":false,"temperature":0,"input":"hello","extra":9007199254740993}`
	body, closer, err := info.FastModeRequestBody(strings.NewReader(raw))
	require.NoError(t, err)
	require.NotNil(t, closer)
	defer closer.Close()
	data, err := io.ReadAll(body)
	require.NoError(t, err)
	assert.JSONEq(t, `{"model":"gpt-6.1-sol","service_tier":"priority","store":false,"temperature":0,"input":"hello","extra":9007199254740993}`, string(data))
	assert.True(t, info.FastModeRequested)
	assert.Equal(t, 100.0, info.PriceData.ApplyOtherRatiosToFloat(100), "an upstream that omits its tier must settle at Standard")
	info.ObserveFastModeTier([]byte(`{"type":"response.completed","response":{"service_tier":"default"}}`))
	assert.Equal(t, 1.0, info.FastModeBillingRatio())
	assert.Equal(t, 100.0, info.PriceData.ApplyOtherRatiosToFloat(100))
	info.ObserveFastModeTier([]byte(`{"service_tier":"fast"}`))
	assert.Equal(t, 150.0, info.PriceData.ApplyOtherRatiosToFloat(100), "a second tier event must not stack the multiplier")
}

func TestTokenFastModeOffLeavesBodyAndBillingRulesUnchanged(t *testing.T) {
	info := &RelayInfo{}
	raw := `{"model":"gpt-6.1-sol", "service_tier":"flex"}`
	reader := strings.NewReader(raw)
	body, closer, err := info.FastModeRequestBody(reader)
	require.NoError(t, err)
	assert.Same(t, reader, body)
	assert.Nil(t, closer)
	standard, err := info.FastModeStandardBillingBody([]byte(raw))
	require.NoError(t, err)
	assert.Equal(t, raw, string(standard))
}

func TestTokenFastModeProtocolTrustAndRetry(t *testing.T) {
	for _, tc := range []struct {
		name      string
		trusted   bool
		requested bool
		marker    string
		tier      string
		ratio     float64
	}{
		{"trusted OAuth default echo", true, true, "codex-oauth-priority-v1", "default", 1},
		{"trusted marker without tier", true, true, "codex-oauth-priority-v1", "", 1},
		{"unknown tier", true, true, "codex-oauth-priority-v1", "unknown", 1},
		{"confirmed priority", false, true, "", "priority", 1.5},
		{"confirmed fast", true, true, "codex-oauth-priority-v1", "fast", 1.5},
		{"untrusted marker", false, true, "codex-oauth-priority-v1", "default", 1},
		{"missing marker", true, true, "", "default", 1},
		{"unknown protocol", true, true, "unknown", "default", 1},
		{"Fast not sent", true, false, "codex-oauth-priority-v1", "default", 1},
		{"explicit flex remains cheaper", true, true, "codex-oauth-priority-v1", "flex", 1},
		{"explicit standard remains cheaper", true, true, "codex-oauth-priority-v1", "standard", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info := &RelayInfo{FastMode: true, FastModeRequested: tc.requested, FastModeTier: tc.tier,
				ChannelMeta: &ChannelMeta{ChannelSetting: dto.ChannelSettings{TrustSub2APIFastProtocol: tc.trusted}}}
			header := make(http.Header)
			header.Set("X-Sub2API-Fast-Protocol", tc.marker)
			info.ObserveFastModeProtocol(header)
			assert.Equal(t, tc.ratio, info.FastModeBillingRatio())
			info.ObserveFastModeProtocol(nil)
			assert.Empty(t, info.FastModeProtocol, "a later attempt must not inherit OAuth provenance")
			assert.Equal(t, tc.ratio, info.FastModeBillingRatio(), "protocol provenance must not decide the surcharge")
		})
	}
}

func TestAssistantFastModeIsRequestScoped(t *testing.T) {
	for _, tokenName := range []string{"yisama:codex:device-a", "yisama-infinite-assistant:codex"} {
		for _, tokenEnabled := range []bool{true, false} {
			for _, tc := range []struct {
				name string
				body string
				want bool
			}{
				{"missing", `{"model":"gpt-6.2-sol"}`, false},
				{"null", `{"model":"gpt-6.2-sol","service_tier":null}`, false},
				{"default", `{"model":"gpt-6.2-sol","service_tier":"default"}`, false},
				{"auto", `{"model":"gpt-6.2-sol","service_tier":"auto"}`, false},
				{"flex", `{"model":"gpt-6.2-sol","service_tier":"flex"}`, false},
				{"priority", `{"model":"gpt-6.2-sol","service_tier":"priority"}`, true},
				{"fast", `{"model":"gpt-6.2-sol","service_tier":"fast"}`, true},
			} {
				t.Run(tokenName+"/"+tc.name+map[bool]string{true: "/key-on", false: "/key-off"}[tokenEnabled], func(t *testing.T) {
					ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
					ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(tc.body))
					ctx.Set("token_name", tokenName)
					hostcommon.SetContextKey(ctx, constant.ContextKeyTokenFastMode, tokenEnabled)
					var responses dto.OpenAIResponsesRequest
					require.NoError(t, hostcommon.Unmarshal([]byte(tc.body), &responses))
					assert.Equal(t, tc.want, GenRelayInfoResponses(ctx, &responses).TokenFastMode)
					var chat dto.GeneralOpenAIRequest
					require.NoError(t, hostcommon.Unmarshal([]byte(tc.body), &chat))
					assert.Equal(t, tc.want, GenRelayInfoOpenAI(ctx, &chat).TokenFastMode)
				})
			}
		}
	}
	for _, name := range []string{"ordinary-api-key", "yisama:images:device-a", "yisama:other:device-a"} {
		for _, enabled := range []bool{true, false} {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			ctx.Set("token_name", name)
			hostcommon.SetContextKey(ctx, constant.ContextKeyTokenFastMode, enabled)
			assert.Equal(t, enabled, GenRelayInfoOpenAI(ctx, &dto.GeneralOpenAIRequest{ServiceTier: []byte(`"default"`)}).TokenFastMode,
				"non-assistant clients keep the existing per-key contract")
		}
	}
}

func TestTokenFastModeRequiresFinalResponsesTier(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
		want float64
	}{
		{"missing", `{"type":"response.completed","response":{}}`, 1},
		{"null", `{"type":"response.completed","response":{"service_tier":null}}`, 1},
		{"empty", `{"type":"response.completed","response":{"service_tier":""}}`, 1},
		{"default", `{"type":"response.completed","response":{"service_tier":"default"}}`, 1},
		{"priority", `{"type":"response.completed","response":{"service_tier":"priority"}}`, 1.5},
		{"incomplete", `{"type":"response.incomplete","response":{}}`, 1},
		{"done", `{"type":"response.done","response":{}}`, 1},
		{"cancelled", `{"type":"response.cancelled","response":{}}`, 1},
		{"canceled", `{"type":"response.canceled","response":{}}`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info := &RelayInfo{FastMode: true, FastModeRequested: true}
			info.ObserveFastModeTier([]byte(`{"type":"response.created","response":{"service_tier":"priority"}}`))
			require.Equal(t, 1.5, info.FastModeBillingRatio())
			info.ObserveFastModeTier([]byte(`{"type":"response.output_text.delta","delta":"text"}`))
			assert.Equal(t, 1.5, info.FastModeBillingRatio(), "ordinary deltas do not change the selected tier")
			info.ObserveFastModeTier([]byte(tc.data))
			assert.Equal(t, tc.want, info.FastModeBillingRatio())
			assert.Equal(t, tc.want*100, info.PriceData.ApplyOtherRatiosToFloat(100))
		})
	}
}
