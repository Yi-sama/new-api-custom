package service

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTokenFastModeSettlementCacheAndFallback(t *testing.T) {
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	usage := &dto.Usage{PromptTokens: 1000, CompletionTokens: 200,
		PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 200}}
	info := &relaycommon.RelayInfo{
		FastMode: true, FastModeRequested: true, OriginModelName: "gpt-6.1-sol", StartTime: time.Now(),
		ChannelMeta: &relaycommon.ChannelMeta{},
		PriceData: types.PriceData{ModelRatio: 1, CompletionRatio: 2, CacheRatio: 0.1,
			GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}},
	}
	info.ObserveFastModeTier([]byte(`{"service_tier":"priority"}`))
	assert.Equal(t, 2440, calculateTextQuotaSummary(ctx, info, usage).Quota)
	info.ObserveFastModeTier([]byte(`{"service_tier":"default"}`))
	assert.Equal(t, 1220, calculateTextQuotaSummary(ctx, info, usage).Quota)
	other := GenerateTextOtherInfo(ctx, info, 1, 1, 2, 200, 0.1, 0, 0).Snapshot()
	assert.Equal(t, 1.0, other["fast_mode_ratio"])
	assert.Equal(t, "default", other["service_tier"])
	info.ChannelSetting.TrustSub2APIFastProtocol = true
	header := make(http.Header)
	header.Set("X-Sub2API-Fast-Protocol", "codex-oauth-priority-v1")
	info.ObserveFastModeProtocol(header)
	info.ObserveFastModeTier([]byte(`{"service_tier":"default"}`))
	assert.Equal(t, 1220, calculateTextQuotaSummary(ctx, info, usage).Quota)
	other = GenerateTextOtherInfo(ctx, info, 1, 1, 2, 200, 0.1, 0, 0).Snapshot()
	assert.Equal(t, 1.0, other["fast_mode_ratio"])
	assert.Equal(t, "default", other["service_tier"], "retain the raw upstream tier")
	assert.Equal(t, "codex-oauth-priority-v1", other["fast_mode_billing_protocol"])
}

func TestTokenFastModeTieredSettlementDoesNotStack(t *testing.T) {
	info := makeRelayInfo(`tier("standard", p * 2 + c * 10)`, 1, 1000, 100)
	info.OriginModelName = "gpt-6.3-astra"
	info.FastMode = true
	info.FastModeRequested = true
	info.FastModeTier = "priority"
	ok, quota, result := TryTieredSettle(info, BuildTieredTokenParams(&dto.Usage{PromptTokens: 1000, CompletionTokens: 100}, false, nil))
	assert.True(t, ok)
	assert.Equal(t, 3000, quota)
	assert.Equal(t, 3000.0, result.ActualQuotaBeforeGroup)
	_, again, _ := TryTieredSettle(info, BuildTieredTokenParams(&dto.Usage{PromptTokens: 1000, CompletionTokens: 100}, false, nil))
	assert.Equal(t, quota, again)
	info.FastModeTier = "default"
	_, fallback, _ := TryTieredSettle(info, BuildTieredTokenParams(&dto.Usage{PromptTokens: 1000, CompletionTokens: 100}, false, nil))
	assert.Equal(t, 1500, fallback)
}

func TestTokenFastModeTieredErrorDoesNotChargeAnUnconfirmedPremium(t *testing.T) {
	for _, tier := range []string{"", "default", "priority"} {
		t.Run(tier, func(t *testing.T) {
			info := makeRelayInfo(`tier("standard", p * 2)`, 1, 1000, 0)
			info.OriginModelName = "gpt-6.2-sol"
			info.FastMode, info.FastModeRequested, info.FastModeTier = true, true, tier
			info.FinalPreConsumedQuota = 2000
			info.TieredBillingSnapshot.EstimatedQuotaAfterGroup = 2000
			info.TieredBillingSnapshot.ExprString = "invalid("
			info.TieredBillingSnapshot.ExprHash = billingexpr.ExprHashString(info.TieredBillingSnapshot.ExprString)
			ok, quota, result := TryTieredSettle(info, billingexpr.TokenParams{P: 1000})
			require.True(t, ok)
			assert.Nil(t, result)
			expected := 1000
			if tier == "priority" {
				expected = 2000
			}
			assert.Equal(t, expected, quota, "an expression failure cannot turn a reservation into a confirmed Fast charge")
		})
	}
}

func TestTokenFastModeWalletReserveSettleAndRefund(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "settle", true: "upstream failure refund"}[fail], func(t *testing.T) {
			truncate(t)
			const userID = 730
			seedUser(t, userID, 10000)
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/pg/chat/completions", nil)
			info := &relaycommon.RelayInfo{UserId: userID, IsPlayground: true, ForcePreConsume: true,
				UserSetting: dto.UserSetting{BillingPreference: "wallet_only"},
				PriceData:   types.PriceData{GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}}}
			require.Nil(t, PreConsumeBilling(ctx, 1500, info))
			balance, err := model.GetUserQuota(userID, false)
			require.NoError(t, err)
			assert.Equal(t, 8500, balance)
			if fail {
				info.Billing.Refund(ctx)
				require.Eventually(t, func() bool {
					balance, err := model.GetUserQuota(userID, false)
					return err == nil && balance == 10000
				}, 3*time.Second, 10*time.Millisecond)
			} else {
				require.NoError(t, SettleBilling(ctx, info, 1830))
				balance, err = model.GetUserQuota(userID, false)
				require.NoError(t, err)
				assert.Equal(t, 8170, balance)
			}
		})
	}
}

