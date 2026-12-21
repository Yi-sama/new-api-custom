package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVideoPricingUsesLiveResolutionPrices(t *testing.T) {
	before := ratio_setting.ModelPrice2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(before)) })
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"grok-imagine-video":0.25,"grok-imagine-video-480p":0.25,"grok-imagine-video-720p":0.35}`))
	meta := &Model{Parameters: `{"video":{"currency":"CNY","billing_unit":"second","durations":[8,6,10],"resolutions":["480p","720p"]}}`}
	pricing := buildVideoPricing("grok-imagine-video", meta)
	require.NotNil(t, pricing)
	assert.Equal(t, "USD", pricing.Currency)
	assert.Equal(t, []int{8, 6, 10}, pricing.DurationSeconds)
	// Legacy resolution entries are retail quotes. Round each up to $0.02
	// per second without applying the vendor cost markup a second time.
	assert.Equal(t, []VideoResolutionPrice{
		{Resolution: "480p", PricePerSecond: 0.26},
		{Resolution: "720p", PricePerSecond: 0.36},
	}, pricing.Prices)
	raw, found := ratio_setting.GetRawModelPrice("grok-imagine-video-720p", false)
	require.True(t, found)
	assert.Equal(t, 0.35, raw)
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"grok-imagine-video":0.25,"grok-imagine-video-480p":0.25,"grok-imagine-video-720p":0.4}`))
	assert.Equal(t, 0.4, buildVideoPricing("grok-imagine-video", meta).Prices[1].PricePerSecond)
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"grok-imagine-video":0.25,"grok-imagine-video-480p":0.25}`))
	assert.Nil(t, buildVideoPricing("grok-imagine-video", meta), "never reuse the 480p rate for missing 720p pricing")
	assert.Nil(t, buildVideoPricing("fixed-image", &Model{}))
}

func TestVideoPricingExposesPerRequestResolutionRates(t *testing.T) {
	before := ratio_setting.ModelPrice2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(before)) })
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"seedance-fast":0.8,"seedance-fast-720p":0.8,"seedance-fast-1080p":1.2,"seedance-fast-2k":1.5}`))
	meta := &Model{Parameters: `{"video":{"currency":"CNY","billing_unit":"request","durations":[4,8,12],"resolutions":["720p","1080p","2k"]}}`}
	pricing := buildVideoPricing("seedance-fast", meta)
	require.NotNil(t, pricing, "fixed-request videos still need explicit currency and resolution prices")
	assert.Equal(t, "request", pricing.Unit)
	assert.Equal(t, "USD", pricing.Currency)
	raw, err := common.Marshal(pricing)
	require.NoError(t, err)
	assert.JSONEq(t, `{"currency":"USD","unit":"request","duration_seconds":[4,8,12],"default_resolution":"720p","prices":[{"resolution":"720p","price_per_request":1},{"resolution":"1080p","price_per_request":1.5},{"resolution":"2k","price_per_request":1.5}]}`, string(raw))
	// Two distinct configured rates round to $1.50. Crossing that boundary
	// in one resolution must leave the other resolution unchanged.
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"seedance-fast":0.8,"seedance-fast-720p":0.8,"seedance-fast-1080p":1.2,"seedance-fast-2k":1.51}`))
	updated := buildVideoPricing("seedance-fast", meta)
	require.NotNil(t, updated)
	assert.Equal(t, []VideoResolutionPrice{
		{Resolution: "720p", PricePerRequest: 1},
		{Resolution: "1080p", PricePerRequest: 1.5},
		{Resolution: "2k", PricePerRequest: 2},
	}, updated.Prices)
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"seedance-fast":0.8,"seedance-fast-720p":0.8}`))
	assert.Nil(t, buildVideoPricing("seedance-fast", meta), "a missing resolution must not appear free or reuse the base price")
}

