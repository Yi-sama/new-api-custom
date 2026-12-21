package common

import (
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/constant"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const FastModeRatio = setting.DefaultFastModeRatio

// FastModePricingRates publishes the same confirmed-Fast rates used at settlement.
func FastModePricingRates() (float64, map[string]float64) {
	return FastModeRatio, setting.FastModeModelRates()
}

func tokenFastModeForRequest(request dto.Request, tokenName string, tokenEnabled bool) bool {
	// Capture the client's explicit choice before the channel strips service_tier.
	// ConfigureFastMode still enforces the selected group, endpoint and model.
	var tier string
	switch request := request.(type) {
	case *dto.OpenAIResponsesRequest:
		if request != nil {
			tier = request.ServiceTier
		}
	case *dto.GeneralOpenAIRequest:
		if request != nil {
			value := gjson.ParseBytes(request.ServiceTier)
			if value.Type == gjson.String {
				tier = value.String()
			} else if value.Exists() && value.Type != gjson.Null {
				return false
			}
		}
	}
	switch tier {
	case "priority", "fast":
		return true
	case "", "auto":
		// Device keys are shared across conversations. Their old key preference
		// must not turn on Fast for other conversations on the same device.
		return tokenEnabled && !strings.HasPrefix(tokenName, "yisama:codex:") && tokenName != "yisama-infinite-assistant:codex"
	default:
		return false
	}
}

func (info *RelayInfo) ConfigureFastMode() {
	info.FastMode = info.TokenFastMode && setting.IsFastModeAllowedForGroup(info.UsingGroup) && info.ChannelMeta != nil &&
		(info.ChannelType == constant.ChannelTypeOpenAI || info.ChannelType == constant.ChannelTypeCodex ||
			info.ChannelType == constant.ChannelTypeSub2API) &&
		(info.RelayMode == relayconstant.RelayModeChatCompletions || info.RelayMode == relayconstant.RelayModeResponses) &&
		setting.IsFastModeModel(info.UpstreamModelName) &&
		(info.OriginModelName == "" || setting.IsFastModeModel(info.OriginModelName))
	// Pin the requested model's rate across reservation and settlement for this attempt.
	info.fastModePremiumRatio = setting.FastModeModelRatio(info.OriginModelName)
	info.FastModeRequested = false
	info.FastModeTier = ""
	info.FastModeProtocol = ""
	info.fastReceipt = fastReceipt{}
}

func (info *RelayInfo) FastModePremiumRatio() float64 {
	if info.fastModePremiumRatio != 0 {
		return info.fastModePremiumRatio
	}
	return setting.FastModeModelRatio(info.OriginModelName)
}

func (info *RelayInfo) FastModeBillingRatio() float64 {
	if info.FastMode && info.FastModeRequested && (info.FastModeTier == "priority" || info.FastModeTier == "fast" ||
		(info.FastModeTier == "default" && info.fastReceipt.verified)) {
		return info.FastModePremiumRatio()
	}
	return 1
}

// The marker describes the selected credential and final outbound tier, not
// proof of accelerated execution. Never read it from client request headers.
func (info *RelayInfo) ObserveFastModeProtocol(header http.Header) {
	info.FastModeProtocol = ""
	if info.FastModeRequested && info.ChannelMeta != nil &&
		info.ChannelSetting.TrustSub2APIFastProtocol &&
		header.Get("X-Sub2API-Fast-Protocol") == "codex-oauth-priority-v1" {
		info.FastModeProtocol = "codex-oauth-priority-v1"
	}
}

// Apply the resolved request policy after filtering, overrides and passthrough selection.
func (info *RelayInfo) FastModeRequestBody(body io.Reader) (io.Reader, io.Closer, error) {
	if !info.FastMode {
		return body, nil, nil
	}
	data, err := io.ReadAll(body)
	if err != nil {
		return nil, nil, err
	}
	if !gjson.ValidBytes(data) || !gjson.ParseBytes(data).IsObject() {
		return nil, nil, fmt.Errorf("Fast mode requires a JSON object")
	}
	if !setting.IsFastModeModel(gjson.GetBytes(data, "model").String()) {
		return nil, nil, fmt.Errorf("Fast mode model changed to an unsupported model")
	}
	data, err = sjson.SetBytes(data, "service_tier", "priority")
	if err != nil {
		return nil, nil, err
	}
	outbound, closer, err := NewOutboundJSONBody(data)
	if err == nil {
		info.FastModeRequested = true
		info.fastReceipt = fastReceipt{model: gjson.GetBytes(data, "model").String()}
		// Reserve for priority, but settle Standard until the upstream confirms it.
		info.PriceData.AddOtherRatio("fast_mode", info.FastModeBillingRatio())
	}
	return outbound, closer, err
}

func (info *RelayInfo) ObserveFastModeTier(data []byte) {
	if !info.FastModeRequested {
		return
	}
	var tier gjson.Result
	event := gjson.GetBytes(data, "type").String()
	switch event {
	case "response.completed", "response.done", "response.incomplete":
		tier = gjson.GetBytes(data, "response.service_tier")
		if !tier.Exists() {
			tier = gjson.GetBytes(data, "service_tier")
		}
	case "response.failed", "response.cancelled", "response.canceled":
		// A failed or cancelled stream cannot confirm a premium.
	default:
		if strings.HasPrefix(event, "response.") {
			return
		}
		// Non-streaming JSON and Chat Completions use a top-level tier.
		tier = gjson.GetBytes(data, "service_tier")
		if !tier.Exists() {
			return
		}
	}
	info.FastModeTier = ""
	if tier.Type == gjson.String {
		info.FastModeTier = tier.String()
	}
	info.fastReceipt.verified = false
	if info.fastReceipt.id != "" {
		info.observeReceiptOutcome(data, event)
	}
	info.PriceData.AddOtherRatio("fast_mode", info.FastModeBillingRatio())
}

// Price eligible Fast requests against Standard rules; the final tier decides the surcharge.
func (info *RelayInfo) FastModeStandardBillingBody(data []byte) ([]byte, error) {
	// Initial pricing happens before channel metadata exists. Normalize Fast
	// intent there too; expression priority rules must not preempt its quote.
	if !info.FastMode && (info.ChannelMeta != nil || !info.TokenFastMode ||
		!setting.IsFastModeAllowedForGroup(info.UsingGroup) ||
		(info.RelayMode != relayconstant.RelayModeChatCompletions && info.RelayMode != relayconstant.RelayModeResponses) ||
		!setting.IsFastModeModel(info.OriginModelName)) {
		return data, nil
	}
	if len(data) == 0 {
		data = []byte(`{}`)
	}
	if !gjson.ValidBytes(data) || !gjson.ParseBytes(data).IsObject() {
		return nil, fmt.Errorf("Fast billing requires a JSON object")
	}
	return sjson.SetBytes(data, "service_tier", "default")
}
