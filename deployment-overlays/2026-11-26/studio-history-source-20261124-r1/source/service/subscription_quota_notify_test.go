package service

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupSubscriptionQuotaNotify(t *testing.T) *relaycommon.RelayInfo {
	t.Helper()
	oldDB, oldRedis := model.DB, common.RedisEnabled
	oldCount, oldDuration := constant.NotifyLimitCount, constant.NotificationLimitDurationMinute
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.SubscriptionPlan{}, &model.UserSubscription{}, &model.QuotaNotificationRecord{}))
	model.DB, common.RedisEnabled = db, false
	constant.NotifyLimitCount, constant.NotificationLimitDurationMinute = 10, 60
	info := &relaycommon.RelayInfo{
		UserId: 106, SubscriptionId: 9, UserEmail: "fixture@example.invalid",
		UserSetting: dto.UserSetting{QuotaWarningThreshold: 1000},
		// Deliberately wrong snapshots: warning decisions must use the database.
		SubscriptionAmountTotal: 50000, SubscriptionAmountUsedAfterPreConsume: 0,
	}
	resetSubscriptionQuotaNotifyLimit(t, info.UserId, false)
	t.Cleanup(func() {
		model.DB, common.RedisEnabled = oldDB, oldRedis
		constant.NotifyLimitCount, constant.NotificationLimitDurationMinute = oldCount, oldDuration
		model.InvalidateSubscriptionPlanCache(82001)
		require.NoError(t, sqlDB.Close())
	})
	model.InvalidateSubscriptionPlanCache(82001)
	now := model.GetDBTimestamp()
	require.NoError(t, db.Create(&model.SubscriptionPlan{
		Id: 82001, Title: "Subscription email fixture", DurationUnit: "day",
		DurationValue: 30, QuotaResetPeriod: "never",
	}).Error)
	require.NoError(t, db.Create(&model.UserSubscription{
		Id: 9, UserId: info.UserId, PlanId: 82001, AmountTotal: 1000, AmountUsed: 966,
		StartTime: now - 3600, EndTime: now + 30*86400, Status: "active",
	}).Error)
	return info
}

func resetSubscriptionQuotaNotifyLimit(t *testing.T, userId int, blocked bool) {
	t.Helper()
	// Cover either side of an hour boundary without waiting or using SMTP.
	now := time.Now()
	for _, offset := range []time.Duration{-time.Hour, 0, time.Hour} {
		key := fmt.Sprintf("%d:%s:%s", userId, dto.NotifyTypeQuotaExceed, now.Add(offset).Format("2006010215"))
		previous, existed := notifyLimitStore.Load(key)
		t.Cleanup(func() {
			if existed {
				notifyLimitStore.Store(key, previous)
			} else {
				notifyLimitStore.Delete(key)
			}
		})
		if blocked {
			notifyLimitStore.Store(key, limitCount{Count: constant.NotifyLimitCount, Timestamp: now})
		} else {
			notifyLimitStore.Delete(key)
		}
	}
}

func TestSubscriptionQuotaEmailDeliveredOnceAndRetainsAmbiguousAttempt(t *testing.T) {
	for _, transportErr := range []error{nil, errors.New("SMTP acceptance unknown")} {
		name := "successful transport"
		if transportErr != nil {
			name = "ambiguous transport error"
		}
		t.Run(name, func(t *testing.T) {
			info := setupSubscriptionQuotaNotify(t)
			sends := 0
			send := func(recipient string, data dto.Notify) error {
				sends++
				assert.Equal(t, info.UserEmail, recipient)
				assert.Equal(t, dto.NotifyTypeQuotaExceed, data.Type)
				require.Len(t, data.Values, 4)
				assert.Equal(t, logger.FormatQuota(34), data.Values[1])
				return transportErr
			}
			err := sendSubscriptionQuotaNotify(info, send)
			if transportErr != nil {
				require.ErrorIs(t, err, transportErr)
			} else {
				require.NoError(t, err)
			}
			model.DB = model.DB.Session(&gorm.Session{NewDB: true})
			require.NoError(t, sendSubscriptionQuotaNotify(info, send))
			assert.Equal(t, 1, sends)
			var record model.QuotaNotificationRecord
			require.NoError(t, model.DB.First(&record).Error)
			expected := "sent"
			if transportErr != nil {
				expected = "uncertain"
			}
			assert.Equal(t, expected, record.Status)
		})
	}
}

