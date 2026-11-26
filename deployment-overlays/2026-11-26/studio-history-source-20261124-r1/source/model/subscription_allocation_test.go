package model

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func prepareAllocationTest(t *testing.T) (User, SubscriptionPlan, int64) {
	t.Helper()
	prepareDailySubscriptionTest(t)
	user := User{Username: "split-allocation", Quota: 1000}
	require.NoError(t, DB.Create(&user).Error)
	plan := SubscriptionPlan{Title: "split", TotalAmount: 100, QuotaResetPeriod: SubscriptionResetNever}
	require.NoError(t, DB.Create(&plan).Error)
	InvalidateSubscriptionPlanCache(plan.Id)
	return user, plan, GetDBTimestamp()
}

func createAllocationSub(t *testing.T, user User, plan SubscriptionPlan, now, total, used, endOffset int64) UserSubscription {
	t.Helper()
	sub := UserSubscription{UserId: user.Id, PlanId: plan.Id, AmountTotal: total, AmountUsed: used,
		StartTime: now - 100, EndTime: now + endOffset, Status: "active", AllowWalletOverflow: true}
	require.NoError(t, DB.Create(&sub).Error)
	return sub
}

func TestSubscriptionAllocationOldestFirst(t *testing.T) {
	for _, test := range []struct {
		name                          string
		firstTotal, firstUsed, second int64
		amount, firstShare, nextShare int64
		sameExpiry                    bool
	}{
		{"34 remaining then next", 100, 66, 1000, 100, 34, 66, false},
		{"combined sufficient neither alone", 34, 0, 40, 60, 34, 26, false},
		{"equal expiry uses ID order", 34, 0, 40, 60, 34, 26, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			user, plan, now := prepareAllocationTest(t)
			first := createAllocationSub(t, user, plan, now, test.firstTotal, test.firstUsed, 3600)
			offset := int64(7200)
			if test.sameExpiry {
				offset = 3600
			}
			second := createAllocationSub(t, user, plan, now, test.second, 0, offset)
			result, err := PreConsumeUserSubscription("split", user.Id, "", 0, test.amount)
			require.NoError(t, err)
			require.Len(t, result.Allocations, 2)
			assert.Equal(t, first.Id, result.UserSubscriptionId)
			assert.Equal(t, first.Id, result.Allocations[0].UserSubscriptionId)
			assert.Equal(t, second.Id, result.Allocations[1].UserSubscriptionId)
			assert.Equal(t, test.firstShare, result.Allocations[0].Amount)
			assert.Equal(t, test.nextShare, result.Allocations[1].Amount)
			assert.Equal(t, test.amount, result.PreConsumed)
			assert.Zero(t, result.WalletConsumed)
			assert.Equal(t, test.firstTotal+test.second, result.AmountTotal)
			assert.Equal(t, test.firstUsed, result.AmountUsedBefore)
			assert.Equal(t, test.firstUsed+test.amount, result.AmountUsedAfter)
			retry, err := PreConsumeUserSubscription("split", user.Id, "", 0, 1)
			require.NoError(t, err)
			assert.Equal(t, result.PreConsumed, retry.PreConsumed)
			assert.Equal(t, result.AmountUsedAfter, retry.AmountUsedAfter)
			require.NoError(t, RefundSubscriptionPreConsume("split"))
			require.NoError(t, RefundSubscriptionPreConsume("split"))
			assert.Equal(t, test.firstUsed, getSubscriptionResetSub(t, first.Id).AmountUsed)
			assert.Zero(t, getSubscriptionResetSub(t, second.Id).AmountUsed)
			_, err = PreConsumeUserSubscription("split", user.Id, "", 0, 1)
			require.Error(t, err)
		})
	}
}

func TestSubscriptionAllocationReserveIncreaseDecrease(t *testing.T) {
	user, plan, now := prepareAllocationTest(t)
	first := createAllocationSub(t, user, plan, now, 100, 66, 3600)
	second := createAllocationSub(t, user, plan, now, 100, 0, 7200)
	_, err := PreConsumeUserSubscription("resize", user.Id, "", 0, 30)
	require.NoError(t, err)
	for _, test := range []struct{ amount, first, second int64 }{
		{60, 100, 26}, {20, 86, 0}, {50, 100, 16},
	} {
		result, err := ResizeSubscriptionPreConsume("resize", user.Id, test.amount, false, false)
		require.NoError(t, err)
		assert.Equal(t, test.amount, result.PreConsumed)
		assert.Equal(t, test.first, getSubscriptionResetSub(t, first.Id).AmountUsed)
		assert.Equal(t, test.second, getSubscriptionResetSub(t, second.Id).AmountUsed)
	}
	for i := 0; i < 2; i++ {
		result, err := ResizeSubscriptionPreConsume("resize", user.Id, 50, false, true)
		require.NoError(t, err)
		assert.EqualValues(t, 50, result.PreConsumed)
	}
	require.NoError(t, RefundSubscriptionPreConsume("resize"))
	assert.EqualValues(t, 66, getSubscriptionResetSub(t, first.Id).AmountUsed)
	assert.Zero(t, getSubscriptionResetSub(t, second.Id).AmountUsed)
}

