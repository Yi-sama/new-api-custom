package model

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const quotaNotificationNow = int64(1_800_000_000)

func setupQuotaNotificationDB(t *testing.T) *UserSubscription {
	t.Helper()
	oldDB := DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&SubscriptionPlan{}, &UserSubscription{}, &QuotaNotificationRecord{}))
	DB = db
	t.Cleanup(func() {
		DB = oldDB
		InvalidateSubscriptionPlanCache(81001)
		require.NoError(t, sqlDB.Close())
	})
	InvalidateSubscriptionPlanCache(81001)
	require.NoError(t, DB.Create(&SubscriptionPlan{
		Id: 81001, Title: "Quota warning fixture", DurationUnit: "day",
		DurationValue: 30, QuotaResetPeriod: SubscriptionResetNever,
	}).Error)
	sub := &UserSubscription{
		Id: 9, UserId: 106, PlanId: 81001, AmountTotal: 1000, AmountUsed: 966,
		StartTime: quotaNotificationNow - 3600, EndTime: quotaNotificationNow + 30*86400,
		Status: "active", LastResetTime: quotaNotificationNow - 3600,
	}
	require.NoError(t, DB.Create(sub).Error)
	return sub
}

func TestQuotaNotificationDurableUniqueClaimAndUsageRefundStability(t *testing.T) {
	sub := setupQuotaNotificationDB(t)
	record, warning, err := claimSubscriptionQuotaNotification(sub.UserId, sub.Id, 1000, quotaNotificationNow)
	require.NoError(t, err)
	require.NotNil(t, record)
	require.NotNil(t, warning)
	assert.EqualValues(t, 34, warning.Remaining)
	require.NoError(t, FinishQuotaNotification(record.Id, record.AttemptId, true))

	// A fresh GORM session sees the durable claim, not a process-local flag.
	DB = DB.Session(&gorm.Session{NewDB: true})
	for _, used := range []int64{970, 960, 966} {
		require.NoError(t, DB.Model(sub).Update("amount_used", used).Error)
		repeated, _, err := claimSubscriptionQuotaNotification(sub.UserId, sub.Id, 1000, quotaNotificationNow)
		require.NoError(t, err)
		assert.Nil(t, repeated)
	}
	var persisted QuotaNotificationRecord
	require.NoError(t, DB.First(&persisted, record.Id).Error)
	assert.Equal(t, "sent", persisted.Status)
	assert.Equal(t, warning.CycleKey, persisted.CycleKey)

	duplicate := persisted
	duplicate.Id = 0
	duplicate.AttemptId = "different-attempt"
	assert.Error(t, DB.Create(&duplicate).Error, "the database itself must enforce cycle uniqueness")
	var count int64
	require.NoError(t, DB.Model(&QuotaNotificationRecord{}).Count(&count).Error)
	assert.EqualValues(t, 1, count)
}

func TestQuotaNotificationConcurrentClaimsHaveOneOwner(t *testing.T) {
	sub := setupQuotaNotificationDB(t)
	require.NoError(t, DB.Create(&UserSubscription{
		Id: 11, UserId: sub.UserId, PlanId: sub.PlanId, AmountTotal: 1000, AmountUsed: 900,
		StartTime: quotaNotificationNow - 60, EndTime: quotaNotificationNow + 31*86400, Status: "active",
	}).Error)
	start := make(chan struct{})
	type result struct {
		record *QuotaNotificationRecord
		err    error
	}
	results := make(chan result, 2)
	var workers sync.WaitGroup
	for _, primaryId := range []int{sub.Id, 11} {
		workers.Add(1)
		go func(primaryId int) {
			defer workers.Done()
			<-start
			record, _, err := claimSubscriptionQuotaNotification(sub.UserId, primaryId, 1000, quotaNotificationNow)
			results <- result{record, err}
		}(primaryId)
	}
	close(start)
	workers.Wait()
	close(results)
	owners := 0
	for result := range results {
		require.NoError(t, result.err)
		if result.record != nil {
			owners++
		}
	}
	assert.Equal(t, 1, owners)
}