func TestTokenFastModeObservedTierSettlesWalletCacheAndTools(t *testing.T) {
	previousPrice := operation_setting.GetToolPrice(dto.BuildInToolFileSearch)
	operation_setting.SetToolPriceForTest(dto.BuildInToolFileSearch, 2)
	t.Cleanup(func() { operation_setting.SetToolPriceForTest(dto.BuildInToolFileSearch, previousPrice) })
	for _, tiered := range []bool{false, true} {
		for _, tier := range []string{"", "default", "priority", "fast"} {
			t.Run(map[bool]string{false: "ratio/", true: "tiered/"}[tiered]+tier, func(t *testing.T) {
				truncate(t)
				const userID = 732
				seedUser(t, userID, 10000)
				ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
				ctx.Request = httptest.NewRequest(http.MethodPost, "/pg/responses", nil)
				info := &relaycommon.RelayInfo{
					UserId: userID, IsPlayground: true, ForcePreConsume: true,
					UserSetting: dto.UserSetting{BillingPreference: "wallet_only"},
					FastMode:    true, OriginModelName: "gpt-6.2-sol", StartTime: time.Now(),
					ChannelMeta: &relaycommon.ChannelMeta{},
					PriceData: types.PriceData{ModelRatio: 1, CompletionRatio: 2, CacheRatio: 0.1,
						GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}},
					ResponsesUsageInfo: &relaycommon.ResponsesUsageInfo{
						BuiltInTools: map[string]*relaycommon.BuildInToolInfo{
							dto.BuildInToolFileSearch: {CallCount: 1},
						},
					},
				}
				if tiered {
					info.TieredBillingSnapshot = makeRelayInfo(`tier("standard", p * 2 + c * 4 + cr * 0.2)`, 1, 1000, 200).TieredBillingSnapshot
				}
				info.PriceData.AddOtherRatio("fast_mode", info.FastModePremiumRatio())
				require.Nil(t, PreConsumeBilling(ctx, 5000, info))
				balance, err := model.GetUserQuota(userID, false)
				require.NoError(t, err)
				require.Equal(t, 5000, balance)
				_, closer, err := info.FastModeRequestBody(strings.NewReader(`{"model":"gpt-6.2-sol","input":"hello"}`))
				require.NoError(t, err)
				require.NotNil(t, closer)
				require.NoError(t, closer.Close())
				info.ObserveFastModeTier([]byte(`{"type":"response.completed","response":{"service_tier":"` + tier + `"}}`))
				usage := &dto.Usage{PromptTokens: 1000, CompletionTokens: 200,
					PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 200}}
				summary := calculateTextQuotaSummary(ctx, info, usage)
				quota := summary.Quota
				if tiered {
					ok, tokenQuota, result := TryTieredSettle(info, BuildTieredTokenParams(usage, false, billingexpr.UsedVars(info.TieredBillingSnapshot.ExprString)))
					require.True(t, ok)
					require.NotNil(t, result)
					quota = composeTieredTextQuota(info, summary, tokenQuota, result)
				}
				expected, toolQuota, ratio := 2220, int64(1000), 1.0
				if tier == "priority" || tier == "fast" {
					expected, toolQuota, ratio = 3440, 1000, 2.0
				}
				assert.Equal(t, expected, quota)
				assert.Equal(t, toolQuota, summary.ToolCallSurchargeQuota.IntPart())
				require.NoError(t, SettleBilling(ctx, info, quota))
				balance, err = model.GetUserQuota(userID, false)
				require.NoError(t, err)
				assert.Equal(t, 10000-expected, balance, "unused Fast reservation must return to the wallet")
				other := GenerateTextOtherInfo(ctx, info, 1, 1, 2, 200, 0.1, 0, 1).Snapshot()
				assert.Equal(t, ratio, other["fast_mode_ratio"])
			})
		}
	}
}

func TestWalletExcessPrechargeReturnsAtSettlement(t *testing.T) {
	truncate(t)
	const userID = 731
	seedUser(t, userID, 500000)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/pg/chat/completions", nil)
	info := &relaycommon.RelayInfo{
		UserId: userID, IsPlayground: true, ForcePreConsume: true,
		UserSetting: dto.UserSetting{BillingPreference: "wallet_only"},
	}

	require.Nil(t, PreConsumeBilling(ctx, 110000, info))
	reserved, err := model.GetUserById(userID, false)
	require.NoError(t, err)
	assert.Equal(t, 390000, reserved.Quota, "a $0.22 precharge temporarily leaves $0.78")

	require.NoError(t, SettleBilling(ctx, info, 95000))
	settled, err := model.GetUserById(userID, false)
	require.NoError(t, err)
	assert.Equal(t, 405000, settled.Quota, "a $0.19 final charge returns $0.03, leaving $0.81")
	require.NoError(t, SettleBilling(ctx, info, 95000))
	settled, err = model.GetUserById(userID, false)
	require.NoError(t, err)
	assert.Equal(t, 405000, settled.Quota, "repeating settlement must not refund twice")
}