func TestSubscriptionAllocationWalletDisplaySettlementAndRefund(t *testing.T) {
	user, plan, now := prepareAllocationTest(t)
	sub := createAllocationSub(t, user, plan, now, 100, 80, 3600)
	result, err := PreConsumeUserSubscriptionWithWallet("wallet-split", user.Id, "", 0, 50, true)
	require.NoError(t, err)
	assert.EqualValues(t, 50, result.PreConsumed)
	assert.EqualValues(t, 30, result.WalletConsumed)
	require.Len(t, result.Allocations, 2)
	assert.Zero(t, result.Allocations[1].UserSubscriptionId)
	balance, err := GetWalletBalance(user.Id)
	require.NoError(t, err)
	assert.Equal(t, WalletBalance{Quota: 970, SettledQuota: 1000, PendingQuota: 30, PendingRequestCount: 1}, balance)
	for _, test := range []struct{ amount, wallet int64 }{{60, 40}, {40, 20}} {
		result, err = ResizeSubscriptionPreConsume("wallet-split", user.Id, test.amount, true, false)
		require.NoError(t, err)
		assert.Equal(t, test.wallet, result.WalletConsumed)
	}
	for i := 0; i < 2; i++ {
		result, err = ResizeSubscriptionPreConsume("wallet-split", user.Id, 45, true, true)
		require.NoError(t, err)
		assert.EqualValues(t, 25, result.WalletConsumed)
	}
	balance, err = GetWalletBalance(user.Id)
	require.NoError(t, err)
	assert.Equal(t, WalletBalance{Quota: 975, SettledQuota: 975}, balance)
	require.NoError(t, RefundSubscriptionPreConsume("wallet-split"))
	require.NoError(t, RefundSubscriptionPreConsume("wallet-split"))
	balance, err = GetWalletBalance(user.Id)
	require.NoError(t, err)
	assert.Equal(t, WalletBalance{Quota: 1000, SettledQuota: 1000}, balance)
	assert.EqualValues(t, 80, getSubscriptionResetSub(t, sub.Id).AmountUsed)
	var wallet WalletPreConsumeRecord
	require.NoError(t, DB.Where("request_id = ?", "wallet-split").First(&wallet).Error)
	assert.Equal(t, walletPreConsumeRefunded, wallet.Status)
	assert.Zero(t, wallet.ActualQuota)
}

func TestSubscriptionAllocationWalletOnlyAndSettlementDebt(t *testing.T) {
	user, _, _ := prepareAllocationTest(t)
	require.NoError(t, DB.Model(&user).Update("quota", 10).Error)
	result, err := PreConsumeUserSubscriptionWithWallet("wallet-only", user.Id, "", 0, 5, true)
	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Zero(t, result.UserSubscriptionId)
	assert.Zero(t, result.AmountTotal)
	assert.EqualValues(t, 5, result.WalletConsumed)
	result, err = ResizeSubscriptionPreConsume("wallet-only", user.Id, 5, true, true)
	require.NoError(t, err)
	assert.EqualValues(t, 5, result.WalletConsumed)
	balance, err := GetWalletBalance(user.Id)
	require.NoError(t, err)
	assert.Equal(t, WalletBalance{Quota: 5, SettledQuota: 5}, balance)
	_, err = ResizeSubscriptionPreConsume("wallet-only", user.Id, 15, true, false)
	require.ErrorIs(t, err, ErrSubscriptionFundingInsufficient)
	result, err = ResizeSubscriptionPreConsume("wallet-only", user.Id, 15, true, true)
	require.NoError(t, err)
	assert.EqualValues(t, 15, result.PreConsumed)
	assert.EqualValues(t, 15, result.WalletConsumed)
	balance, err = GetWalletBalance(user.Id)
	require.NoError(t, err)
	assert.Equal(t, WalletBalance{Quota: -5, SettledQuota: -5}, balance)
	// Wallet's generic cleanup may remove settled display records. The split
	// ledger must still be sufficient for a delayed task refund.
	require.NoError(t, DB.Model(&WalletPreConsumeRecord{}).Where("request_id = ?", "wallet-only").
		UpdateColumn("updated_at", 0).Error)
	count, err := CleanupWalletPreConsumeRecords(1)
	require.NoError(t, err)
	assert.EqualValues(t, 1, count)
	require.NoError(t, RefundSubscriptionPreConsume("wallet-only"))
	balance, err = GetWalletBalance(user.Id)
	require.NoError(t, err)
	assert.Equal(t, WalletBalance{Quota: 10, SettledQuota: 10}, balance)
}

