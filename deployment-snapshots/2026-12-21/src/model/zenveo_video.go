package model

import (
	"fmt"
	"net/url"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
)

const ZenveoVideoQuoteContextKey = "zenveo_video_quote"

type ZenveoVideoQuote struct {
	Model  string
	Amount decimal.Decimal
}

type ZenveoVideoTariff struct {
	Unit           string            `json:"unit"`
	Generation     map[string]string `json:"generation"`
	Reference      map[string]string `json:"reference"`
	SaleGeneration map[string]string `json:"sale_generation,omitempty"`
}

func (t ZenveoVideoTariff) generationPrice(resolution string) (decimal.Decimal, error) {
	cost, err := decimal.NewFromString(t.Generation[resolution])
	if err != nil || !cost.IsPositive() {
		return decimal.Zero, fmt.Errorf("Zenveo video generation tariff is unavailable")
	}
	if raw, ok := t.SaleGeneration[resolution]; ok {
		price, err := decimal.NewFromString(raw)
		if err != nil || !price.IsPositive() || !price.Equal(price.Round(2)) {
			return decimal.Zero, fmt.Errorf("Zenveo fixed sale price must be positive with at most two decimal places")
		}
		return price, nil
	}
	return VideoSaleUnitPrice(cost, t.Unit), nil
}

func IsZenveoVideoRoute(id int, baseURL string) bool {
	u, err := url.Parse(baseURL)
	return id == 90 && err == nil && u.Scheme == "https" && u.Host == "zenveo.vip" && u.User == nil
}

func ZenveoVideoPrice(meta *Model, resolution string, seconds int, referenceSeconds float64) (ZenveoVideoQuote, error) {
	var p struct {
		Tariff ZenveoVideoTariff `json:"zenveo_tariff"`
		Video  GwayVideoProfile  `json:"video"`
	}
	if err := common.UnmarshalJsonStr(meta.Parameters, &p); err != nil {
		return ZenveoVideoQuote{}, err
	}
	durationOK := slices.Contains(p.Video.Durations, seconds)
	if p.Tariff.Unit == "request" && len(p.Video.Durations) == 0 && !p.Video.RequireDuration {
		durationOK = seconds >= 0 && seconds <= 3600
	}
	if !durationOK || !slices.Contains(p.Video.Resolutions, resolution) ||
		!(referenceSeconds >= 0 && referenceSeconds <= 450) {
		return ZenveoVideoQuote{}, fmt.Errorf("unsupported Zenveo duration, resolution or reference duration")
	}
	generation, e1 := p.Tariff.generationPrice(resolution)
	reference, e2 := decimal.NewFromString(p.Tariff.Reference[resolution])
	if e1 != nil || e2 != nil || !generation.IsPositive() || reference.IsNegative() ||
		(p.Tariff.Unit != "second" && p.Tariff.Unit != "request") {
		return ZenveoVideoQuote{}, fmt.Errorf("Zenveo video tariff is unavailable")
	}
	quantity := int64(1)
	if p.Tariff.Unit == "second" {
		quantity = int64(seconds)
	}
	total := generation.Mul(decimal.NewFromInt(quantity)).
		Add(VideoSaleUnitPrice(reference, "second").Mul(decimal.NewFromFloat(referenceSeconds)))
	return ZenveoVideoQuote{Model: meta.ModelName, Amount: total.Round(2)}, nil
}

func zenveoVideoPricing(meta *Model) *VideoPricing {
	var p struct {
		Tariff ZenveoVideoTariff `json:"zenveo_tariff"`
		Video  GwayVideoProfile  `json:"video"`
	}
	if common.UnmarshalJsonStr(meta.Parameters, &p) != nil || len(p.Video.Resolutions) == 0 {
		return nil
	}
	seconds := 0
	if len(p.Video.Durations) > 0 {
		seconds = p.Video.Durations[0]
	} else if p.Tariff.Unit != "request" || p.Video.RequireDuration {
		return nil
	}
	price := &VideoPricing{Currency: "USD", Unit: p.Tariff.Unit,
		DurationSeconds: p.Video.Durations, DefaultResolution: p.Video.Resolutions[0]}
	for _, resolution := range p.Video.Resolutions {
		if _, err := ZenveoVideoPrice(meta, resolution, seconds, 0); err != nil {
			return nil
		}
		generation, _ := p.Tariff.generationPrice(resolution)
		reference, _ := decimal.NewFromString(p.Tariff.Reference[resolution])
		row := VideoResolutionPrice{Resolution: resolution,
			ReferencePricePerSecond: VideoSaleUnitPrice(reference, "second").InexactFloat64()}
		if p.Tariff.Unit == "second" {
			row.PricePerSecond = generation.InexactFloat64()
		} else {
			row.PricePerRequest = generation.InexactFloat64()
		}
		price.Prices = append(price.Prices, row)
	}
	return price
}
