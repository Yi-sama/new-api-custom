package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fastModeBillingSettler struct {
	preConsumedQuota int
	reserveTargets   []int
}

func TestFastModeIneligibleInitialChannelRestoresOriginalExpression(t *testing.T) {
	previousGroups := setting.FastModeAllowedGroups2JSONString()
	t.Cleanup(func() { require.NoError(t, setting.UpdateFastModeAllowedGroupsByJSONString(previousGroups)) })
	require.NoError(t, setting.UpdateFastModeAllowedGroupsByJSONString(`["default"]`))
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(k, v string) error { saved[k] = v; return nil }))
	t.Cleanup(func() { require.NoError(t, config.GlobalConfig.LoadFromDB(saved)) })
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode": `{"gpt-6.1-sol":"tiered_expr"}`,
		"billing_setting.billing_expr": `{"gpt-6.1-sol":"param(\"service_tier\") == \"priority\" ? tier(\"priority\", p * 4) : tier(\"standard\", p * 2)"}`,
	}))
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses",
		strings.NewReader(`{"model":"gpt-6.1-sol","service_tier":"priority"}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	common.SetContextKey(ctx, constant.ContextKeyChannelId, 723)
	common.SetContextKey(ctx, constant.ContextKeyChannelType, constant.ChannelTypeAzure)
	common.SetContextKey(ctx, constant.ContextKeyOriginalModel, "gpt-6.1-sol")
	info := &relaycommon.RelayInfo{
		TokenFastMode: true, RelayMode: relayconstant.RelayModeResponses,
		OriginModelName: "gpt-6.1-sol", UserGroup: "default", UsingGroup: "default",
	}
	meta := &types.TokenCountMeta{MaxTokens: 1}
	initial, err := helper.ModelPriceHelper(ctx, info, 1000, meta)
	require.NoError(t, err)
	require.Equal(t, 1000, initial.QuotaToPreConsume)
	billing := &fastModeBillingSettler{preConsumedQuota: initial.QuotaToPreConsume}
	info.Billing = billing
	require.Nil(t, prepareSelectedChannelBilling(ctx, info, 1000, meta))
	assert.False(t, info.FastMode)
	assert.Equal(t, "priority", info.TieredBillingSnapshot.EstimatedTier,
		"a non-Fast channel must evaluate the unchanged request's pricing rules")
	assert.Equal(t, 2000, info.PriceData.QuotaToPreConsume)
	assert.Equal(t, []int{2000}, billing.reserveTargets)
}

func (*fastModeBillingSettler) Settle(int) error { return nil }

func (*fastModeBillingSettler) Refund(*gin.Context) {}

func (*fastModeBillingSettler) NeedsRefund() bool { return false }

func (s *fastModeBillingSettler) GetPreConsumedQuota() int { return s.preConsumedQuota }

func (s *fastModeBillingSettler) ReserveBeforeSubmit(targetQuota int) error {
	return s.Reserve(targetQuota)
}

func (s *fastModeBillingSettler) Reserve(targetQuota int) error {
	s.reserveTargets = append(s.reserveTargets, targetQuota)
	if targetQuota > s.preConsumedQuota {
		s.preConsumedQuota = targetQuota
	}
	return nil
}

func TestFastModeKeepsInitialChannelAndReservesSelectedChannelUplift(t *testing.T) {
	quota := operation_setting.GetQuotaSetting()
	previousMultiplier := quota.PreConsumeMultiplier
	quota.PreConsumeMultiplier = 1
	t.Cleanup(func() { quota.PreConsumeMultiplier = previousMultiplier })
	originalGroups := setting.FastModeAllowedGroups2JSONString()
	t.Cleanup(func() { require.NoError(t, setting.UpdateFastModeAllowedGroupsByJSONString(originalGroups)) })
	require.NoError(t, setting.UpdateFastModeAllowedGroupsByJSONString(`["default"]`))
	originalModelRatios := ratio_setting.ModelRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(originalModelRatios))
	})
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"gpt-6.1-sol":1}`))

	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	common.SetContextKey(ctx, constant.ContextKeyChannelId, 721)
	common.SetContextKey(ctx, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
	common.SetContextKey(ctx, constant.ContextKeyChannelRatio, common.GetPointer(1.0))
	common.SetContextKey(ctx, constant.ContextKeyOriginalModel, "gpt-6.1-sol")

	info := &relaycommon.RelayInfo{
		TokenFastMode:   true,
		RelayMode:       relayconstant.RelayModeResponses,
		OriginModelName: "gpt-6.1-sol",
		UserGroup:       "default",
		UsingGroup:      "default",
	}
	// Only input tokens are reserved before Fast is confirmed.
	const promptTokens = 1001
	meta := &types.TokenCountMeta{MaxTokens: 1}
	initialPrice, err := helper.ModelPriceHelper(ctx, info, promptTokens, meta)
	require.NoError(t, err)
	require.Equal(t, promptTokens, initialPrice.QuotaToPreConsume)
	assert.Nil(t, info.ChannelMeta, "initial pricing must preserve the distributor channel sentinel")
	assert.False(t, info.FastMode)

	billing := &fastModeBillingSettler{preConsumedQuota: initialPrice.QuotaToPreConsume}
	info.Billing = billing
	info.FinalPreConsumedQuota = initialPrice.QuotaToPreConsume
	selected, selectErr := getChannel(ctx, info, nil)
	require.Nil(t, selectErr)
	require.Equal(t, 721, selected.Id, "first attempt must use the distributor-selected channel")

	require.Nil(t, prepareSelectedChannelBilling(ctx, info, promptTokens, meta))
	assert.True(t, info.FastMode)
	assert.Equal(t, constant.ChannelTypeOpenAI, info.ChannelType)
	assert.Equal(t, 2.0, info.PriceData.OtherRatios()["fast_mode"])
	assert.Equal(t, 2002, info.PriceData.QuotaToPreConsume)
	assert.Equal(t, []int{2002}, billing.reserveTargets)
	assert.Equal(t, 2002, info.FinalPreConsumedQuota)

	_, closer, err := info.FastModeRequestBody(strings.NewReader(`{"model":"gpt-6.1-sol","input":"hello"}`))
	require.NoError(t, err)
	require.NotNil(t, closer)
	require.NoError(t, closer.Close())
	assert.Equal(t, 100.0, info.PriceData.ApplyOtherRatiosToFloat(100), "a reservation alone cannot confirm Fast")
	info.ObserveFastModeTier([]byte(`{"service_tier":"priority"}`))
	assert.Equal(t, 2.0, info.FastModeBillingRatio(), "an in-flight attempt must keep its quoted ratio")
	assert.Equal(t, 200.0, info.PriceData.ApplyOtherRatiosToFloat(100))

	// The next selected channel maps the requested model outside Fast support and
	// has a higher channel ratio. Retry pricing must use this attempt's context.
	common.SetContextKey(ctx, constant.ContextKeyChannelId, 722)
	common.SetContextKey(ctx, constant.ContextKeyChannelRatio, common.GetPointer(2.0))
	ctx.Set("model_mapping", `{"gpt-6.1-sol":"claude-opus-5"}`)
	info.RetryIndex = 1
	require.Nil(t, prepareSelectedChannelBilling(ctx, info, promptTokens, meta))
	assert.Equal(t, 722, info.ChannelId)
	assert.Equal(t, "claude-opus-5", info.UpstreamModelName)
	assert.False(t, info.FastMode)
	assert.Equal(t, 1.0, info.FastModeBillingRatio())
	assert.False(t, info.PriceData.HasOtherRatio("fast_mode"))
	assert.Equal(t, 2002, info.PriceData.QuotaToPreConsume)
	assert.Equal(t, []int{2002, 2002}, billing.reserveTargets)
	assert.Equal(t, 2002, info.FinalPreConsumedQuota)
}
