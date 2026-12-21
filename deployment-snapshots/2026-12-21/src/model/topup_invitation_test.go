package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func seedTopUpInvitationUsers(t *testing.T) (User, User, User) {
	t.Helper()
	truncateTables(t)
	previous := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = previous })
	grandparent := User{Id: 8201, Username: "rebate_grandparent", AffCode: "rebate_gp", Status: common.UserStatusEnabled, Quota: 11}
	inviter := User{Id: 8202, Username: "rebate_inviter", AffCode: "rebate_parent", Status: common.UserStatusEnabled, Quota: 17, InviterId: grandparent.Id}
	invitee := User{Id: 8203, Username: "rebate_invitee", AffCode: "rebate_child", Status: common.UserStatusEnabled, Quota: 23, InviterId: inviter.Id}
	for _, user := range []*User{&grandparent, &inviter, &invitee} {
		require.NoError(t, DB.Create(user).Error)
	}
	return grandparent, inviter, invitee
}

func TestTopUpInvitationRewardsEveryPaymentExactlyOnce(t *testing.T) {
	grandparent, inviter, invitee := seedTopUpInvitationUsers(t)
	for index, amount := range []int64{100, 50} {
		tradeNo := []string{"rebate-first", "rebate-second"}[index]
		order := TopUp{UserId: invitee.Id, Amount: amount, Money: 10, TradeNo: tradeNo,
			PaymentProvider: PaymentProviderEpay, PaymentMethod: "alipay", Status: common.TopUpStatusPending}
		require.NoError(t, DB.Create(&order).Error)
		for attempt := 0; attempt < 2; attempt++ {
			alreadyDone, err := RechargeEpay(tradeNo, "alipay", "10.00", "127.0.0.1")
			require.NoError(t, err)
			assert.Equal(t, attempt > 0, alreadyDone)
		}
	}
	require.NoError(t, DB.First(&inviter, inviter.Id).Error)
	require.NoError(t, DB.First(&invitee, invitee.Id).Error)
	require.NoError(t, DB.First(&grandparent, grandparent.Id).Error)
	assert.Equal(t, 150*500000+23, invitee.Quota)
	assert.Equal(t, 15*500000, inviter.AffQuota)
	assert.Equal(t, 15*500000, inviter.AffHistoryQuota)
	assert.Equal(t, 17, inviter.Quota)
	assert.Zero(t, grandparent.AffQuota)
	assert.Zero(t, grandparent.AffHistoryQuota)
	assert.Equal(t, 11, grandparent.Quota)
	var logs int64
	require.NoError(t, LOG_DB.Model(&Log{}).Where("user_id = ? AND type = ?", inviter.Id, LogTypeSystem).Count(&logs).Error)
	assert.EqualValues(t, 2, logs)
}

func TestTopUpInvitationPaidProviders(t *testing.T) {
	tests := []struct {
		name     string
		provider string
		complete func(string) error
	}{
		{"stripe", PaymentProviderStripe, func(trade string) error { return Recharge(trade, "", "127.0.0.1") }},
		{"creem", PaymentProviderCreem, func(trade string) error { return RechargeCreem(trade, "", "", "127.0.0.1") }},
		{"waffo", PaymentProviderWaffo, func(trade string) error { return RechargeWaffo(trade, "127.0.0.1") }},
		{"pancake", PaymentProviderWaffoPancake, RechargeWaffoPancake},
		{"admin_paid_order", PaymentProviderEpay, func(trade string) error { return ManualCompleteTopUp(trade, "127.0.0.1") }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, inviter, invitee := seedTopUpInvitationUsers(t)
			order := TopUp{UserId: invitee.Id, Amount: 100, Money: 100, TradeNo: "rebate-" + test.name,
				PaymentProvider: test.provider, PaymentMethod: test.provider, Status: common.TopUpStatusPending}
			if test.provider == PaymentProviderCreem {
				order.Amount = 100 * 500000
			}
			require.NoError(t, DB.Create(&order).Error)
			require.NoError(t, test.complete(order.TradeNo))
			require.NoError(t, DB.First(&inviter, inviter.Id).Error)
			require.NoError(t, DB.First(&invitee, invitee.Id).Error)
			assert.Equal(t, 100*500000+23, invitee.Quota)
			assert.Equal(t, 10*500000, inviter.AffQuota)
			assert.Equal(t, 10*500000, inviter.AffHistoryQuota)
			if test.provider == PaymentProviderStripe || test.provider == PaymentProviderCreem {
				require.Error(t, test.complete(order.TradeNo))
			} else {
				require.NoError(t, test.complete(order.TradeNo))
			}
			require.NoError(t, DB.First(&inviter, inviter.Id).Error)
			assert.Equal(t, 10*500000, inviter.AffQuota)
			assert.Equal(t, 10*500000, inviter.AffHistoryQuota)
		})
	}
}

