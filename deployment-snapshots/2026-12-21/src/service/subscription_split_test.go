package service

import (
	"context"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	hosttypes "github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSplitSubscriptionUsesExactDustAndLogsEveryShare(t *testing.T) {
	c, info := setupSubscriptionRollover(t, true, "subscription_only", true)
	require.NoError(t, model.DB.Model(&model.UserSubscription{}).Where("id = ?", 620201).
		Update("amount_used", 66).Error)
	session, apiErr := newRegularBillingSession(c, info, 100, false)
	require.Nil(t, apiErr)
	require.NoError(t, session.Settle(100))
	assert.EqualValues(t, 100, getSubscriptionUsed(t, 620201))
	assert.EqualValues(t, 66, getSubscriptionUsed(t, 620202))
	assert.Equal(t, 5000, getUserQuota(t, info.UserId))
	assert.Equal(t, 900, getTokenRemainQuota(t, info.TokenId))
	assert.Equal(t, []hosttypes.SubscriptionAllocation{
		{SubscriptionId: 620201, Quota: 34},
		{SubscriptionId: 620202, Quota: 66},
	}, info.SubscriptionAllocations)
	fields := model.NewLogOther()
	appendBillingInfo(info, fields)
	other := fields.Snapshot()
	assert.EqualValues(t, 100, other["subscription_consumed"])
	assert.EqualValues(t, 0, other["wallet_quota_deducted"])
	assert.Equal(t, info.SubscriptionAllocations, other["subscription_allocations"])
	assert.Equal(t, info.RequestId, other["billing_request_id"])
}

func TestSplitSubscriptionCombinesBalancesWithoutAWholeRequestFit(t *testing.T) {
	c, info := setupSubscriptionRollover(t, true, "subscription_only", true)
	require.NoError(t, model.DB.Model(&model.UserSubscription{}).Where("id = ?", 620202).
		Update("amount_total", 20).Error)
	session, apiErr := newRegularBillingSession(c, info, 35, false)
	require.Nil(t, apiErr)
	require.NoError(t, session.Settle(35))
	assert.EqualValues(t, 100, getSubscriptionUsed(t, 620201))
	assert.EqualValues(t, 15, getSubscriptionUsed(t, 620202))
	assert.Equal(t, 965, getTokenRemainQuota(t, info.TokenId))
}

func TestSplitTaskPersistsLedgerAndRefundsTheOriginalSources(t *testing.T) {
	c, info := setupSubscriptionRollover(t, true, "subscription_only", true)
	session, apiErr := newRegularBillingSession(c, info, 35, false)
	require.Nil(t, apiErr)
	require.NoError(t, session.Settle(35))
	require.NoError(t, model.DB.AutoMigrate(&model.Task{}))
	info.ChannelMeta = &relaycommon.ChannelMeta{}
	task := model.InitTask(constant.TaskPlatformOCMJ, info)
	task.Quota = 35
	require.NoError(t, task.Insert())
	var stored model.Task
	require.NoError(t, model.DB.First(&stored, task.ID).Error)
	assert.Equal(t, info.RequestId, stored.PrivateData.BillingRequestId)
	assert.False(t, stored.PrivateData.BillingAllowWallet)
	require.NoError(t, taskAdjustFunding(&stored, -10))
	assert.EqualValues(t, 100, getSubscriptionUsed(t, 620201))
	assert.EqualValues(t, 5, getSubscriptionUsed(t, 620202))
	stored.Quota = 25
	require.NoError(t, taskAdjustFunding(&stored, -25))
	require.NoError(t, taskAdjustFunding(&stored, -25))
	assert.EqualValues(t, 80, getSubscriptionUsed(t, 620201))
	assert.Zero(t, getSubscriptionUsed(t, 620202))
	assert.Equal(t, 5000, getUserQuota(t, info.UserId))
}

func TestSplitWalletPortionSettlesEvenWhenPreconsumeEqualsActual(t *testing.T) {
	c, info := setupSubscriptionRollover(t, false, "subscription_first", true)
	session, apiErr := newRegularBillingSession(c, info, 35, false)
	require.Nil(t, apiErr)
	balance, err := model.GetWalletBalance(info.UserId)
	require.NoError(t, err)
	assert.EqualValues(t, 15, balance.PendingQuota)
	assert.EqualValues(t, 5000, balance.SettledQuota)
	require.NoError(t, session.Settle(35))
	balance, err = model.GetWalletBalance(info.UserId)
	require.NoError(t, err)
	assert.Zero(t, balance.PendingQuota)
	assert.EqualValues(t, 4985, balance.SettledQuota)
	assert.EqualValues(t, 100, getSubscriptionUsed(t, 620201))
}

func TestBillingSessionLateTaskRefundRestoresSplitAndTokenAfterRepricing(t *testing.T) {
	ctx, info := setupSubscriptionRollover(t, false, "subscription_first", true)
	require.NoError(t, model.DB.AutoMigrate(&model.Task{}, &model.Log{}, &model.Channel{}))
	seedChannel(t, 83)
	info.ChannelMeta = &relaycommon.ChannelMeta{ChannelId: 83}
	require.Nil(t, PreConsumeBilling(ctx, 10, info))
	require.Nil(t, PreConsumeBilling(ctx, 35, info))
	require.NoError(t, info.Billing.Settle(35))
	task := model.InitTask(constant.TaskPlatformOCMJ, info)
	task.PrivateData.BillingSource = info.BillingSource
	task.PrivateData.SubscriptionId = info.SubscriptionId
	task.PrivateData.TokenId = info.TokenId
	task.Quota = 35
	require.NoError(t, task.Insert())
	seedChargedAccounting(t, info.UserId, task.ChannelId, info.TokenId, 35, 1)
	var stored model.Task
	require.NoError(t, model.DB.First(&stored, task.ID).Error)
	require.Equal(t, info.RequestId, stored.PrivateData.BillingRequestId)
	require.True(t, stored.PrivateData.BillingAllowWallet)
	RecalculateTaskQuota(context.Background(), &stored, 25, common.NewMessage("Adjusted by the channel adaptor"))
	assert.Equal(t, 25, getTaskQuota(t, task.ID))
	assert.EqualValues(t, 100, getSubscriptionUsed(t, 620201))
	assert.Equal(t, 4995, getUserQuota(t, info.UserId))
	assert.Equal(t, 975, getTokenRemainQuota(t, info.TokenId))
	require.True(t, RefundTaskQuota(context.Background(), &stored, "task failed"))
	require.NoError(t, model.DB.First(&stored, task.ID).Error)
	require.Zero(t, stored.Quota)
	require.True(t, RefundTaskQuota(context.Background(), &stored, "duplicate"))
	assert.EqualValues(t, 80, getSubscriptionUsed(t, 620201))
	assert.Equal(t, 5000, getUserQuota(t, info.UserId))
	assert.Equal(t, 1000, getTokenRemainQuota(t, info.TokenId))
}

func TestSplitTaskDoesNotTreatGiftInclusiveQuotaAsPaidFallback(t *testing.T) {
	for _, source := range []string{BillingSourceImageStudio, BillingSourceTavern} {
		info := &relaycommon.RelayInfo{
			BillingSource: source, ChannelMeta: &relaycommon.ChannelMeta{},
			SubscriptionChargeRequestId: "paid-fallback-only", SubscriptionWalletAllowed: true,
		}
		task := model.InitTask(constant.TaskPlatformOCMJ, info)
		assert.Empty(t, task.PrivateData.BillingRequestId)
		assert.False(t, task.PrivateData.BillingAllowWallet)
	}
}
