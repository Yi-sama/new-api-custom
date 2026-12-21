package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFastModePricingPublishesSettlementRates(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	previousGroups := setting.FastModeAllowedGroups2JSONString()
	previousUsable := setting.UserUsableGroups2JSONString()
	previousDataExport := common.DataExportEnabled
	t.Cleanup(func() {
		model.InvalidatePricingCache()
		common.DataExportEnabled = previousDataExport
		require.NoError(t, setting.UpdateFastModeAllowedGroupsByJSONString(previousGroups))
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(previousUsable))
	})
	common.DataExportEnabled = false
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Public"}`))
	require.NoError(t, setting.UpdateFastModeAllowedGroupsByJSONString(`["gpt-paid"]`))
	require.NoError(t, db.Create(&[]model.Ability{
		{Model: "gpt-6", Group: "default", ChannelId: 1, Enabled: true},
		{Model: "gpt-5.6-terra", Group: "default", ChannelId: 1, Enabled: true},
		{Model: "gpt-4.1-2025-04-14", Group: "all", ChannelId: 1, Enabled: true},
		{Model: "gpt-6.9-sol", Group: "default", ChannelId: 1, Enabled: true},
		{Model: "gpt-5.5", Group: "gpt-paid", ChannelId: 1, Enabled: true},
	}).Error)
	model.InvalidatePricingCache()

	getRates := func(group string) map[string]float64 {
		t.Helper()
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodGet, "/api/pricing", nil)
		if group != "" {
			ctx.Set("id", 1)
			common.SetContextKey(ctx, constant.ContextKeyUserGroup, group)
		}
		GetPricing(ctx)
		require.Equal(t, http.StatusOK, recorder.Code)
		var response struct {
			Success bool `json:"success"`
			Fast    struct {
				DefaultRatio float64            `json:"default_ratio"`
				ModelRatios  map[string]float64 `json:"model_ratios"`
			} `json:"fast_mode_rates"`
		}
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
		require.True(t, response.Success, recorder.Body.String())
		assert.Equal(t, 1.0, response.Fast.DefaultRatio)
		if group == "" {
			assert.NotContains(t, recorder.Body.String(), "gpt-paid")
		}
		return response.Fast.ModelRatios
	}

	want := map[string]float64{"gpt-6": 2, "gpt-5.6-terra": 2, "gpt-4.1-2025-04-14": 1.75}
	assert.Equal(t, want, getRates(""))
	want["gpt-5.5"] = 2.5
	rates := getRates("gpt-paid")
	require.Equal(t, want, rates)
	for name, ratio := range rates {
		upstream := name
		if name == "gpt-6" {
			upstream = "gpt-6-astra"
		}
		info := &relaycommon.RelayInfo{
			OriginModelName: name, UsingGroup: "gpt-paid", TokenFastMode: true, RelayMode: relayconstant.RelayModeResponses,
			ChannelMeta: &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeOpenAI, UpstreamModelName: upstream},
		}
		info.ConfigureFastMode()
		require.True(t, info.FastMode, name)
		info.FastModeRequested = true
		info.ObserveFastModeTier([]byte(`{"type":"response.completed","response":{"service_tier":"priority"}}`))
		assert.Equal(t, ratio, info.FastModeBillingRatio(), name)
		info.ObserveFastModeTier([]byte(`{"type":"response.completed","response":{"service_tier":"default"}}`))
		assert.Equal(t, 1.0, info.FastModeBillingRatio(), name)
	}
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{}`))
	assert.Equal(t, map[string]float64{}, getRates(""))
}