func TestTopUpInvitationDoesNotBackfillSuccessfulOrders(t *testing.T) {
	_, inviter, invitee := seedTopUpInvitationUsers(t)
	order := TopUp{UserId: invitee.Id, Amount: 100, Money: 100, TradeNo: "rebate-historical",
		PaymentProvider: PaymentProviderEpay, PaymentMethod: "alipay", Status: common.TopUpStatusSuccess,
		CompleteTime: common.GetTimestamp() - 86400}
	require.NoError(t, DB.Create(&order).Error)
	alreadyDone, err := RechargeEpay(order.TradeNo, "alipay", "100.00", "127.0.0.1")
	require.NoError(t, err)
	assert.True(t, alreadyDone)
	require.NoError(t, DB.First(&inviter, inviter.Id).Error)
	require.NoError(t, DB.First(&invitee, invitee.Id).Error)
	assert.Zero(t, inviter.AffQuota)
	assert.Zero(t, inviter.AffHistoryQuota)
	assert.Equal(t, 23, invitee.Quota)
}

func TestTopUpInvitationSkipsIneligibleInviters(t *testing.T) {
	for _, name := range []string{"none", "self", "missing", "disabled", "deleted"} {
		t.Run(name, func(t *testing.T) {
			_, inviter, invitee := seedTopUpInvitationUsers(t)
			switch name {
			case "none":
				require.NoError(t, DB.Model(&invitee).Update("inviter_id", 0).Error)
			case "self":
				require.NoError(t, DB.Model(&invitee).Update("inviter_id", invitee.Id).Error)
			case "missing":
				require.NoError(t, DB.Model(&invitee).Update("inviter_id", 99999).Error)
			case "disabled":
				require.NoError(t, DB.Model(&inviter).Update("status", common.UserStatusDisabled).Error)
			case "deleted":
				require.NoError(t, DB.Delete(&inviter).Error)
			}
			order := createEpayTestOrder(t, invitee.Id, "rebate-ineligible", PaymentProviderEpay, common.TopUpStatusPending)
			_, err := RechargeEpay(order.TradeNo, "alipay", "10.00", "127.0.0.1")
			require.NoError(t, err)
			require.NoError(t, DB.Unscoped().First(&inviter, inviter.Id).Error)
			require.NoError(t, DB.First(&invitee, invitee.Id).Error)
			assert.Equal(t, 2*500000+23, invitee.Quota)
			assert.Zero(t, inviter.AffQuota)
			assert.Zero(t, inviter.AffHistoryQuota)
			assert.Zero(t, invitee.AffQuota)
		})
	}
}

func TestTopUpInvitationDoesNotRewardGiftsOrBalancePayments(t *testing.T) {
	for _, name := range []string{"grant", "zero_money", "balance"} {
		t.Run(name, func(t *testing.T) {
			_, inviter, invitee := seedTopUpInvitationUsers(t)
			if name == "grant" {
				require.NoError(t, DB.Transaction(func(tx *gorm.DB) error {
					return CreditTopUpQuotaForSettlement(tx, invitee.Id, 10*500000)
				}))
			} else {
				order := TopUp{UserId: invitee.Id, Amount: 10, Money: 10, TradeNo: "rebate-gift-" + name,
					PaymentProvider: PaymentProviderEpay, PaymentMethod: "alipay", Status: common.TopUpStatusPending}
				if name == "zero_money" {
					order.Money = 0
				} else {
					order.PaymentProvider = PaymentProviderBalance
					order.PaymentMethod = PaymentMethodBalance
				}
				require.NoError(t, DB.Create(&order).Error)
				require.NoError(t, ManualCompleteTopUp(order.TradeNo, "127.0.0.1"))
			}
			require.NoError(t, DB.First(&inviter, inviter.Id).Error)
			require.NoError(t, DB.First(&invitee, invitee.Id).Error)
			assert.Equal(t, 10*500000+23, invitee.Quota)
			assert.Zero(t, inviter.AffQuota)
			assert.Zero(t, inviter.AffHistoryQuota)
		})
	}
}

