package model

import (
	"errors"
	"fmt"
	"math"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// QuotaNotificationRecord contains no recipient or message content. A claimed
// attempt is never automatically reclaimed: a crash or SMTP error may follow
// delivery, so retrying it could duplicate an email.
type QuotaNotificationRecord struct {
	Id                 int64  `gorm:"primaryKey"`
	UserId             int    `gorm:"not null;uniqueIndex:idx_quota_notification_cycle,priority:1"`
	UserSubscriptionId int    `gorm:"not null;uniqueIndex:idx_quota_notification_cycle,priority:2"`
	CycleKey           string `gorm:"type:varchar(128);not null;uniqueIndex:idx_quota_notification_cycle,priority:3"`
	AttemptId          string `gorm:"type:varchar(32);not null"`
	Status             string `gorm:"type:varchar(16);not null"`
	CreatedAt          int64  `gorm:"type:bigint;not null"`
	FinishedAt         int64  `gorm:"type:bigint;not null;default:0"`
}

type SubscriptionQuotaWarning struct {
	UserSubscriptionId int
	Remaining          int64
	CycleKey           string
}

// GetSubscriptionQuotaWarning reads current entitlements, including earned daily
// grants and due full-quota resets. Nil means the user should not be warned.
func GetSubscriptionQuotaWarning(userId, subscriptionId int, threshold int64) (*SubscriptionQuotaWarning, error) {
	now := GetDBTimestamp()
	var warning *SubscriptionQuotaWarning
	err := DB.Transaction(func(tx *gorm.DB) error {
		var err error
		warning, err = subscriptionQuotaWarningTx(tx, userId, subscriptionId, threshold, now)
		return err
	})
	return warning, err
}

func subscriptionQuotaWarningTx(tx *gorm.DB, userId, subscriptionId int, threshold, now int64) (*SubscriptionQuotaWarning, error) {
	if userId <= 0 || subscriptionId <= 0 {
		return nil, errors.New("invalid subscription notification identity")
	}
	if threshold <= 0 {
		return nil, nil
	}
	var subs []UserSubscription
	if err := lockForUpdate(tx).Where("user_id = ? AND status IN ?", userId, []string{"active", "expired"}).
		Order("end_time asc, id asc").Find(&subs).Error; err != nil {
		return nil, err
	}
	var cycleSource *UserSubscription
	var cycleTime, cycleGranted int64
	triggerFound := false
	var remaining int64
	for i := range subs {
		sub := &subs[i]
		if sub.StartTime > now {
			continue
		}
		if sub.Id == subscriptionId {
			triggerFound = true
		}
		usable := subscriptionIsTimeActiveOrRetained(sub, now)
		if usable && !isDailySubscription(sub) {
			plan, err := getSubscriptionPlanByIdTx(tx, sub.PlanId)
			if err != nil {
				return nil, err
			}
			if err := maybeResetUserSubscriptionWithPlanTx(tx, sub, plan, now); err != nil {
				return nil, err
			}
			if sub.AmountTotal <= 0 {
				// A usable unlimited subscription makes a low-quota warning wrong.
				return nil, nil
			}
		}
		granted := subscriptionGrantedAmount(sub, now)
		replenishedAt := max(sub.StartTime, sub.LastResetTime)
		cycleGrant := int64(0)
		if isDailySubscription(sub) {
			if granted <= 0 {
				continue
			}
			cycleGrant = granted
			// The final partial installment counts once, but calendar days
			// after the lifetime cap are not new quota cycles.
			replenishedAt = max(replenishedAt, sub.StartTime+(granted-1)/sub.DailyAmount*86400)
		}
		// Keep exhausted/expired sources in the cycle identity, not the usable
		// balance. Spending their last unit must not select an older cycle.
		if cycleSource == nil || replenishedAt > cycleTime ||
			(replenishedAt == cycleTime && sub.Id > cycleSource.Id) {
			cycleSource, cycleTime, cycleGranted = sub, replenishedAt, cycleGrant
		}
		if !usable {
			continue
		}
		available := max(int64(0), granted-max(int64(0), sub.AmountUsed))
		if available > math.MaxInt64-remaining {
			remaining = math.MaxInt64
		} else {
			remaining += available
		}
	}
	if !triggerFound || cycleSource == nil || remaining >= threshold {
		return nil, nil
	}
	return &SubscriptionQuotaWarning{
		UserSubscriptionId: cycleSource.Id,
		Remaining:          remaining,
		CycleKey:           fmt.Sprintf("%d:%d", cycleTime, cycleGranted),
	}, nil
}

// ClaimSubscriptionQuotaNotification rechecks current quota under the same
// transaction as the durable unique claim. A nil record must not be sent.
func ClaimSubscriptionQuotaNotification(userId, subscriptionId int, threshold int64) (*QuotaNotificationRecord, *SubscriptionQuotaWarning, error) {
	return claimSubscriptionQuotaNotification(userId, subscriptionId, threshold, GetDBTimestamp())
}

func claimSubscriptionQuotaNotification(userId, subscriptionId int, threshold, now int64) (*QuotaNotificationRecord, *SubscriptionQuotaWarning, error) {
	var claimed *QuotaNotificationRecord
	var warning *SubscriptionQuotaWarning
	err := DB.Transaction(func(tx *gorm.DB) error {
		var err error
		warning, err = subscriptionQuotaWarningTx(tx, userId, subscriptionId, threshold, now)
		if err != nil || warning == nil {
			return err
		}
		record := QuotaNotificationRecord{
			UserId: userId, UserSubscriptionId: warning.UserSubscriptionId, CycleKey: warning.CycleKey,
			AttemptId: common.GetUUID(), Status: "claimed", CreatedAt: now,
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&record).Error; err != nil {
			return err
		}
		var owner QuotaNotificationRecord
		if err := lockForUpdate(tx).Where("user_id = ? AND user_subscription_id = ? AND cycle_key = ?",
			userId, warning.UserSubscriptionId, warning.CycleKey).First(&owner).Error; err != nil {
			return err
		}
		// Do not trust RowsAffected: MySQL's found-rows setting can report an
		// existing no-op upsert as affected. Only our random attempt owns delivery.
		if owner.AttemptId == record.AttemptId {
			claimed = &owner
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return claimed, warning, nil
}

// ResetSubscriptionQuotaNotificationCycleTx starts a fresh warning cycle for an
// explicit administrative reset, including resets that keep LastResetTime.
// Aggregate warnings may be anchored to another subscription, so an explicit
// reset rearms the user's warning. Call with the subscription locked in the
// quota-reset transaction, never from consumption/refunds. Scheduled resets and
// daily grants need no hook.
func ResetSubscriptionQuotaNotificationCycleTx(tx *gorm.DB, userId, subscriptionId int) error {
	if tx == nil || userId <= 0 || subscriptionId <= 0 {
		return errors.New("invalid subscription notification reset")
	}
	return tx.Where("user_id = ?", userId).
		Delete(&QuotaNotificationRecord{}).Error
}

// FinishQuotaNotification records transport outcome without releasing the claim.
// "sent" means the transport accepted it, not confirmed inbox delivery.
// The attempt identity also fences older sends across resets and row-id reuse.
func FinishQuotaNotification(recordId int64, attemptId string, sent bool) error {
	if recordId <= 0 || attemptId == "" {
		return errors.New("invalid subscription notification attempt")
	}
	status := "uncertain"
	if sent {
		status = "sent"
	}
	result := DB.Model(&QuotaNotificationRecord{}).
		Where("id = ? AND attempt_id = ? AND status = ?", recordId, attemptId, "claimed").
		Updates(map[string]interface{}{"status": status, "finished_at": GetDBTimestamp()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("subscription notification claim not found or already finished")
	}
	return nil
}
