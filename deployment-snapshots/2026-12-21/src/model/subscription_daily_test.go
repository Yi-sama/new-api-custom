package model

import (
	"fmt"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const subscriptionDaySeconds = int64(24 * time.Hour / time.Second)

func prepareDailySubscriptionTest(t *testing.T) {
	t.Helper()
	truncateTables(t)
	require.NoError(t, DB.AutoMigrate(&SubscriptionPreConsumeRecord{}, &SubscriptionChargeAllocation{}, &QuotaNotificationRecord{}, &WalletPreConsumeRecord{}))
	t.Cleanup(func() {
		DB.Exec("DELETE FROM wallet_pre_consume_records")
		DB.Exec("DELETE FROM subscription_charge_allocations")
		DB.Exec("DELETE FROM quota_notification_records")
		DB.Exec("DELETE FROM subscription_pre_consume_records")
	})
}

func TestDailySubscriptionRepurchaseQuoteMatchesChargeAndLimit(t *testing.T) {
	prepareDailySubscriptionTest(t)
	oldUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 100
	t.Cleanup(func() { common.QuotaPerUnit = oldUnit })

	user := User{Username: "daily-repurchase", Quota: 2000}
	require.NoError(t, DB.Create(&user).Error)
	plan := SubscriptionPlan{
		Title: "Daily grants", Enabled: true, PriceAmount: 10.05, MaxPurchasePerUser: 2,
		DurationUnit: SubscriptionDurationMonth, DurationValue: 1,
		QuotaGrantMode: SubscriptionQuotaGrantDaily, DailyAmount: 100, TotalAmount: 3000,
	}
	require.NoError(t, DB.Create(&plan).Error)
	InvalidateSubscriptionPlanCache(plan.Id)
	for i, price := range []float64{10.05, 9.05} {
		quote, err := GetSubscriptionCheckoutQuote(user.Id, &plan)
		require.NoError(t, err)
		assert.EqualValues(t, i, quote.PurchaseCount)
		assert.Equal(t, i > 0, quote.Eligible)
		assert.Equal(t, price, quote.Amount)
		require.NoError(t, PurchaseSubscriptionWithBalance(user.Id, plan.Id))
	}
	const limit = "Purchase limit for this plan has been reached"
	_, err := GetSubscriptionCheckoutQuote(user.Id, &plan)
	require.EqualError(t, err, limit)
	require.EqualError(t, PurchaseSubscriptionWithBalance(user.Id, plan.Id), limit)
	require.NoError(t, DB.First(&user, user.Id).Error)
	assert.Equal(t, 90, user.Quota)
	var orders []SubscriptionOrder
	require.NoError(t, DB.Where("user_id = ?", user.Id).Order("id").Find(&orders).Error)
	require.Len(t, orders, 2)
	for i, order := range orders {
		require.NotNil(t, order.OriginalMoney)
		assert.Equal(t, 10.05, *order.OriginalMoney)
		assert.Equal(t, i > 0, order.RepurchaseDiscount)
		assert.Equal(t, PaymentProviderBalance, order.PaymentProvider)
	}
	assert.Equal(t, 10.05, orders[0].Money)
	assert.Equal(t, 9.05, orders[1].Money)
}

func TestDailySubscriptionGrantScheduleCapsAtLifetimeTotal(t *testing.T) {
	start := int64(1_000_000)
	sub := &UserSubscription{
		AmountTotal:    60,
		QuotaGrantMode: SubscriptionQuotaGrantDaily,
		DailyAmount:    2,
		StartTime:      start,
		EndTime:        start + 30*subscriptionDaySeconds,
	}

	assert.EqualValues(t, 2, subscriptionGrantedAmount(sub, start))
	assert.EqualValues(t, 20, subscriptionGrantedAmount(sub, start+9*subscriptionDaySeconds))
	assert.EqualValues(t, 60, subscriptionGrantedAmount(sub, sub.EndTime-1))
	assert.EqualValues(t, 60, subscriptionGrantedAmount(sub, sub.EndTime))
	assert.Zero(t, nextSubscriptionGrantTime(sub, sub.EndTime-1))
}

func TestDailySubscriptionPreConsumeRetainAndRefund(t *testing.T) {
	prepareDailySubscriptionTest(t)
	now := GetDBTimestamp()
	for id := 701; id <= 705; id++ {
		require.NoError(t, DB.Create(&User{Id: id, Username: fmt.Sprintf("daily-%d", id), AffCode: fmt.Sprintf("d%d", id)}).Error)
	}

	active := &UserSubscription{
		UserId:            701,
		AmountTotal:       1_000_000,
		QuotaGrantMode:    SubscriptionQuotaGrantDaily,
		DailyAmount:       1_000_000,
		QuotaExpiryPolicy: SubscriptionQuotaExpiryExpire,
		StartTime:         now - 30,
		EndTime:           now + 30*subscriptionDaySeconds,
		Status:            "active",
	}
	require.NoError(t, DB.Create(active).Error)

	_, err := PreConsumeUserSubscription("daily-over-earned", active.UserId, "", 0, 1_000_001)
	require.Error(t, err)
	preConsumed, err := PreConsumeUserSubscription("daily-partial", active.UserId, "", 0, 500_000)
	require.NoError(t, err)
	assert.EqualValues(t, 1_000_000, preConsumed.AmountTotal)
	require.NoError(t, PostConsumeUserSubscriptionDelta(active.Id, 500_000))
	require.Error(t, PostConsumeUserSubscriptionDelta(active.Id, 1))

	refundable := &UserSubscription{
		UserId:            702,
		AmountTotal:       1_000_000,
		QuotaGrantMode:    SubscriptionQuotaGrantDaily,
		DailyAmount:       1_000_000,
		QuotaExpiryPolicy: SubscriptionQuotaExpiryExpire,
		StartTime:         now - 30,
		EndTime:           now + 30*subscriptionDaySeconds,
		Status:            "active",
	}
	require.NoError(t, DB.Create(refundable).Error)
	_, err = PreConsumeUserSubscription("daily-refund", refundable.UserId, "", 0, 400_000)
	require.NoError(t, err)
	require.NoError(t, RefundSubscriptionPreConsume("daily-refund"))
	require.NoError(t, RefundSubscriptionPreConsume("daily-refund"))
	assert.Zero(t, getSubscriptionResetSub(t, refundable.Id).AmountUsed)

	retained := &UserSubscription{
		UserId:            703,
		AmountTotal:       3_000_000,
		QuotaGrantMode:    SubscriptionQuotaGrantDaily,
		DailyAmount:       1_000_000,
		QuotaExpiryPolicy: SubscriptionQuotaExpiryRetain,
		StartTime:         now - 2*subscriptionDaySeconds,
		EndTime:           now - 1,
		Status:            "expired",
	}
	require.NoError(t, DB.Create(retained).Error)
	retainedPreConsume, err := PreConsumeUserSubscription("daily-retain", retained.UserId, "", 0, 1_000_000)
	require.NoError(t, err)
	assert.EqualValues(t, 2_000_000, retainedPreConsume.AmountTotal)

	expired := &UserSubscription{
		UserId:            704,
		AmountTotal:       3_000_000,
		QuotaGrantMode:    SubscriptionQuotaGrantDaily,
		DailyAmount:       1_000_000,
		QuotaExpiryPolicy: SubscriptionQuotaExpiryExpire,
		StartTime:         now - 2*subscriptionDaySeconds,
		EndTime:           now - 1,
		Status:            "expired",
	}
	cancelled := *retained
	cancelled.Id = 0
	cancelled.UserId = 705
	cancelled.Status = "cancelled"
	require.NoError(t, DB.Create(expired).Error)
	require.NoError(t, DB.Create(&cancelled).Error)
	_, err = PreConsumeUserSubscription("daily-expired", expired.UserId, "", 0, 1)
	require.Error(t, err)
	_, err = PreConsumeUserSubscription("daily-cancelled", cancelled.UserId, "", 0, 1)
	require.Error(t, err)

	assert.True(t, subscriptionIsTimeActiveOrRetained(active, now))
	active.AmountUsed = 1_000_000
	assert.True(t, subscriptionIsTimeActiveOrRetained(active, now))
	assert.False(t, subscriptionCanPreConsume(active, now))
	assert.True(t, subscriptionCanPreConsume(retained, now))
	assert.False(t, subscriptionCanPreConsume(&cancelled, now))
}

func TestDailySubscriptionSnapshotAndManualReset(t *testing.T) {
	prepareDailySubscriptionTest(t)
	user := &User{Username: "daily-snapshot", Password: "unused", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: "default"}
	require.NoError(t, DB.Create(user).Error)
	plan := &SubscriptionPlan{
		Title:                   "daily snapshot",
		DurationUnit:            SubscriptionDurationDay,
		DurationValue:           30,
		TotalAmount:             3_000_000,
		QuotaGrantMode:          SubscriptionQuotaGrantDaily,
		DailyAmount:             1_000_000,
		QuotaExpiryPolicy:       SubscriptionQuotaExpiryRetain,
		QuotaResetPeriod:        SubscriptionResetDaily,
		QuotaResetCustomSeconds: 60,
	}
	require.NoError(t, DB.Create(plan).Error)
	sub, err := CreateUserSubscriptionFromPlanTx(DB, user.Id, plan, "test")
	require.NoError(t, err)
	assert.Equal(t, SubscriptionQuotaGrantDaily, sub.QuotaGrantMode)
	assert.EqualValues(t, 1_000_000, sub.DailyAmount)
	assert.Equal(t, SubscriptionQuotaExpiryRetain, sub.QuotaExpiryPolicy)
	assert.Zero(t, sub.NextResetTime)

	require.NoError(t, DB.Model(&SubscriptionPlan{}).Where("id = ?", plan.Id).Updates(map[string]interface{}{
		"quota_grant_mode":   SubscriptionQuotaGrantFull,
		"daily_amount":       int64(0),
		"quota_reset_period": SubscriptionResetDaily,
	}).Error)
	InvalidateSubscriptionPlanCache(plan.Id)
	require.NoError(t, DB.Model(&UserSubscription{}).Where("id = ?", sub.Id).Update("amount_used", int64(123)).Error)
	_, err = AdminResetUserSubscriptionsByPlan(user.Id, plan.Id, true)
	require.Error(t, err)
	assert.EqualValues(t, 123, getSubscriptionResetSub(t, sub.Id).AmountUsed)
}

func TestDailySubscriptionSplitUsesOnlyEarnedAllowance(t *testing.T) {
	user, plan, now := prepareAllocationTest(t)
	daily := createAllocationSub(t, user, plan, now, 100, 7, 3600)
	require.NoError(t, DB.Model(&daily).Updates(map[string]interface{}{
		"quota_grant_mode": SubscriptionQuotaGrantDaily, "daily_amount": 10,
	}).Error)
	next := createAllocationSub(t, user, plan, now, 20, 0, 7200)
	result, err := PreConsumeUserSubscription("earned-split", user.Id, "", 0, 15)
	require.NoError(t, err)
	require.Len(t, result.Allocations, 2)
	assert.EqualValues(t, 3, result.Allocations[0].Amount)
	assert.EqualValues(t, 12, result.Allocations[1].Amount)
	assert.EqualValues(t, 10, getSubscriptionResetSub(t, daily.Id).AmountUsed)
	assert.EqualValues(t, 12, getSubscriptionResetSub(t, next.Id).AmountUsed)
	_, err = ResizeSubscriptionPreConsume("earned-split", user.Id, 24, false, false)
	require.ErrorIs(t, err, ErrSubscriptionFundingInsufficient)
	result, err = ResizeSubscriptionPreConsume("earned-split", user.Id, 24, true, false)
	require.NoError(t, err)
	assert.EqualValues(t, 1, result.WalletConsumed)
	assert.EqualValues(t, 10, getSubscriptionResetSub(t, daily.Id).AmountUsed)
	require.NoError(t, RefundSubscriptionPreConsume("earned-split"))
	assert.EqualValues(t, 7, getSubscriptionResetSub(t, daily.Id).AmountUsed)
	assert.Zero(t, getSubscriptionResetSub(t, next.Id).AmountUsed)
}

func TestDailySubscriptionSettlementUsesAuthorizedEarnedQuotaAfterExpiry(t *testing.T) {
	for _, status := range []string{"active", "expired"} {
		t.Run(status, func(t *testing.T) {
			user, plan, now := prepareAllocationTest(t)
			daily := createAllocationSub(t, user, plan, now, 3000, 750, 3600)
			require.NoError(t, DB.Model(&daily).Updates(map[string]interface{}{
				"quota_grant_mode": SubscriptionQuotaGrantDaily, "daily_amount": int64(1000),
			}).Error)
			_, err := PreConsumeUserSubscription("daily-authorized-expiry", user.Id, "", 0, 200)
			require.NoError(t, err)
			require.NoError(t, DB.Model(&daily).Updates(map[string]interface{}{
				"end_time": now - 1, "status": status,
			}).Error)
			_, err = ResizeSubscriptionPreConsume("daily-authorized-expiry", user.Id, 210, false, false)
			require.ErrorIs(t, err, ErrSubscriptionFundingInsufficient)
			for i := 0; i < 2; i++ {
				result, err := ResizeSubscriptionPreConsume("daily-authorized-expiry", user.Id, 210, false, true)
				require.NoError(t, err)
				assert.Zero(t, result.WalletConsumed)
				assert.EqualValues(t, 1000, result.AmountTotal)
				assert.EqualValues(t, 750, result.AmountUsedBefore)
				assert.EqualValues(t, 960, result.AmountUsedAfter)
				assert.EqualValues(t, 960, getSubscriptionResetSub(t, daily.Id).AmountUsed)
			}
			_, err = ResizeSubscriptionPreConsume("daily-authorized-expiry", user.Id, 251, false, true)
			require.ErrorIs(t, err, ErrSubscriptionFundingInsufficient)
			assert.EqualValues(t, 960, getSubscriptionResetSub(t, daily.Id).AmountUsed)
			_, err = PreConsumeUserSubscription("daily-new-expired-request", user.Id, "", 0, 1)
			require.ErrorIs(t, err, ErrSubscriptionFundingInsufficient)
			require.NoError(t, RefundSubscriptionPreConsume("daily-authorized-expiry"))
			require.NoError(t, RefundSubscriptionPreConsume("daily-authorized-expiry"))
			assert.EqualValues(t, 750, getSubscriptionResetSub(t, daily.Id).AmountUsed)
		})
	}
}
