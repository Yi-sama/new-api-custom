package model

import (
	"math"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/shopspring/decimal"
)

const ZBCAPIVideoChannelID = 88

// VideoSaleUnitPrice applies the video markup before rounding the retail unit rate.
func VideoSaleUnitPrice(cost decimal.Decimal, unit string) decimal.Decimal {
	markup := decimal.New(130, -2)
	if unit == "second" {
		markup = decimal.New(115, -2)
	}
	return common.RoundUnitPrice(cost.Mul(markup), unit)
}

func (m *Model) isZBCAPIVideo() bool {
	return m != nil && strings.Contains(","+m.Tags+",", ",zbcapi,")
}

type VideoResolutionPrice struct {
	ReferencePricePerSecond      float64 `json:"reference_price_per_second,omitempty"`
	Resolution                   string  `json:"resolution"`
	PricePerSecond               float64 `json:"price_per_second,omitempty"`
	PricePerRequest              float64 `json:"price_per_request,omitempty"`
	PricePerSecondWithReference  float64 `json:"price_per_second_with_reference_video,omitempty"`
	PricePerRequestWithReference float64 `json:"price_per_request_with_reference_video,omitempty"`
}

func (r *GwayVideoRates) Pricing(profile GwayVideoProfile) *VideoPricing {
	profile = r.Profile(profile)
	if len(profile.Durations) == 0 || len(profile.Resolutions) == 0 {
		return nil
	}
	price := &VideoPricing{
		Currency: profile.Currency, Unit: profile.BillingUnit,
		DurationSeconds: profile.Durations, DefaultResolution: profile.Resolutions[0],
	}
	for _, resolution := range profile.Resolutions {
		rate := r.prices[resolution]
		entry := VideoResolutionPrice{Resolution: resolution}
		if profile.BillingUnit == "second" {
			entry.PricePerSecond = rate.standard.InexactFloat64()
			entry.PricePerSecondWithReference = rate.reference.InexactFloat64()
		} else {
			entry.PricePerRequest = rate.standard.InexactFloat64()
			entry.PricePerRequestWithReference = rate.reference.InexactFloat64()
		}
		price.Prices = append(price.Prices, entry)
	}
	return price
}

type VideoPricing struct {
	Currency          string                 `json:"currency"`
	Unit              string                 `json:"unit"`
	DurationSeconds   []int                  `json:"duration_seconds"`
	DefaultResolution string                 `json:"default_resolution"`
	Prices            []VideoResolutionPrice `json:"prices"`
}

// Read the same tariffs used by task billing, not description text.
func buildVideoPricing(modelName string, meta *Model) *VideoPricing {
	if strings.Contains(","+meta.Tags+",", ",zenveo,") && strings.Contains(meta.Parameters, `"zenveo_tariff"`) {
		return zenveoVideoPricing(meta)
	}
	var parameters struct {
		Video struct {
			Currency    string   `json:"currency"`
			BillingUnit string   `json:"billing_unit"`
			Durations   []int    `json:"durations"`
			Resolutions []string `json:"resolutions"`
		} `json:"video"`
	}
	if common.UnmarshalJsonStr(meta.Parameters, &parameters) != nil {
		return nil
	}
	profile := parameters.Video
	if (profile.Currency != "CNY" && profile.Currency != "USD") ||
		(profile.BillingUnit != "second" && profile.BillingUnit != "request") ||
		len(profile.Durations) == 0 {
		return nil
	}
	for _, seconds := range profile.Durations {
		if seconds < 1 || seconds > constant.MaxTaskDurationSeconds {
			return nil
		}
	}
	resolutions := profile.Resolutions
	if len(resolutions) == 0 {
		resolutions = []string{""}
	}
	// Legacy CNY profiles carry upstream numeric quotes, billed as USD 1:1.
	pricing := &VideoPricing{
		Currency: "USD", Unit: profile.BillingUnit,
		DurationSeconds: profile.Durations, DefaultResolution: resolutions[0],
	}
	zbc := meta.isZBCAPIVideo()
	zbcPrice, synced := zbcVideoTariff(meta)
	for _, resolution := range resolutions {
		var price float64
		var found bool
		if synced {
			price, found = zbcPrice.UnitPrice.InexactFloat64(), true
		} else if zbc {
			// Each ZBCAPI model ID already selects the upstream resolution.
			price, found = ratio_setting.GetRawModelPrice(modelName, false)
		} else {
			price, found = ratio_setting.GetRawModelPrice(modelName+"-"+resolution, false)
			if !found && len(resolutions) == 1 {
				price, found = ratio_setting.GetRawModelPrice(modelName, false)
			}
		}
		if !found || price <= 0 || math.IsNaN(price) || math.IsInf(price, 0) {
			return nil
		}
		price = common.RoundUnitPriceFloat(price, profile.BillingUnit)
		entry := VideoResolutionPrice{Resolution: resolution}
		if profile.BillingUnit == "request" {
			entry.PricePerRequest = price
		} else {
			entry.PricePerSecond = price
		}
		pricing.Prices = append(pricing.Prices, entry)
	}
	return pricing
}