func TestTopUpInvitationRollsBackPaymentAndRewardTogether(t *testing.T) {
	for _, name := range []string{"payer_limit", "inviter_balance_limit", "inviter_history_limit"} {
		t.Run(name, func(t *testing.T) {
			_, inviter, invitee := seedTopUpInvitationUsers(t)
			switch name {
			case "payer_limit":
				invitee.Quota = common.MaxWalletQuota
				require.NoError(t, DB.Model(&invitee).Update("quota", invitee.Quota).Error)
			case "inviter_balance_limit":
				inviter.AffQuota = common.MaxWalletQuota
				require.NoError(t, DB.Model(&inviter).Update("aff_quota", inviter.AffQuota).Error)
			case "inviter_history_limit":
				inviter.AffHistoryQuota = common.MaxWalletQuota
				require.NoError(t, DB.Model(&inviter).Update("aff_history", inviter.AffHistoryQuota).Error)
			}
			beforePayer, beforeAff, beforeHistory := invitee.Quota, inviter.AffQuota, inviter.AffHistoryQuota
			order := createEpayTestOrder(t, invitee.Id, "rebate-rollback", PaymentProviderEpay, common.TopUpStatusPending)
			_, err := RechargeEpay(order.TradeNo, "alipay", "10.00", "127.0.0.1")
			expectedError := ErrWalletQuotaLimitExceeded
			if name == "payer_limit" {
				expectedError = ErrTopUpQuotaLimitExceeded
			}
			require.ErrorIs(t, err, expectedError)
			require.NoError(t, DB.First(&invitee, invitee.Id).Error)
			require.NoError(t, DB.First(&inviter, inviter.Id).Error)
			assert.Equal(t, beforePayer, invitee.Quota)
			assert.Equal(t, beforeAff, inviter.AffQuota)
			assert.Equal(t, beforeHistory, inviter.AffHistoryQuota)
			assert.Equal(t, common.TopUpStatusPending, getTopUpStatusForPaymentGuardTest(t, order.TradeNo))
			var logs int64
			require.NoError(t, LOG_DB.Model(&Log{}).Where("user_id = ?", inviter.Id).Count(&logs).Error)
			assert.Zero(t, logs)
		})
	}
}

func TestTopUpInvitationCanTransferRewardToUsageBalance(t *testing.T) {
	_, inviter, invitee := seedTopUpInvitationUsers(t)
	order := createEpayTestOrder(t, invitee.Id, "rebate-transfer", PaymentProviderEpay, common.TopUpStatusPending)
	order.Amount = 100
	require.NoError(t, DB.Save(&order).Error)
	_, err := RechargeEpay(order.TradeNo, "alipay", "10.00", "127.0.0.1")
	require.NoError(t, err)
	require.NoError(t, inviter.TransferAffQuotaToQuota(10*500000))
	require.NoError(t, DB.First(&inviter, inviter.Id).Error)
	assert.Zero(t, inviter.AffQuota)
	assert.Equal(t, 10*500000, inviter.AffHistoryQuota)
	assert.Equal(t, 10*500000+17, inviter.Quota)
}

func TestTopUpInvitationTransferUpdatesUsageCache(t *testing.T) {
	_, inviter, _ := seedTopUpInvitationUsers(t)
	useUserCacheMiniRedis(t)
	inviter.AffQuota = 10 * 500000
	require.NoError(t, DB.Model(&inviter).Update("aff_quota", inviter.AffQuota).Error)
	require.NoError(t, populateUserCache(inviter))
	require.NoError(t, inviter.TransferAffQuotaToQuota(10*500000))
	_, err := cacheGetUserBase(inviter.Id)
	require.Error(t, err, "the previous invitation snapshot must be invalidated on commit")
	reloaded, err := GetUserCache(inviter.Id)
	require.NoError(t, err)
	assert.Equal(t, 10*500000+17, reloaded.Quota)
	cached, err := cacheGetUserBase(inviter.Id)
	require.NoError(t, err)
	assert.Equal(t, 10*500000+17, cached.Quota)
	require.NoError(t, DB.First(&inviter, inviter.Id).Error)
	assert.Zero(t, inviter.AffQuota)
	assert.Equal(t, cached.Quota, inviter.Quota)
}

func TestTopUpInvitationTransferPreservesRewardAtWalletLimit(t *testing.T) {
	_, inviter, _ := seedTopUpInvitationUsers(t)
	inviter.Quota = common.MaxWalletQuota
	inviter.AffQuota = 10 * 500000
	require.NoError(t, DB.Model(&inviter).Updates(map[string]interface{}{
		"quota": inviter.Quota, "aff_quota": inviter.AffQuota,
	}).Error)
	err := inviter.TransferAffQuotaToQuota(10 * 500000)
	require.ErrorIs(t, err, ErrTopUpQuotaLimitExceeded)
	require.NoError(t, DB.First(&inviter, inviter.Id).Error)
	assert.Equal(t, common.MaxWalletQuota, inviter.Quota)
	assert.Equal(t, 10*500000, inviter.AffQuota)
}