func TestSubscriptionAllocationWalletPolicyRollback(t *testing.T) {
	for _, test := range []struct {
		name       string
		caller     bool
		preference bool
		blockOther bool
		blockFirst bool
	}{
		{"caller disabled", false, false, false, false},
		{"subscription only", true, true, false, false},
		{"exhausted other active plan blocks", true, false, true, false},
		{"funding plan blocks", true, false, false, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			user, plan, now := prepareAllocationTest(t)
			sub := createAllocationSub(t, user, plan, now, 10, 0, 3600)
			if test.blockFirst {
				require.NoError(t, DB.Model(&sub).Update("allow_wallet_overflow", false).Error)
			}
			if test.blockOther {
				other := createAllocationSub(t, user, plan, now, 100, 100, 7200)
				require.NoError(t, DB.Model(&other).Update("allow_wallet_overflow", false).Error)
			}
			if test.preference {
				require.NoError(t, DB.Model(&user).Update("setting", `{"billing_preference":"subscription_only"}`).Error)
			}
			_, err := PreConsumeUserSubscriptionWithWallet("policy", user.Id, "", 0, 20, test.caller)
			require.ErrorIs(t, err, ErrSubscriptionFundingInsufficient)
			assert.Zero(t, getSubscriptionResetSub(t, sub.Id).AmountUsed)
			balance, err := GetWalletBalance(user.Id)
			require.NoError(t, err)
			assert.Equal(t, WalletBalance{Quota: 1000, SettledQuota: 1000}, balance)
			var count int64
			require.NoError(t, DB.Model(&SubscriptionPreConsumeRecord{}).Where("request_id = ?", "policy").Count(&count).Error)
			assert.Zero(t, count)
		})
	}
}

func TestSubscriptionAllocationTransactionRollback(t *testing.T) {
	user, plan, now := prepareAllocationTest(t)
	sub := createAllocationSub(t, user, plan, now, 10, 0, 3600)
	const callback = "split_charge_failure"
	require.NoError(t, DB.Callback().Create().Before("gorm:create").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "subscription_charge_allocations" {
			tx.AddError(errors.New("injected allocation persistence failure"))
		}
	}))
	t.Cleanup(func() { DB.Callback().Create().Remove(callback) })
	_, err := PreConsumeUserSubscriptionWithWallet("rollback", user.Id, "", 0, 20, true)
	require.ErrorContains(t, err, "injected allocation")
	assert.Zero(t, getSubscriptionResetSub(t, sub.Id).AmountUsed)
	balance, err := GetWalletBalance(user.Id)
	require.NoError(t, err)
	assert.Equal(t, WalletBalance{Quota: 1000, SettledQuota: 1000}, balance)
	var count int64
	require.NoError(t, DB.Model(&SubscriptionChargeAllocation{}).Count(&count).Error)
	assert.Zero(t, count)
	require.NoError(t, DB.Model(&SubscriptionPreConsumeRecord{}).Where("request_id = ?", "rollback").Count(&count).Error)
	assert.Zero(t, count)
}

func TestSubscriptionAllocationFutureStartsCannotFundOrBlockWallet(t *testing.T) {
	for _, daily := range []bool{false, true} {
		t.Run(map[bool]string{false: "full grant", true: "daily grant"}[daily], func(t *testing.T) {
			user, plan, now := prepareAllocationTest(t)
			future := createAllocationSub(t, user, plan, now, 100, 0, 3600)
			updates := map[string]interface{}{"start_time": now + 600, "allow_wallet_overflow": false}
			if daily {
				updates["quota_grant_mode"] = SubscriptionQuotaGrantDaily
				updates["daily_amount"] = int64(10)
			}
			require.NoError(t, DB.Model(&future).Updates(updates).Error)
			current := createAllocationSub(t, user, plan, now, 10, 0, 7200)
			_, err := PreConsumeUserSubscription("future-no-wallet", user.Id, "", 0, 15)
			require.ErrorIs(t, err, ErrSubscriptionFundingInsufficient)
			result, err := PreConsumeUserSubscriptionWithWallet("future-with-wallet", user.Id, "", 0, 15, true)
			require.NoError(t, err)
			assert.Equal(t, current.Id, result.UserSubscriptionId)
			assert.EqualValues(t, 5, result.WalletConsumed)
			assert.Zero(t, getSubscriptionResetSub(t, future.Id).AmountUsed)
		})
	}
}