func TestQuotaNotificationAggregateCycleAdvancesOnlyWhenQuotaIsGranted(t *testing.T) {
	sub := setupQuotaNotificationDB(t)
	daily := &UserSubscription{
		Id: 11, UserId: sub.UserId, PlanId: sub.PlanId, AmountTotal: 200, AmountUsed: 90,
		QuotaGrantMode: "daily", DailyAmount: 100, QuotaExpiryPolicy: "retain",
		StartTime: quotaNotificationNow - 86400 + 3600, EndTime: quotaNotificationNow + 2*86400, Status: "active",
	}
	require.NoError(t, DB.Create(daily).Error)
	first, _, err := claimSubscriptionQuotaNotification(sub.UserId, sub.Id, 1000, quotaNotificationNow)
	require.NoError(t, err)
	require.NotNil(t, first)
	assert.Equal(t, sub.Id, first.UserSubscriptionId, "latest replenishment is the full subscription start")

	nextGrant := quotaNotificationNow + 3600
	second, warning, err := claimSubscriptionQuotaNotification(sub.UserId, sub.Id, 1000, nextGrant)
	require.NoError(t, err)
	require.NotNil(t, second)
	assert.Equal(t, daily.Id, second.UserSubscriptionId, "an older daily plan's new grant starts a new aggregate cycle")
	assert.EqualValues(t, 144, warning.Remaining)
	require.NoError(t, DB.Model(daily).Update("amount_used", int64(200)).Error)
	require.NoError(t, DB.Model(daily).Updates(map[string]interface{}{
		"end_time": nextGrant + 1, "status": "expired",
	}).Error)
	exhausted, _, err := claimSubscriptionQuotaNotification(sub.UserId, sub.Id, 1000, nextGrant+2)
	require.NoError(t, err)
	assert.Nil(t, exhausted, "exhausting retained quota must not fall back to an unclaimed older cycle")

	require.NoError(t, DB.Model(daily).Update("amount_used", int64(190)).Error)
	refunded, _, err := claimSubscriptionQuotaNotification(sub.UserId, daily.Id, 1000, nextGrant+2)
	require.NoError(t, err)
	assert.Nil(t, refunded, "a refund must not rearm the aggregate cycle")
}

func TestQuotaNotificationSurvivesDatabaseReopen(t *testing.T) {
	sub := setupQuotaNotificationDB(t)
	var plan SubscriptionPlan
	require.NoError(t, DB.First(&plan, sub.PlanId).Error)
	path := filepath.Join(t.TempDir(), "quota-notifications.db")
	disk, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := disk.DB()
	require.NoError(t, err)
	require.NoError(t, disk.AutoMigrate(&SubscriptionPlan{}, &UserSubscription{}, &QuotaNotificationRecord{}))
	require.NoError(t, disk.Create(&plan).Error)
	require.NoError(t, disk.Create(sub).Error)
	DB = disk
	record, _, err := claimSubscriptionQuotaNotification(sub.UserId, sub.Id, 1000, quotaNotificationNow)
	require.NoError(t, err)
	require.NotNil(t, record)
	require.NoError(t, sqlDB.Close())

	reopened, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	require.NoError(t, err)
	reopenedSQL, err := reopened.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, reopenedSQL.Close()) })
	DB = reopened
	repeated, _, err := claimSubscriptionQuotaNotification(sub.UserId, sub.Id, 1000, quotaNotificationNow)
	require.NoError(t, err)
	assert.Nil(t, repeated, "even an unfinished attempt survives a new database connection")
}

