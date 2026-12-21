package service

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupSubscriptionQuotaNotify(t *testing.T) *relaycommon.RelayInfo {
	t.Helper()
	oldDB, oldRedis := model.DB, common.RedisEnabled
	oldEnabled := common.QuotaRemindEnabled
	oldCount, oldDuration := constant.NotifyLimitCount, constant.NotificationLimitDurationMinute
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.SubscriptionPlan{}, &model.UserSubscription{}, &model.QuotaNotificationRecord{}, &model.SystemTask{}))
	model.DB, common.RedisEnabled = db, false
	common.QuotaRemindEnabled = true
	constant.NotifyLimitCount, constant.NotificationLimitDurationMinute = 10, 60
	info := &relaycommon.RelayInfo{
		UserId: 106, SubscriptionId: 9, UserEmail: "fixture@example.invalid",
		UserSetting: dto.UserSetting{QuotaWarningThreshold: 1000},
		// Deliberately wrong snapshots: warning decisions must use the database.
		SubscriptionAmountTotal: 50000, SubscriptionAmountUsedAfterPreConsume: 0,
	}
	resetSubscriptionQuotaNotifyLimit(t, info.UserId, dto.NotifyTypeQuotaExceed)
	t.Cleanup(func() {
		model.InvalidateSubscriptionPlanCache(82001)
		model.DB, common.RedisEnabled = oldDB, oldRedis
		common.QuotaRemindEnabled = oldEnabled
		constant.NotifyLimitCount, constant.NotificationLimitDurationMinute = oldCount, oldDuration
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

func TestSubscriptionQuotaEmailSettlementEntry(t *testing.T) {
	ctx, info := setupSubscriptionRollover(t, true, "subscription_only", false)
	require.NoError(t, model.DB.AutoMigrate(&model.QuotaNotificationRecord{}))
	resetSubscriptionQuotaNotifyLimit(t, info.UserId, dto.NotifyTypeQuotaExceed)
	oldDelivery, oldEnabled, oldCount := subscriptionQuotaDelivery, common.QuotaRemindEnabled, constant.NotifyLimitCount
	t.Cleanup(func() {
		subscriptionQuotaDelivery, common.QuotaRemindEnabled, constant.NotifyLimitCount = oldDelivery, oldEnabled, oldCount
	})
	common.QuotaRemindEnabled, constant.NotifyLimitCount = true, 10
	info.UserSetting.Language = "en"
	info.UserSetting.NotificationEmail = "notification@example.invalid"
	info.UserSetting.QuotaWarningThreshold = 200
	var emails []dto.Notify
	subscriptionQuotaDelivery.enqueue = func(job func()) { job() }
	subscriptionQuotaDelivery.sendEmail = func(recipient string, data dto.Notify) error {
		assert.Equal(t, info.UserSetting.NotificationEmail, recipient)
		emails = append(emails, data)
		return nil
	}
	charge := func(amount int) {
		t.Helper()
		info.Billing, info.RequestId = nil, common.GetUUID()
		require.Nil(t, PreConsumeBilling(ctx, amount, info))
		require.NoError(t, SettleBilling(ctx, info, amount))
		require.Equal(t, BillingSourceSubscription, info.BillingSource)
	}

	// The first plan has 20 left and the next has 200. Exhausting the
	// primary must not warn when the aggregate is exactly at the threshold.
	charge(20)
	assert.Empty(t, emails)
	common.QuotaRemindEnabled = false
	charge(1)
	common.QuotaRemindEnabled = true
	info.UserSetting.QuotaWarningEnabled = common.GetPointer(false)
	charge(1)
	assert.Empty(t, emails)
	var count int64
	require.NoError(t, model.DB.Model(&model.QuotaNotificationRecord{}).Count(&count).Error)
	require.Zero(t, count)

	info.UserSetting.QuotaWarningEnabled = common.GetPointer(true)
	charge(1)
	charge(1)
	require.Len(t, emails, 1)
	assert.Equal(t, "Your subscription quota is running low", emails[0].Title)
	assert.Contains(t, emails[0].Content, logger.FormatQuota(197))
	assert.Contains(t, emails[0].Content, PaymentReturnURL("/wallet"))
	var records []model.QuotaNotificationRecord
	require.NoError(t, model.DB.Find(&records).Error)
	require.Len(t, records, 1)
	assert.Equal(t, "sent", records[0].Status)
	assert.Equal(t, 620202, records[0].UserSubscriptionId)
}

func TestSubscriptionQuotaEmailRefreshesLocalizedBalanceOnClaim(t *testing.T) {
	info := setupSubscriptionQuotaNotify(t)
	info.UserSetting.Language = "zh-TW"
	info.UserSetting.QuotaWarningThreshold = 34.5
	// Simulate another charge between the first balance read and the claim.
	changed := false
	require.NoError(t, model.DB.Callback().Query().After("gorm:query").Register("test_change_remaining", func(tx *gorm.DB) {
		if !changed && tx.Statement.Table == "user_subscriptions" {
			changed = true
			tx.AddError(tx.Session(&gorm.Session{NewDB: true}).Model(&model.UserSubscription{}).
				Where("id = ?", info.SubscriptionId).Update("amount_used", 967).Error)
		}
	}))
	var email dto.Notify
	require.NoError(t, sendSubscriptionQuotaNotify(info, func(_ string, data dto.Notify) error {
		email = data
		return nil
	}))
	assert.Equal(t, "您的訂閱額度即將用盡", email.Title)
	require.Len(t, email.Values, 4)
	assert.Equal(t, logger.FormatQuota(33), email.Values[1])
	assert.Contains(t, email.Content, logger.FormatQuota(33))
	assert.NotContains(t, email.Content, logger.FormatQuota(34))
}

func TestSubscriptionQuotaWebhookUsesAggregateDropWithoutEmailClaim(t *testing.T) {
	info := setupSubscriptionQuotaNotify(t)
	info.UserSetting.NotifyType = dto.NotifyTypeWebhook
	info.UserSetting.WebhookUrl = "https://fixture.invalid/quota"
	info.UserSetting.Language = "en"
	info.UserSetting.QuotaWarningThreshold = 0
	oldClient, oldWorker, oldThreshold := httpClient, system_setting.WorkerUrl, common.QuotaRemindThreshold
	fetch := system_setting.GetFetchSetting()
	oldProtection := fetch.EnableSSRFProtection
	t.Cleanup(func() {
		httpClient, system_setting.WorkerUrl, common.QuotaRemindThreshold = oldClient, oldWorker, oldThreshold
		fetch.EnableSSRFProtection = oldProtection
	})
	system_setting.WorkerUrl, common.QuotaRemindThreshold = "", 40
	fetch.EnableSSRFProtection = false
	var payloads []WebhookPayload
	httpClient = &http.Client{Transport: smsRoundTripper(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		var payload WebhookPayload
		require.NoError(t, common.DecodeJson(r.Body, &payload))
		payloads = append(payloads, payload)
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
	})}
	// The database has 34 remaining. A net cost of 5 started below the line.
	info.SubscriptionPreConsumed, info.SubscriptionPostDelta = 7, -2
	require.NoError(t, sendSubscriptionQuotaNotify(info, nil))
	assert.Empty(t, payloads)
	info.SubscriptionPostDelta = -1
	require.NoError(t, sendSubscriptionQuotaNotify(info, nil))
	require.Len(t, payloads, 1)
	assert.Equal(t, "Your subscription quota is running low", payloads[0].Title)
	assert.Contains(t, payloads[0].Content, logger.FormatQuota(34))
	var count int64
	require.NoError(t, model.DB.Model(&model.QuotaNotificationRecord{}).Count(&count).Error)
	assert.Zero(t, count)
}

func resetSubscriptionQuotaNotifyLimit(t *testing.T, userId int, notifyType string) {
	t.Helper()
	key := fmt.Sprintf("%d:%s", userId, notifyType)
	previous, existed := notifyLimitStore.LoadAndDelete(key)
	t.Cleanup(func() {
		if existed {
			notifyLimitStore.Store(key, previous)
		} else {
			notifyLimitStore.Delete(key)
		}
	})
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
				for range constant.NotifyLimitCount {
					allowed, err := CheckNotificationLimit(info.UserId, dto.NotifyTypeQuotaExceed)
					require.NoError(t, err)
					require.True(t, allowed)
				}
			}
			sends := 0
			send := func(_ string, _ dto.Notify) error { sends++; return nil }
			err := sendSubscriptionQuotaNotify(info, send)
			if refusal == "rate limit" {
				require.ErrorContains(t, err, "notification limit exceeded")
			} else {
				require.NoError(t, err)
			}
			var count int64
			require.NoError(t, model.DB.Model(&model.QuotaNotificationRecord{}).Count(&count).Error)
			assert.Zero(t, count)
			assert.Zero(t, sends)
			info.UserSetting.NotificationEmail = "notification@example.invalid"
			resetSubscriptionQuotaNotifyLimit(t, info.UserId, dto.NotifyTypeQuotaExceed)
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
	err = notifyUser(info.UserId, info.UserEmail, info.UserSetting, dto.Notify{Type: dto.NotifyTypeQuotaExceed}, &emailNotificationDelivery{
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
	resetSubscriptionQuotaNotifyLimit(t, info.UserId, dto.NotifyTypeChannelUpdate)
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
