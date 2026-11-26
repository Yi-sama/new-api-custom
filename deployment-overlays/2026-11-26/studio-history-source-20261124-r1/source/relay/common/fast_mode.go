package common

import (
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"strings"

	"github.com/QuantumNous/new-api/constant"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const FastModeRatio = 1.5

var fastModeModelRatios = map[string]float64{
	"gpt-6.2-sol": 2,
}

// FastModePricingRates publishes the same confirmed-Fast rates used at settlement.
func FastModePricingRates() (float64, map[string]float64) {
	return FastModeRatio, maps.Clone(fastModeModelRatios)
}

// Restrict opt-in to text models; images, realtime, pro and fine-tunes stay unchanged.
var fastModeModel = regexp.MustCompile(`^(gpt-(4o|4\.1)(-mini)?|gpt-5(\.[0-9]+)?(-mini|-codex|-codex-mini|-codex-max|-sol|-terra|-luna)?|gpt-6(\.[0-9]+)?(-sol|-astra|-luna)?|o3(-mini)?|o4-mini)(-[0-9]{4}-[0-9]{2}-[0-9]{2})?$`)

func tokenFastModeForRequest(request dto.Request, tokenName string, tokenEnabled bool) bool {
	// Assistant conversations share one device key, not one speed preference.
	// Other API keys keep their existing key-wide opt-in contract.
	if !strings.HasPrefix(tokenName, "yisama:codex:") && tokenName != "yisama-infinite-assistant:codex" {
		return tokenEnabled
	}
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
			}
		}
	}
	return tier == "priority" || tier == "fast"
}

func (info *RelayInfo) ConfigureFastMode() {
	info.FastMode = info.TokenFastMode && setting.IsFastModeAllowedForGroup(info.UsingGroup) && info.ChannelMeta != nil &&
		(info.ChannelType == constant.ChannelTypeOpenAI || info.ChannelType == constant.ChannelTypeCodex ||
			info.ChannelType == constant.ChannelTypeSub2API) &&
		(info.RelayMode == relayconstant.RelayModeChatCompletions || info.RelayMode == relayconstant.RelayModeResponses) &&
		fastModeModel.MatchString(info.UpstreamModelName)
	info.FastModeRequested = false
	info.FastModeTier = ""
	info.FastModeProtocol = ""
}

func (info *RelayInfo) FastModePremiumRatio() float64 {
	if ratio, ok := fastModeModelRatios[info.OriginModelName]; ok {
		return ratio
	}
	return FastModeRatio
}

func (info *RelayInfo) FastModeBillingRatio() float64 {
	if info.FastMode && info.FastModeRequested && (info.FastModeTier == "priority" || info.FastModeTier == "fast") {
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
	if !fastModeModel.MatchString(gjson.GetBytes(data, "model").String()) {
		return nil, nil, fmt.Errorf("Fast mode model changed to an unsupported model")
	}
	data, err = sjson.SetBytes(data, "service_tier", "priority")
	if err != nil {
		return nil, nil, err
	}
	outbound, closer, err := NewOutboundJSONBody(data)
	if err == nil {
		info.FastModeRequested = true
		// Reserve for priority, but settle Standard until the upstream confirms it.
		info.PriceData.AddOtherRatio("fast_mode", info.FastModeBillingRatio())
	}
	return outbound, closer, err
}

func (info *RelayInfo) ObserveFastModeTier(data []byte) {
	if !info.FastModeRequested {
		return
	}
	tier := gjson.GetBytes(data, "service_tier")
	if !tier.Exists() {
		tier = gjson.GetBytes(data, "response.service_tier")
	}
	if tier.Type == gjson.String && tier.String() != "" {
		info.FastModeTier = tier.String()
	} else {
		eventType := gjson.GetBytes(data, "type").String()
		switch eventType {
		case "response.completed", "response.done", "response.incomplete", "response.failed", "response.cancelled", "response.canceled":
		default:
			return
		}
		// An early event's tier is not final confirmation of priority processing.
		info.FastModeTier = ""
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
		!fastModeModel.MatchString(info.OriginModelName)) {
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
