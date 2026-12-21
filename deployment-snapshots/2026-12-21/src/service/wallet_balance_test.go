package service

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBillingSessionSettlesWalletDisplayEvenWhenDeltaIsZero(t *testing.T) {
	truncate(t)
	const userID = 731
	seedUser(t, userID, 500000)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/pg/chat/completions", nil)
	info := &relaycommon.RelayInfo{UserId: userID, IsPlayground: true, ForcePreConsume: true,
		UserSetting: dto.UserSetting{BillingPreference: "wallet_only"}}
	require.Nil(t, PreConsumeBilling(ctx, 110000, info))
	balance, err := model.GetWalletBalance(userID)
	require.NoError(t, err)
	assert.Equal(t, int64(500000), balance.SettledQuota)
	require.NoError(t, info.Billing.Reserve(120000))
	balance, err = model.GetWalletBalance(userID)
	require.NoError(t, err)
	assert.Equal(t, int64(120000), balance.PendingQuota)
	assert.Equal(t, int64(500000), balance.SettledQuota)
	require.NoError(t, SettleBilling(ctx, info, 120000))
	balance, err = model.GetWalletBalance(userID)
	require.NoError(t, err)
	assert.Equal(t, model.WalletBalance{Quota: 380000, SettledQuota: 380000}, balance)
}

func TestBillingSessionBeforeSubmitExtendsOneHoldAndRollsBackTokenFailure(t *testing.T) {
	truncate(t)
	const id = 732
	seedUser(t, id, 100)
	seedToken(t, id, id, "retry-wallet", 70)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	info := &relaycommon.RelayInfo{UserId: id, TokenId: id, TokenKey: "retry-wallet", ForcePreConsume: true,
		UserSetting: dto.UserSetting{BillingPreference: "wallet_only"}}
	require.Nil(t, PreConsumeBilling(ctx, 30, info))
	require.Nil(t, PreConsumeBilling(ctx, 60, info))
	require.Nil(t, PreConsumeBilling(ctx, 60, info))
	require.Nil(t, PreConsumeBilling(ctx, 10, info))
	apiErr := PreConsumeBilling(ctx, 80, info)
	require.NotNil(t, apiErr)
	assert.Equal(t, types.ErrorCodePreConsumeTokenQuotaFailed, apiErr.GetErrorCode())
	apiErr = PreConsumeBilling(ctx, 101, info)
	require.NotNil(t, apiErr)
	assert.Equal(t, types.ErrorCodeInsufficientUserQuota, apiErr.GetErrorCode())
	balance, err := model.GetWalletBalance(id)
	require.NoError(t, err)
	assert.Equal(t, model.WalletBalance{Quota: 40, PendingQuota: 60, PendingRequestCount: 1, SettledQuota: 100}, balance)
	assert.Equal(t, 10, getTokenRemainQuota(t, id))
	assert.Equal(t, 60, info.FinalPreConsumedQuota)
	require.NoError(t, info.Billing.Settle(50))
	balance, err = model.GetWalletBalance(id)
	require.NoError(t, err)
	assert.Equal(t, model.WalletBalance{Quota: 50, SettledQuota: 50}, balance)
	assert.Equal(t, 20, getTokenRemainQuota(t, id))
}

func TestBillingSessionBeforeSubmitRollsBackDebitOnFinalizedHold(t *testing.T) {
	truncate(t)
	const id = 734
	seedUser(t, id, 100)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/pg/chat/completions", nil)
	info := &relaycommon.RelayInfo{UserId: id, IsPlayground: true, ForcePreConsume: true,
		UserSetting: dto.UserSetting{BillingPreference: "wallet_only"}}
	require.Nil(t, PreConsumeBilling(ctx, 30, info))
	require.NoError(t, model.RefundWalletPreConsume(info.RequestId, id))
	require.Error(t, info.Billing.ReserveBeforeSubmit(50))
	balance, err := model.GetWalletBalance(id)
	require.NoError(t, err)
	assert.Equal(t, model.WalletBalance{Quota: 100, SettledQuota: 100}, balance)
	assert.Equal(t, 30, info.Billing.GetPreConsumedQuota())
}

func TestBillingSessionStrictReservationEndsTrustedBypass(t *testing.T) {
	truncate(t)
	const id = 733
	seedUser(t, id, 100)
	settings := operation_setting.GetQuotaSetting()
	previous := settings.TrustQuotaUSD
	settings.TrustQuotaUSD = 1 / common.QuotaPerUnit
	t.Cleanup(func() { settings.TrustQuotaUSD = previous })
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/pg/chat/completions", nil)
	info := &relaycommon.RelayInfo{UserId: id, IsPlayground: true, TokenUnlimited: true,
		UserSetting: dto.UserSetting{BillingPreference: "wallet_only"}}
	require.Nil(t, PreConsumeBilling(ctx, 20, info))
	require.NoError(t, info.Billing.Reserve(40))
	assert.Zero(t, info.Billing.GetPreConsumedQuota())
	require.Error(t, info.Billing.ReserveBeforeSubmit(101))
	assert.Equal(t, 100, getUserQuota(t, id))
	require.NoError(t, info.Billing.ReserveBeforeSubmit(40))
	require.NoError(t, info.Billing.Reserve(60))
	assert.Equal(t, 60, info.Billing.GetPreConsumedQuota())
	assert.Equal(t, 40, getUserQuota(t, id))
	require.NoError(t, info.Billing.Settle(60))
}

func TestBillingSessionNoPaidReservationForFreeOrSponsoredUsage(t *testing.T) {
	for _, info := range []*relaycommon.RelayInfo{
		{DailyTokenPoolFree: true, BillingSource: BillingSourceDailyTokenPool},
		{BillingSource: BillingSourceStudioTranslationSponsor},
	} {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		require.Nil(t, PreConsumeBilling(ctx, 50, info))
		require.Nil(t, PreConsumeBilling(ctx, 100, info))
		require.NoError(t, SettleBilling(ctx, info, 120))
		assert.Nil(t, info.Billing)
		assert.Zero(t, info.FinalPreConsumedQuota)
	}
}
