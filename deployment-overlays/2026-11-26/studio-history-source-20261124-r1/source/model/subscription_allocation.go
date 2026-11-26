package model

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// SubscriptionChargeAllocation is retained with its idempotent request root.
// Zero-amount rows remain when a resize releases a source. Refund preserves the
// final amounts for audit; root.Status determines whether they still apply.
type SubscriptionChargeAllocation struct {
	Id                 int    `json:"id" gorm:"primaryKey"`
	RequestId          string `json:"request_id" gorm:"type:varchar(64);not null;uniqueIndex:idx_subscription_charge_source,priority:1"`
	UserId             int    `json:"user_id" gorm:"not null;index"`
	UserSubscriptionId int    `json:"user_subscription_id" gorm:"not null;uniqueIndex:idx_subscription_charge_source,priority:2"`
	Amount             int64  `json:"amount" gorm:"type:bigint;not null"`
	// CycleAmount is the part of Amount charged in LastResetTime's cycle.
	// The remainder belongs to closed cycles and must not refund current usage.
	CycleAmount   int64 `json:"cycle_amount" gorm:"type:bigint;not null"`
	LastResetTime int64 `json:"last_reset_time" gorm:"type:bigint;not null"` // -1: retired by a manual reset
	CreatedAt     int64 `json:"created_at" gorm:"type:bigint;not null"`
	UpdatedAt     int64 `json:"updated_at" gorm:"type:bigint;not null"`
}