func TestQuotaNotificationCyclesFollowResetsAndActualDailyGrants(t *testing.T) {
	t.Run("full reset", func(t *testing.T) {
		sub := setupQuotaNotificationDB(t)
		first, _, err := claimSubscriptionQuotaNotification(sub.UserId, sub.Id, 1000, quotaNotificationNow)
		require.NoError(t, err)
		require.NotNil(t, first)
		require.NoError(t, DB.Model(sub).Updates(map[string]interface{}{
			"last_reset_time": quotaNotificationNow, "amount_used": 970,
		}).Error)
		next, _, err := claimSubscriptionQuotaNotification(sub.UserId, sub.Id, 1000, quotaNotificationNow+1)
		require.NoError(t, err)
		require.NotNil(t, next)
		assert.NotEqual(t, first.CycleKey, next.CycleKey)
	})
	t.Run("daily grant and lifetime cap", func(t *testing.T) {
		sub := setupQuotaNotificationDB(t)
		require.NoError(t, DB.Model(sub).Updates(map[string]interface{}{
			"quota_grant_mode": "daily", "daily_amount": 100, "amount_total": 200,
			"amount_used": 90, "start_time": quotaNotificationNow,
		}).Error)
		first, warning, err := claimSubscriptionQuotaNotification(sub.UserId, sub.Id, 1000, quotaNotificationNow)
		require.NoError(t, err)
		require.NotNil(t, first)
		assert.EqualValues(t, 10, warning.Remaining)
		second, warning, err := claimSubscriptionQuotaNotification(sub.UserId, sub.Id, 1000, quotaNotificationNow+86400)
		require.NoError(t, err)
		require.NotNil(t, second)
		assert.EqualValues(t, 110, warning.Remaining)
		assert.NotEqual(t, first.CycleKey, second.CycleKey)
		capped, _, err := claimSubscriptionQuotaNotification(sub.UserId, sub.Id, 1000, quotaNotificationNow+2*86400)
		require.NoError(t, err)
		assert.Nil(t, capped, "a calendar day without newly earned quota is not a new cycle")
	})
}

func TestQuotaNotificationAggregatesOnlyCurrentlyUsableEntitlements(t *testing.T) {
	for _, test := range []struct {
		name      string
		other     UserSubscription
		suppress  bool
		remaining int64
	}{
		{"monthly balance suppresses old plan", UserSubscription{AmountTotal: 50000}, true, 0},
		{"combined balance at threshold", UserSubscription{AmountTotal: 966}, true, 0},
		{"unlimited full subscription", UserSubscription{AmountTotal: 0}, true, 0},
		{"unearned future daily grants", UserSubscription{AmountTotal: 50000, QuotaGrantMode: "daily", DailyAmount: 100}, false, 134},
		{"earned daily balance", UserSubscription{AmountTotal: 50000, QuotaGrantMode: "daily", DailyAmount: 2000}, true, 0},
		{"retained expired daily balance", UserSubscription{AmountTotal: 50000, QuotaGrantMode: "daily", DailyAmount: 2000, QuotaExpiryPolicy: "retain", EndTime: quotaNotificationNow - 1, Status: "expired"}, true, 0},
		{"expired daily forfeiture", UserSubscription{AmountTotal: 50000, QuotaGrantMode: "daily", DailyAmount: 2000, QuotaExpiryPolicy: "expire", EndTime: quotaNotificationNow - 1, Status: "expired"}, false, 34},
		{"cancelled retained quota", UserSubscription{AmountTotal: 50000, QuotaGrantMode: "daily", DailyAmount: 2000, QuotaExpiryPolicy: "retain", Status: "cancelled"}, false, 34},
		{"expired full quota", UserSubscription{AmountTotal: 50000, EndTime: quotaNotificationNow - 1, Status: "expired"}, false, 34},
		{"future subscription", UserSubscription{AmountTotal: 50000, StartTime: quotaNotificationNow + 86400}, false, 34},
		{"another user's subscription", UserSubscription{UserId: 107, AmountTotal: 50000}, false, 34},
	} {
		t.Run(test.name, func(t *testing.T) {
			sub := setupQuotaNotificationDB(t)
			other := test.other
			other.Id, other.PlanId = 11, sub.PlanId
			if other.UserId == 0 {
				other.UserId = sub.UserId
			}
			if other.Status == "" {
				other.Status = "active"
			}
			if other.StartTime == 0 {
				other.StartTime = quotaNotificationNow - 3600
			}
			if other.EndTime == 0 {
				other.EndTime = quotaNotificationNow + 30*86400
			}
			require.NoError(t, DB.Create(&other).Error)
			record, warning, err := claimSubscriptionQuotaNotification(sub.UserId, sub.Id, 1000, quotaNotificationNow)
			require.NoError(t, err)
			if test.suppress {
				assert.Nil(t, record)
				assert.Nil(t, warning)
			} else {
				require.NotNil(t, record)
				require.NotNil(t, warning)
				assert.Equal(t, test.remaining, warning.Remaining)
			}
		})
	}
}