func TestSubscriptionAllocationLegacyRoots(t *testing.T) {
	for _, resizing := range []bool{false, true} {
		t.Run(map[bool]string{false: "direct refund", true: "resize materializes"}[resizing], func(t *testing.T) {
			user, plan, now := prepareAllocationTest(t)
			first := createAllocationSub(t, user, plan, now, 34, 20, 3600)
			second := createAllocationSub(t, user, plan, now, 40, 0, 7200)
			root := SubscriptionPreConsumeRecord{RequestId: "legacy", UserId: user.Id,
				UserSubscriptionId: first.Id, PreConsumed: 10, Status: "consumed"}
			require.NoError(t, DB.Create(&root).Error)
			if resizing {
				result, err := ResizeSubscriptionPreConsume("legacy", user.Id, 30, false, false)
				require.NoError(t, err)
				require.Len(t, result.Allocations, 2)
				assert.EqualValues(t, 24, result.Allocations[0].Amount)
				assert.EqualValues(t, 6, result.Allocations[1].Amount)
			}
			require.NoError(t, RefundSubscriptionPreConsume("legacy"))
			require.NoError(t, RefundSubscriptionPreConsume("legacy"))
			assert.EqualValues(t, 10, getSubscriptionResetSub(t, first.Id).AmountUsed)
			assert.Zero(t, getSubscriptionResetSub(t, second.Id).AmountUsed)
		})
	}
}

func TestSubscriptionAllocationExpiredAndCancelledHolds(t *testing.T) {
	for _, status := range []string{"expired", "cancelled"} {
		t.Run(status, func(t *testing.T) {
			user, plan, now := prepareAllocationTest(t)
			first := createAllocationSub(t, user, plan, now, 100, 0, 3600)
			second := createAllocationSub(t, user, plan, now, 100, 0, 7200)
			_, err := PreConsumeUserSubscription("in-flight", user.Id, "", 0, 20)
			require.NoError(t, err)
			require.NoError(t, DB.Model(&first).Updates(map[string]interface{}{"status": status, "end_time": now - 10}).Error)
			result, err := ResizeSubscriptionPreConsume("in-flight", user.Id, 30, false, true)
			require.NoError(t, err)
			if status == "cancelled" {
				require.Len(t, result.Allocations, 2)
				assert.EqualValues(t, 20, result.Allocations[0].Amount)
				assert.EqualValues(t, 10, result.Allocations[1].Amount)
			} else {
				require.Len(t, result.Allocations, 1)
				assert.EqualValues(t, 30, result.Allocations[0].Amount)
			}
			_, err = ResizeSubscriptionPreConsume("in-flight", user.Id, 10, false, true)
			require.NoError(t, err)
			result, err = ResizeSubscriptionPreConsume("in-flight", user.Id, 25, false, true)
			require.NoError(t, err)
			if status == "cancelled" {
				require.Len(t, result.Allocations, 2)
				assert.EqualValues(t, 10, result.Allocations[0].Amount)
				assert.EqualValues(t, 15, result.Allocations[1].Amount)
			} else {
				require.Len(t, result.Allocations, 1)
				assert.EqualValues(t, 25, result.Allocations[0].Amount)
			}
			require.NoError(t, RefundSubscriptionPreConsume("in-flight"))
			assert.Zero(t, getSubscriptionResetSub(t, first.Id).AmountUsed)
			assert.Zero(t, getSubscriptionResetSub(t, second.Id).AmountUsed)
		})
	}
}

func TestSubscriptionAllocationResetDoesNotCreditNewCycle(t *testing.T) {
	for _, manual := range []bool{false, true} {
		t.Run(map[bool]string{false: "scheduled cycle", true: "manual same reset time"}[manual], func(t *testing.T) {
			user, plan, now := prepareAllocationTest(t)
			first := createAllocationSub(t, user, plan, now, 100, 0, 3600)
			second := createAllocationSub(t, user, plan, now, 100, 0, 7200)
			_, err := PreConsumeUserSubscription("old-cycle", user.Id, "", 0, 20)
			require.NoError(t, err)
			if manual {
				require.NoError(t, DB.Transaction(func(tx *gorm.DB) error {
					return resetUserSubscriptionTx(tx, &first, &plan, now, false)
				}))
			} else {
				require.NoError(t, DB.Model(&first).Updates(map[string]interface{}{
					"amount_used": 0, "last_reset_time": now,
				}).Error)
			}
			_, err = PreConsumeUserSubscription("new-cycle", user.Id, "", 0, 7)
			require.NoError(t, err)
			result, err := ResizeSubscriptionPreConsume("old-cycle", user.Id, 25, false, true)
			require.NoError(t, err)
			require.Len(t, result.Allocations, 1)
			assert.EqualValues(t, 25, result.Allocations[0].Amount)
			assert.EqualValues(t, 5, result.Allocations[0].CycleAmount)
			assert.EqualValues(t, 12, getSubscriptionResetSub(t, first.Id).AmountUsed)
			require.NoError(t, RefundSubscriptionPreConsume("old-cycle"))
			assert.EqualValues(t, 7, getSubscriptionResetSub(t, first.Id).AmountUsed)
			assert.Zero(t, getSubscriptionResetSub(t, second.Id).AmountUsed)
		})
	}
}