func resizeSubscriptionCharge(requestID string, userID int, amount int64, allowWallet, settling, creating, refunding bool) (*SubscriptionPreConsumeResult, error) {
	if strings.TrimSpace(requestID) == "" || len(requestID) > 64 || userID <= 0 || amount < 0 || amount > common.MaxWalletQuota {
		return nil, errors.New("invalid subscription reservation")
	}
	now := GetDBTimestamp()
	var result *SubscriptionPreConsumeResult
	var walletDelta int64
	err := DB.Transaction(func(tx *gorm.DB) error {
		// Match wallet operations: user first, then request and ordered sources.
		var user User
		if err := lockForUpdate(tx).Select("id", "quota", "setting").First(&user, userID).Error; err != nil {
			return err
		}
		var root SubscriptionPreConsumeRecord
		err := lockForUpdate(tx).Where("request_id = ?", requestID).First(&root).Error
		if errors.Is(err, gorm.ErrRecordNotFound) && creating {
			root = SubscriptionPreConsumeRecord{RequestId: requestID, UserId: userID, Status: "consumed"}
		} else if err != nil {
			return err
		}
		if root.UserId != userID {
			return errors.New("subscription pre-consume request owner conflict")
		}
		if root.Status == "refunded" && refunding {
			result = &SubscriptionPreConsumeResult{}
			return nil
		}
		if root.Status != "consumed" {
			return errors.New("subscription pre-consume already refunded")
		}
		if root.PreConsumed < 0 || root.PreConsumed > common.MaxWalletQuota {
			return errors.New("invalid stored subscription reservation")
		}
		var subs []UserSubscription
		if err := lockForUpdate(tx).Where("user_id = ?", userID).
			Order("end_time asc, id asc").Find(&subs).Error; err != nil {
			return err
		}
		byID := make(map[int]*UserSubscription, len(subs))
		for i := range subs {
			sub := &subs[i]
			byID[sub.Id] = sub
			if sub.AmountUsed < 0 || sub.AmountUsed > common.MaxWalletQuota ||
				sub.AmountTotal < 0 || sub.AmountTotal > common.MaxWalletQuota ||
				sub.DailyAmount < 0 || sub.DailyAmount > common.MaxWalletQuota {
				return errors.New("invalid stored subscription balance")
			}
		}
		var allocations []SubscriptionChargeAllocation
		if err := lockForUpdate(tx).Where("request_id = ?", requestID).
			Order("user_subscription_id asc").Find(&allocations).Error; err != nil {
			return err
		}
		// An old root has one implicit allocation. Materialize without charging
		// it again. A later known reset makes the legacy hold historical.
		if len(allocations) == 0 && root.Id != 0 && root.PreConsumed > 0 {
			allocation := SubscriptionChargeAllocation{RequestId: requestID, UserId: userID,
				UserSubscriptionId: root.UserSubscriptionId, Amount: root.PreConsumed,
				CreatedAt: root.CreatedAt, UpdatedAt: now}
			if root.UserSubscriptionId != 0 {
				sub := byID[root.UserSubscriptionId]
				if sub == nil {
					return gorm.ErrRecordNotFound
				}
				allocation.LastResetTime = sub.LastResetTime
				if root.UpdatedAt >= sub.LastResetTime {
					allocation.CycleAmount = allocation.Amount
				}
			}
			allocations = append(allocations, allocation)
		}
		old := make(map[int]SubscriptionChargeAllocation, len(allocations))
		var heldTotal int64
		for _, allocation := range allocations {
			if allocation.UserId != userID || allocation.Amount < 0 || allocation.Amount > common.MaxWalletQuota-heldTotal ||
				allocation.CycleAmount < 0 || allocation.CycleAmount > allocation.Amount {
				return errors.New("invalid subscription charge allocations")
			}
			if allocation.UserSubscriptionId != 0 && byID[allocation.UserSubscriptionId] == nil {
				return gorm.ErrRecordNotFound
			}
			heldTotal += allocation.Amount
			old[allocation.UserSubscriptionId] = allocation
		}
		if heldTotal != root.PreConsumed {
			return errors.New("subscription charge allocations do not match root")
		}
		oldWallet := old[0].Amount
		var wallet WalletPreConsumeRecord
		walletErr := lockForUpdate(tx).Where("request_id = ?", requestID).First(&wallet).Error
		if walletErr != nil && !errors.Is(walletErr, gorm.ErrRecordNotFound) {
			return walletErr
		}
		if walletErr == nil && (wallet.UserId != userID || root.Id == 0) {
			return errors.New("wallet pre-consume request conflict")
		}
		if walletErr == nil {
			charged := wallet.Quota
			if wallet.Status == walletPreConsumeSettled {
				charged = wallet.ActualQuota
			} else if wallet.Status == walletPreConsumeRefunded {
				charged = 0
			} else if wallet.Status != walletPreConsumePending {
				return errors.New("invalid wallet pre-consume status")
			}
			if charged != oldWallet {
				return errors.New("wallet allocation does not match wallet charge")
			}
		}
		if creating && root.Id != 0 {
			amount = root.PreConsumed
		}
		preserve := root.Id != 0 && creating
		allowWallet = allowWallet && common.NormalizeBillingPreference(user.GetSetting().BillingPreference) != "subscription_only"
		for _, sub := range subs {
			if sub.Status == "active" && sub.StartTime <= now && sub.EndTime > now && !sub.AllowWalletOverflow {
				allowWallet = false
			}
		}
		next := make(map[int]int64, len(subs)+1)
		nextCycle := make(map[int]int64, len(subs))
		baseUsed := make(map[int]int64, len(subs))
		remaining := amount
		for i := range subs {
			sub := &subs[i]
			previous := old[sub.Id]
			if !preserve && !refunding && subscriptionIsTimeActiveOrRetained(sub, now) && !isDailySubscription(sub) {
				plan, err := getSubscriptionPlanByIdTx(tx, sub.PlanId)
				if err != nil {
					return err
				}
				if err := maybeResetUserSubscriptionWithPlanTx(tx, sub, plan, now); err != nil {
					return err
				}
			}
			sameCycle := previous.LastResetTime == sub.LastResetTime
			currentHold := int64(0)
			if sameCycle {
				currentHold = previous.CycleAmount
			}
			historical := previous.Amount - currentHold
			used := sub.AmountUsed
			used = max(int64(0), used-currentHold)
			baseUsed[sub.Id] = used
			if preserve {
				next[sub.Id] = previous.Amount
				nextCycle[sub.Id] = currentHold
				remaining -= previous.Amount
				continue
			}
			capacity := previous.Amount
			// An authorized request may finish after expiry using the quota
			// earned before expiry, but cannot reserve new funding or grow a
			// cancelled source. subscriptionGrantedAmount caps daily grants.
			canSettleExpired := settling && previous.Amount > 0 && sub.StartTime <= now &&
				(sub.Status == "active" || sub.Status == "expired") && sub.EndTime > 0 && sub.EndTime <= now
			if !refunding && (subscriptionIsTimeActiveOrRetained(sub, now) || canSettleExpired) {
				total := subscriptionGrantedAmount(sub, now)
				if !isDailySubscription(sub) && total == 0 {
					total = common.MaxWalletQuota
				}
				capacity = historical + min(common.MaxWalletQuota-historical, max(currentHold, max(int64(0), total-used)))
			}
			if !refunding {
				next[sub.Id] = min(remaining, capacity)
				nextCycle[sub.Id] = max(int64(0), next[sub.Id]-historical)
				remaining -= next[sub.Id]
			}
		}
		if !refunding {
			if preserve {
				next[0] = oldWallet
			} else if allowWallet || remaining <= oldWallet {
				next[0] = remaining
			} else {
				return fmt.Errorf("%w, need=%d", ErrSubscriptionFundingInsufficient, amount)
			}
			if remaining != next[0] {
				return ErrSubscriptionFundingInsufficient
			}
		}
		walletDelta = next[0] - oldWallet
		quota := int64(user.Quota)
		if (walletDelta > 0 && quota < -common.MaxWalletQuota+walletDelta) ||
			(walletDelta < 0 && quota > common.MaxWalletQuota+walletDelta) {
			return ErrWalletQuotaLimitExceeded
		}
		if walletDelta > 0 && !settling && quota < walletDelta {
			return fmt.Errorf("%w: wallet quota insufficient", ErrSubscriptionFundingInsufficient)
		}
		if walletDelta != 0 {
			if err := tx.Model(&User{}).Where("id = ?", userID).
				Update("quota", gorm.Expr("quota - ?", walletDelta)).Error; err != nil {
				return err
			}
		}
		for i := range subs {
			sub := &subs[i]
			used := baseUsed[sub.Id] + nextCycle[sub.Id]
			if used < 0 || used > common.MaxWalletQuota {
				return errors.New("subscription used overflow")
			}
			if used != sub.AmountUsed {
				sub.AmountUsed = used
				if err := tx.Save(sub).Error; err != nil {
					return err
				}
			}
		}
		if wallet.Id != 0 || next[0] > 0 || oldWallet > 0 {
			if wallet.Id == 0 {
				wallet = WalletPreConsumeRecord{RequestId: requestID, UserId: userID, CreatedAt: now}
			}
			wallet.UpdatedAt = now
			if refunding {
				wallet.Quota = oldWallet
				wallet.Status = walletPreConsumeRefunded
				wallet.ActualQuota = 0
			} else {
				wasSettled := wallet.Status == walletPreConsumeSettled || (errors.Is(walletErr, gorm.ErrRecordNotFound) && oldWallet > 0)
				wallet.Quota, wallet.ActualQuota = next[0], 0
				wallet.Status = walletPreConsumePending
				if settling || wasSettled {
					wallet.Status = walletPreConsumeSettled
					wallet.ActualQuota = next[0]
				} else if next[0] == 0 {
					wallet.Status = walletPreConsumeRefunded
				}
			}
			if err := tx.Save(&wallet).Error; err != nil {
				return err
			}
		}
		final := make([]SubscriptionChargeAllocation, 0, len(next))
		// Persist in subscription order, then wallet; do not delete ledgers.
		sources := make([]int, 0, len(subs)+1)
		for _, sub := range subs {
			sources = append(sources, sub.Id)
		}
		sources = append(sources, 0)
		for _, source := range sources {
			allocation, existed := old[source]
			if !existed && next[source] == 0 {
				continue
			}
			if !existed {
				allocation = SubscriptionChargeAllocation{RequestId: requestID, UserId: userID,
					UserSubscriptionId: source, CreatedAt: now}
			}
			if !refunding {
				allocation.Amount = next[source]
				allocation.CycleAmount = nextCycle[source]
			}
			if source != 0 && !refunding {
				allocation.LastResetTime = byID[source].LastResetTime
			}
			allocation.UpdatedAt = now
			if err := tx.Save(&allocation).Error; err != nil {
				return err
			}
			if allocation.Amount > 0 {
				final = append(final, allocation)
			}
		}
		if refunding {
			root.Status = "refunded"
		} else {
			root.PreConsumed, root.UserSubscriptionId = amount, 0
			for _, allocation := range final {
				if allocation.UserSubscriptionId != 0 {
					root.UserSubscriptionId = allocation.UserSubscriptionId
					break
				}
			}
		}
		if err := tx.Save(&root).Error; err != nil {
			return err
		}
		result, err = subscriptionChargeResult(&root, final, byID, now)
		return err
	})
	if err != nil {
		return nil, err
	}
	syncWalletQuotaCache(userID, -walletDelta)
	return result, nil
}

func subscriptionChargeResult(root *SubscriptionPreConsumeRecord, allocations []SubscriptionChargeAllocation, subs map[int]*UserSubscription, now int64) (*SubscriptionPreConsumeResult, error) {
	result := &SubscriptionPreConsumeResult{UserSubscriptionId: root.UserSubscriptionId,
		PreConsumed: root.PreConsumed, Allocations: allocations}
	for _, allocation := range allocations {
		if allocation.UserSubscriptionId == 0 {
			result.WalletConsumed = allocation.Amount
			continue
		}
		sub := subs[allocation.UserSubscriptionId]
		total := subscriptionGrantedAmount(sub, now)
		before := sub.AmountUsed
		if allocation.LastResetTime == sub.LastResetTime {
			before = max(int64(0), before-allocation.CycleAmount)
		}
		if total > math.MaxInt64-result.AmountTotal || before > math.MaxInt64-result.AmountUsedBefore ||
			sub.AmountUsed > math.MaxInt64-result.AmountUsedAfter {
			return nil, errors.New("aggregate subscription balance overflow")
		}
		result.AmountTotal += total
		result.AmountUsedBefore += before
		result.AmountUsedAfter += sub.AmountUsed
	}
	return result, nil
}
