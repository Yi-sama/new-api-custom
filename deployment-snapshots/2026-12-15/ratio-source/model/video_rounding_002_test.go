package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVideo002QuoteAndTariff(t *testing.T) {
	for _, tc := range []struct{ cost, unit, want string }{
		{"0.15", "second", "0.18"},
		{"0.22", "second", "0.26"},
		{"0.35", "second", "0.42"},
		{"1.1", "request", "1.5"},
	} {
		assert.Equal(t, tc.want, VideoSaleUnitPrice(decimal.RequireFromString(tc.cost), tc.unit).String())
	}
	meta := &Model{ModelName: "test-video", Tags: "video,zenveo", Parameters: `{
		"video":{"currency":"USD","billing_unit":"second","durations":[5,10],"resolutions":["720p"]},
		"zenveo_tariff":{"unit":"second","generation":{"720p":"0.22"},"reference":{"720p":"0.15"}}}`}
	quote, err := ZenveoVideoPrice(meta, "720p", 10, 2)
	require.NoError(t, err)
	assert.Equal(t, "2.96", quote.Amount.String())
	pricing := buildVideoPricing(meta.ModelName, meta)
	require.NotNil(t, pricing)
	assert.Equal(t, 0.26, pricing.Prices[0].PricePerSecond)
	assert.Equal(t, 0.18, pricing.Prices[0].ReferencePricePerSecond)

	var parameters map[string]any
	require.NoError(t, common.UnmarshalJsonStr(meta.Parameters, &parameters))
	parameters["zenveo_tariff"].(map[string]any)["sale_generation"] = map[string]string{"720p": "0.12"}
	body, err := common.Marshal(parameters)
	require.NoError(t, err)
	meta.Parameters = string(body)
	quote, err = ZenveoVideoPrice(meta, "720p", 10, 0)
	require.NoError(t, err)
	assert.Equal(t, "1.2", quote.Amount.String(), "owner fixed retail override must remain unchanged")

	zbc, ok := zbcVideoSaleTariff(zbcPricingRow{
		Mode: "tiered_expr", Expr: `tier("base", u("seconds") * 0.35)`, Groups: []string{"default"},
	})
	require.True(t, ok)
	assert.Equal(t, "0.42", zbc.UnitPrice.String())

	var upstream gwayUpstreamPrice
	require.NoError(t, common.UnmarshalJsonStr(`{
		"unit":"per_second","tiers":[{"resolution":"720p","price":0.24},{"resolution":"720p","price":0.35,"reference_video":true}]
	}`, &upstream))
	rates, err := upstream.rates(upstream.Tiers)
	require.NoError(t, err)
	gway := &GwayVideoRates{
		profile: GwayVideoProfile{BillingUnit: "second", Durations: []int{10}, Resolutions: []string{"720p"}},
		prices:  rates, hasReferencePrices: true,
	}
	for _, tc := range []struct {
		reference bool
		want      string
	}{{false, "0.28"}, {true, "0.42"}} {
		quoted, ok := gway.Quote("gway-test", "720p", 10, tc.reference)
		require.True(t, ok)
		assert.Equal(t, tc.want, quoted.UnitPrice.String())
		assert.Equal(t, 10, quoted.Quantity)
		published := gway.Pricing(gway.profile).Prices[0]
		if tc.reference {
			assert.Equal(t, quoted.UnitPrice.InexactFloat64(), published.PricePerSecondWithReference)
		} else {
			assert.Equal(t, quoted.UnitPrice.InexactFloat64(), published.PricePerSecond)
		}
	}
}