func TestQuotaNotificationDueResetIsAppliedBeforeWarning(t *testing.T) {
	sub := setupQuotaNotificationDB(t)
	require.NoError(t, DB.Model(&SubscriptionPlan{}).Where("id = ?", sub.PlanId).Updates(map[string]interface{}{
		"quota_reset_period": SubscriptionResetCustom, "quota_reset_custom_seconds": 3600,
	}).Error)
	InvalidateSubscriptionPlanCache(sub.PlanId)
	require.NoError(t, DB.Model(sub).Update("next_reset_time", quotaNotificationNow).Error)
	record, warning, err := claimSubscriptionQuotaNotification(sub.UserId, sub.Id, 1000, quotaNotificationNow)
	require.NoError(t, err)
	assert.Nil(t, record)
	assert.Nil(t, warning, "the reset replenishes quota to the threshold")
	var current UserSubscription
	require.NoError(t, DB.First(&current, sub.Id).Error)
	assert.Zero(t, current.AmountUsed)
	assert.Equal(t, quotaNotificationNow, current.LastResetTime)
}

func TestQuotaNotificationExplicitResetRearmsAtomicallyWithoutTimeChange(t *testing.T) {
	sub := setupQuotaNotificationDB(t)
	first, _, err := claimSubscriptionQuotaNotification(sub.UserId, sub.Id, 1000, quotaNotificationNow)
	require.NoError(t, err)
	require.NotNil(t, first)
	require.NoError(t, FinishQuotaNotification(first.Id, first.AttemptId, true))

	resetErr := errors.New("reset rolled back")
	err = DB.Transaction(func(tx *gorm.DB) error {
		require.NoError(t, ResetSubscriptionQuotaNotificationCycleTx(tx, sub.UserId, sub.Id))
		return resetErr
	})
	require.ErrorIs(t, err, resetErr)
	repeated, _, err := claimSubscriptionQuotaNotification(sub.UserId, sub.Id, 1000, quotaNotificationNow)
	require.NoError(t, err)
	assert.Nil(t, repeated, "a rolled-back reset must not rearm delivery")

	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error {
		var current UserSubscription
		if err := lockForUpdate(tx).First(&current, sub.Id).Error; err != nil {
			return err
		}
		if err := tx.Model(&current).Update("amount_used", int64(0)).Error; err != nil {
			return err
		}
		return ResetSubscriptionQuotaNotificationCycleTx(tx, current.UserId, current.Id)
	}))
	// A later request spends the new quota, while the administrative reset kept
	// the scheduled reset time unchanged.
	require.NoError(t, DB.Model(sub).Update("amount_used", int64(970)).Error)
	next, _, err := claimSubscriptionQuotaNotification(sub.UserId, sub.Id, 1000, quotaNotificationNow)
	require.NoError(t, err)
	require.NotNil(t, next)
	assert.NotEqual(t, first.AttemptId, next.AttemptId)
	require.Error(t, FinishQuotaNotification(first.Id, first.AttemptId, true),
		"an old attempt cannot finalize a new claim, even if SQLite reuses its row id")
	var current QuotaNotificationRecord
	require.NoError(t, DB.First(&current, next.Id).Error)
	assert.Equal(t, "claimed", current.Status)
	require.NoError(t, FinishQuotaNotification(next.Id, next.AttemptId, true))
}

func TestQuotaNotificationExplicitResetRearmsAnotherAggregateCycleOwner(t *testing.T) {
	sub := setupQuotaNotificationDB(t)
	require.NoError(t, DB.Create(&UserSubscription{
		Id: 11, UserId: sub.UserId, PlanId: sub.PlanId, AmountTotal: 1000, AmountUsed: 900,
		StartTime: quotaNotificationNow - 60, EndTime: quotaNotificationNow + 31*86400, Status: "active",
	}).Error)
	first, _, err := claimSubscriptionQuotaNotification(sub.UserId, sub.Id, 1000, quotaNotificationNow)
	require.NoError(t, err)
	require.NotNil(t, first)
	require.Equal(t, 11, first.UserSubscriptionId)
	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error {
		var current UserSubscription
		if err := lockForUpdate(tx).First(&current, sub.Id).Error; err != nil {
			return err
		}
		return ResetSubscriptionQuotaNotificationCycleTx(tx, current.UserId, current.Id)
	}))
	next, _, err := claimSubscriptionQuotaNotification(sub.UserId, 11, 1000, quotaNotificationNow)
	require.NoError(t, err)
	require.NotNil(t, next)
	assert.NotEqual(t, first.AttemptId, next.AttemptId)
}