func TestVideoPricingUSDQuotesPreserveNumericPrices(t *testing.T) {
	before := ratio_setting.ModelPrice2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(before)) })
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"demo":1.65,"demo-720p":1.65}`))
	for _, currency := range []string{"CNY", "USD"} {
		for _, unit := range []string{"second", "request"} {
			parameters, err := common.Marshal(map[string]any{
				"video": map[string]any{
					"currency": currency, "billing_unit": unit,
					"durations": []int{5, 10}, "resolutions": []string{"720p"},
				},
			})
			require.NoError(t, err)
			pricing := buildVideoPricing("demo", &Model{Parameters: string(parameters)})
			require.NotNil(t, pricing, currency+" "+unit)
			assert.Equal(t, "USD", pricing.Currency)
			assert.Equal(t, unit, pricing.Unit)
			require.Len(t, pricing.Prices, 1)
			if unit == "second" {
				assert.Equal(t, 1.66, pricing.Prices[0].PricePerSecond)
				assert.Zero(t, pricing.Prices[0].PricePerRequest)
			} else {
				assert.Equal(t, 2.0, pricing.Prices[0].PricePerRequest)
				assert.Zero(t, pricing.Prices[0].PricePerSecond)
			}
			raw, found := ratio_setting.GetRawModelPrice("demo-720p", false)
			require.True(t, found)
			assert.Equal(t, 1.65, raw, "CNY and USD profiles must preserve the same numeric quote")
		}
	}
}

func TestPricingCatalogIncludesVideoResolutionRates(t *testing.T) {
	resetPricingEndpointTestTables(t)
	before := ratio_setting.ModelPrice2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(before)) })
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"grok-imagine-video":0.25,"grok-imagine-video-480p":0.25,"grok-imagine-video-720p":0.35}`))
	insertPricingEndpointChannel(t, 910, constant.ChannelTypeOpenAI, dto.ChannelOtherSettings{})
	insertPricingEndpointAbility(t, 910, "grok-imagine-video")
	require.NoError(t, DB.Create(&Model{
		ModelName: "grok-imagine-video", Status: 1,
		Parameters: `{"video":{"currency":"CNY","billing_unit":"second","durations":[8,6,10],"resolutions":["480p","720p"]}}`,
	}).Error)
	prices := GetPricing()
	require.Len(t, prices, 1)
	require.NotNil(t, prices[0].VideoPricing)
	assert.Equal(t, 1, prices[0].QuotaType)
	assert.Equal(t, 0.26, prices[0].ModelPrice)
	assert.Equal(t, "second", prices[0].VideoPricing.Unit)
	assert.Equal(t, "480p", prices[0].VideoPricing.DefaultResolution)
	assert.Equal(t, []VideoResolutionPrice{
		{Resolution: "480p", PricePerSecond: 0.26},
		{Resolution: "720p", PricePerSecond: 0.36},
	}, prices[0].VideoPricing.Prices)
}

func TestPricingCatalogIncludesRequestVideoRates(t *testing.T) {
	resetPricingEndpointTestTables(t)
	before := ratio_setting.ModelPrice2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(before)) })
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"seedance-mini":0.6}`))
	insertPricingEndpointChannel(t, 910, constant.ChannelTypeOpenAI, dto.ChannelOtherSettings{})
	insertPricingEndpointAbility(t, 910, "seedance-mini")
	require.NoError(t, DB.Create(&Model{
		ModelName: "seedance-mini", Status: 1,
		Parameters: `{"video":{"currency":"CNY","billing_unit":"request","durations":[5,10],"resolutions":["720p"]}}`,
	}).Error)
	prices := GetPricing()
	require.Len(t, prices, 1)
	require.NotNil(t, prices[0].VideoPricing)
	assert.Equal(t, 1, prices[0].QuotaType)
	assert.Equal(t, 1.0, prices[0].ModelPrice)
	assert.Equal(t, "request", prices[0].VideoPricing.Unit)
	assert.Equal(t, []VideoResolutionPrice{{Resolution: "720p", PricePerRequest: 1.0}}, prices[0].VideoPricing.Prices)
	raw, found := ratio_setting.GetRawModelPrice("seedance-mini", false)
	require.True(t, found)
	assert.Equal(t, 0.6, raw)
}