func TestSubscriptionAllocationLegacyManualResetAndNotificationCycle(t *testing.T) {
	user, plan, now := prepareAllocationTest(t)
	sub := createAllocationSub(t, user, plan, now, 100, 20, 3600)
	require.NoError(t, DB.Create(&SubscriptionPreConsumeRecord{
		RequestId: "legacy-before-reset", UserId: user.Id, UserSubscriptionId: sub.Id,
		PreConsumed: 20, Status: "consumed",
	}).Error)
	require.NoError(t, DB.Create(&QuotaNotificationRecord{
		UserId: user.Id, UserSubscriptionId: sub.Id, CycleKey: "old",
		AttemptId: "reset-test", Status: "sent", CreatedAt: now,
	}).Error)
	_, err := AdminResetUserSubscriptionsByPlan(user.Id, plan.Id, false)
	require.NoError(t, err)
	var count int64
	require.NoError(t, DB.Model(&QuotaNotificationRecord{}).Where("user_id = ?", user.Id).Count(&count).Error)
	assert.Zero(t, count)
	assert.Zero(t, getSubscriptionResetSub(t, sub.Id).AmountUsed)
	_, err = PreConsumeUserSubscription("after-legacy-reset", user.Id, "", 0, 7)
	require.NoError(t, err)
	require.NoError(t, RefundSubscriptionPreConsume("legacy-before-reset"))
	require.NoError(t, RefundSubscriptionPreConsume("legacy-before-reset"))
	assert.EqualValues(t, 7, getSubscriptionResetSub(t, sub.Id).AmountUsed)
}

func TestSubscriptionAllocationRetentionAndInputBounds(t *testing.T) {
	user, plan, now := prepareAllocationTest(t)
	sub := createAllocationSub(t, user, plan, now, 100, 0, 3600)
	for _, amount := range []int64{-1, common.MaxWalletQuota + 1, math.MaxInt64} {
		_, err := PreConsumeUserSubscription("invalid", user.Id, "", 0, amount)
		require.Error(t, err)
	}
	_, err := PreConsumeUserSubscription(strings.Repeat("x", 65), user.Id, "", 0, 1)
	require.Error(t, err)
	_, err = PreConsumeUserSubscription("retained", user.Id, "", 0, 10)
	require.NoError(t, err)
	other := User{Username: "different-owner", AffCode: "other"}
	require.NoError(t, DB.Create(&other).Error)
	_, err = PreConsumeUserSubscription("retained", other.Id, "", 0, 10)
	require.ErrorContains(t, err, "owner conflict")
	for _, root := range []SubscriptionPreConsumeRecord{
		{RequestId: "live-legacy", UserId: user.Id, Status: "consumed"},
		{RequestId: "refunded-legacy", UserId: user.Id, Status: "refunded"},
	} {
		require.NoError(t, DB.Create(&root).Error)
	}
	require.NoError(t, DB.Model(&SubscriptionPreConsumeRecord{}).Where("user_id = ?", user.Id).
		UpdateColumn("updated_at", 0).Error)
	count, err := CleanupSubscriptionPreConsumeRecords(1)
	require.NoError(t, err)
	assert.EqualValues(t, 1, count)
	require.NoError(t, RefundSubscriptionPreConsume("retained"))
	assert.Zero(t, getSubscriptionResetSub(t, sub.Id).AmountUsed)
	require.NoError(t, DB.Model(&SubscriptionPreConsumeRecord{}).Where("request_id = ?", "retained").
		UpdateColumn("updated_at", 0).Error)
	count, err = CleanupSubscriptionPreConsumeRecords(1)
	require.NoError(t, err)
	assert.Zero(t, count)
	require.NoError(t, RefundSubscriptionPreConsume("retained"))
}