func TestSubscriptionQuotaEmailRefusalsDoNotConsumeCycle(t *testing.T) {
	for _, refusal := range []string{"no email", "rate limit"} {
		t.Run(refusal, func(t *testing.T) {
			info := setupSubscriptionQuotaNotify(t)
			if refusal == "no email" {
				info.UserEmail = ""
			} else {
				resetSubscriptionQuotaNotifyLimit(t, info.UserId, true)
			}
			sends := 0
			send := func(_ string, _ dto.Notify) error { sends++; return nil }
			err := sendSubscriptionQuotaNotify(info, send)
			if refusal == "rate limit" {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			var count int64
			require.NoError(t, model.DB.Model(&model.QuotaNotificationRecord{}).Count(&count).Error)
			assert.Zero(t, count)
			assert.Zero(t, sends)
			info.UserSetting.NotificationEmail = "notification@example.invalid"
			resetSubscriptionQuotaNotifyLimit(t, info.UserId, false)
			require.NoError(t, sendSubscriptionQuotaNotify(info, send))
			assert.Equal(t, 1, sends)
		})
	}
}

func TestSubscriptionQuotaEmailSuppressedByAnotherUsablePlan(t *testing.T) {
	info := setupSubscriptionQuotaNotify(t)
	now := model.GetDBTimestamp()
	other := &model.UserSubscription{
		Id: 11, UserId: info.UserId, PlanId: 82001, AmountTotal: 50000,
		StartTime: now - 60, EndTime: now + 30*86400, Status: "active",
	}
	require.NoError(t, model.DB.Create(other).Error)
	sends := 0
	send := func(_ string, _ dto.Notify) error { sends++; return nil }
	require.NoError(t, sendSubscriptionQuotaNotify(info, send))
	assert.Zero(t, sends)
	var count int64
	require.NoError(t, model.DB.Model(&model.QuotaNotificationRecord{}).Count(&count).Error)
	assert.Zero(t, count)
	require.NoError(t, model.DB.Model(other).Update("amount_used", int64(49990)).Error)
	require.NoError(t, sendSubscriptionQuotaNotify(info, send))
	assert.Equal(t, 1, sends)
}

func TestSubscriptionQuotaEmailPrimaryRolloverDoesNotRearmWarning(t *testing.T) {
	info := setupSubscriptionQuotaNotify(t)
	now := model.GetDBTimestamp()
	other := &model.UserSubscription{
		Id: 11, UserId: info.UserId, PlanId: 82001, AmountTotal: 1000, AmountUsed: 400,
		StartTime: now - 60, EndTime: now + 31*86400, Status: "active",
	}
	require.NoError(t, model.DB.Create(other).Error)
	// A tail-spanning request still reports the old primary, even though its
	// allocation is now exhausted and the remaining quota belongs to sub 11.
	require.NoError(t, model.DB.Model(&model.UserSubscription{}).
		Where("id = ?", 9).Update("amount_used", int64(1000)).Error)
	sends := 0
	send := func(_ string, _ dto.Notify) error { sends++; return nil }
	require.NoError(t, sendSubscriptionQuotaNotify(info, send))
	require.Equal(t, 1, sends)

	info.SubscriptionId = 11
	require.NoError(t, model.DB.Model(other).Update("amount_used", int64(401)).Error)
	require.NoError(t, sendSubscriptionQuotaNotify(info, send))
	assert.Equal(t, 1, sends, "ordinary rollover within the same low aggregate state must not send again")
	var count int64
	require.NoError(t, model.DB.Model(&model.QuotaNotificationRecord{}).Count(&count).Error)
	assert.EqualValues(t, 1, count)
}

func TestSubscriptionQuotaEmailHookRechecksQuotaImmediatelyBeforeTransport(t *testing.T) {
	info := setupSubscriptionQuotaNotify(t)
	now := model.GetDBTimestamp()
	initial, err := model.GetSubscriptionQuotaWarning(info.UserId, info.SubscriptionId, 1000)
	require.NoError(t, err)
	require.NotNil(t, initial)
	require.NoError(t, model.DB.Create(&model.UserSubscription{
		Id: 11, UserId: info.UserId, PlanId: 82001, AmountTotal: 50000,
		StartTime: now - 60, EndTime: now + 30*86400, Status: "active",
	}).Error)
	sends := 0
	err = notifyUser(info.UserId, info.UserEmail, info.UserSetting, dto.Notify{}, &emailNotificationDelivery{
		beforeSend: func(_ *dto.Notify) (bool, error) {
			record, _, err := model.ClaimSubscriptionQuotaNotification(info.UserId, info.SubscriptionId, 1000)
			return record != nil, err
		},
		send: func(_ string, _ dto.Notify) error { sends++; return nil },
	})
	require.NoError(t, err)
	assert.Zero(t, sends)
}

func TestSubscriptionQuotaEmailClaimFailureDoesNotSend(t *testing.T) {
	info := setupSubscriptionQuotaNotify(t)
	require.NoError(t, model.DB.Migrator().DropTable(&model.QuotaNotificationRecord{}))
	sends := 0
	err := sendSubscriptionQuotaNotify(info, func(_ string, _ dto.Notify) error {
		sends++
		return nil
	})
	require.Error(t, err)
	assert.Zero(t, sends)
}

func TestSubscriptionQuotaEmailOutcomeWriteFailureDoesNotReleaseClaim(t *testing.T) {
	info := setupSubscriptionQuotaNotify(t)
	outcomeErr := errors.New("outcome update unavailable")
	require.NoError(t, model.DB.Callback().Update().Before("gorm:update").Register("test_quota_outcome_error", func(tx *gorm.DB) {
		if tx.Statement.Table == "quota_notification_records" {
			tx.AddError(outcomeErr)
		}
	}))
	sends := 0
	send := func(_ string, _ dto.Notify) error { sends++; return nil }
	err := sendSubscriptionQuotaNotify(info, send)
	require.ErrorIs(t, err, outcomeErr)
	require.NoError(t, sendSubscriptionQuotaNotify(info, send))
	assert.Equal(t, 1, sends)
	var record model.QuotaNotificationRecord
	require.NoError(t, model.DB.First(&record).Error)
	assert.Equal(t, "claimed", record.Status)
}

func TestSubscriptionQuotaEmailHookDoesNotDeduplicateOtherNotificationTypes(t *testing.T) {
	info := setupSubscriptionQuotaNotify(t)
	sends := 0
	delivery := &emailNotificationDelivery{
		send: func(_ string, _ dto.Notify) error { sends++; return nil },
	}
	for i := 0; i < 2; i++ {
		require.NoError(t, notifyUser(info.UserId, info.UserEmail, info.UserSetting,
			dto.NewNotify(dto.NotifyTypeChannelUpdate, "fixture", "fixture", nil), delivery))
	}
	assert.Equal(t, 2, sends)
	var count int64
	require.NoError(t, model.DB.Model(&model.QuotaNotificationRecord{}).Count(&count).Error)
	assert.Zero(t, count)
}
