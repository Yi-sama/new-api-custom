package taskcommon

import (
	"math"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/shopspring/decimal"
)

// VideoBillingRatios prices the selected resolution before multiplying duration.
func VideoBillingRatios(info *relaycommon.RelayInfo, ratios map[string]float64, exactRatios ...map[string][2]int64) map[string]float64 {
	if !info.PriceData.UsePrice {
		return ratios
	}
	seconds, ok := ratios["seconds"]
	if !ok || !(seconds > 0 && seconds <= relaycommon.MaxTaskDurationSeconds) {
		return ratios
	}
	raw, found := ratio_setting.GetRawModelPrice(info.OriginModelName, false)
	if !found {
		raw, found = ratio_setting.GetRawDefaultModelPriceMap()[info.OriginModelName]
	}
	if !found || !(raw >= 0) || math.IsInf(raw, 0) {
		return ratios
	}
	rate := decimal.NewFromFloat(raw)
	for key, ratio := range ratios {
		if key == "seconds" {
			continue
		}
		if !(ratio > 0) || math.IsInf(ratio, 0) {
			return ratios
		}
		if len(exactRatios) != 0 {
			if fraction, ok := exactRatios[0][key]; ok && fraction[0] > 0 && fraction[1] > 0 {
				rate = rate.Mul(decimal.NewFromInt(fraction[0])).Div(decimal.NewFromInt(fraction[1]))
				continue
			}
		}
		rate = rate.Mul(decimal.NewFromFloat(ratio))
	}
	rate = common.RoundUnitPrice(rate, "second")
	info.PriceData.ModelPrice = rate.InexactFloat64()
	quota, clamp := common.QuotaFromDecimalChecked(rate.
		Mul(decimal.NewFromFloat(info.PriceData.GroupRatioInfo.GroupRatio)).
		Mul(decimal.NewFromFloat(common.QuotaPerUnit)))
	info.PriceData.Quota = quota
	if info.QuotaClamp == nil {
		info.QuotaClamp = clamp
	}
	return map[string]float64{"seconds": seconds}
}
