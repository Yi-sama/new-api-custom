package common

import (
	"math"
	"strings"

	"github.com/shopspring/decimal"
)

// IsImagePriceModel also covers image models served through chat or task endpoints.
// Keep this separate from endpoint discovery so pricing does not change routes.
func IsImagePriceModel(name string) bool {
	name = strings.ToLower(name)
	return IsImageGenerationModel(name) ||
		strings.HasPrefix(name, "nano-banana-") || strings.HasPrefix(name, "gemini-nano-banana-") ||
		strings.HasPrefix(name, "midjourney") || strings.HasPrefix(name, "mj_") ||
		strings.HasPrefix(name, "grok-imagine-image") ||
		(strings.HasPrefix(name, "gemini-") && strings.Contains(name, "-image"))
}

// IsUnroundedPriceModel preserves image rates and explicitly per-call Gemini chat rates.
func IsUnroundedPriceModel(name string) bool {
	name = strings.ToLower(name)
	return IsImagePriceModel(name) ||
		(strings.HasPrefix(name, "gemini-") && strings.HasSuffix(name, "(\u6309\u6b21)"))
}

// RoundUnitPrice rounds the retail unit rate before applying usage or group ratios.
func RoundUnitPrice(price decimal.Decimal, unit string) decimal.Decimal {
	if !price.IsPositive() {
		return price
	}
	var scale int64
	switch unit {
	case "second":
		scale = 50
	case "request":
		scale = 2
	default:
		return price
	}
	factor := decimal.NewFromInt(scale)
	return price.Mul(factor).Ceil().Div(factor)
}

func RoundUnitPriceFloat(price float64, unit string) float64 {
	if price <= 0 || math.IsNaN(price) || math.IsInf(price, 0) {
		return price
	}
	return RoundUnitPrice(decimal.NewFromFloat(price), unit).InexactFloat64()
}
