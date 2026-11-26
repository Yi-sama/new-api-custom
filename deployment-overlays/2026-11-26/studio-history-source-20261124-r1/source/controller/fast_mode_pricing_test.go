package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFastModePricingPublishesSettlementRates(t *testing.T) {
	initModelListColumnNames(t)
	previousDB, previousLogDB := model.DB, model.LOG_DB
	db := openTokenControllerTestDB(t)
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		model.InvalidatePricingCache()
	})
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.Ability{}, &model.Model{}, &model.Vendor{}))
	model.InvalidatePricingCache()

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/pricing", nil)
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
	assert.Equal(t, 1.5, response.Fast.DefaultRatio)
	assert.Equal(t, 2.0, response.Fast.ModelRatios["gpt-6.2-sol"])
	for _, name := range []string{"gpt-6.1-sol", "gpt-6.2-sol"} {
		ratio, ok := response.Fast.ModelRatios[name]
		if !ok {
			ratio = response.Fast.DefaultRatio
		}
		info := &relaycommon.RelayInfo{OriginModelName: name, FastMode: true, FastModeRequested: true}
		info.ObserveFastModeTier([]byte(`{"type":"response.completed","response":{"service_tier":"priority"}}`))
		assert.Equal(t, ratio, info.FastModeBillingRatio(), name)
		info.ObserveFastModeTier([]byte(`{"type":"response.completed","response":{"service_tier":"default"}}`))
		assert.Equal(t, 1.0, info.FastModeBillingRatio(), name)
	}
}
