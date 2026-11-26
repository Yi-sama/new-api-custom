package model

import (
	"errors"
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"gorm.io/gorm"
)

type topUpInvitationReward struct {
	inviterID int
	quota     int
}

// Paid settlement callers hold the order lock and only enter on pending orders.
// Keep grants and redemption codes on creditTopUpQuota, without a rebate.
func creditPaidTopUpQuota(tx *gorm.DB, topUp *TopUp, creditedQuota int, updates map[string]interface{}) error {
	if err := creditTopUpQuota(tx, topUp.UserId, creditedQuota, updates); err != nil {
		return err
	}
	topUp.invitationReward = nil
	reward := creditedQuota / 10
	if reward == 0 || !(topUp.Money > 0) ||
		topUp.PaymentProvider == PaymentProviderBalance || topUp.PaymentMethod == PaymentMethodBalance {
		return nil
	}

	var invitee User
	if err := tx.Select("inviter_id").First(&invitee, topUp.UserId).Error; err != nil {
		return err
	}
	if invitee.InviterId <= 0 || invitee.InviterId == topUp.UserId {
		return nil
	}

	var inviter User
	err := lockForUpdate(tx).Select("id", "status", "aff_quota", "aff_history").
		First(&inviter, invitee.InviterId).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if inviter.Status != common.UserStatusEnabled {
		return nil
	}
	if inviter.AffQuota > common.MaxWalletQuota-reward || inviter.AffHistoryQuota > common.MaxWalletQuota-reward {
		return ErrWalletQuotaLimitExceeded
	}
	if err := tx.Model(&User{}).Where("id = ?", inviter.Id).Updates(map[string]interface{}{
		"aff_quota":   gorm.Expr("aff_quota + ?", reward),
		"aff_history": gorm.Expr("aff_history + ?", reward),
	}).Error; err != nil {
		return err
	}
	topUp.invitationReward = &topUpInvitationReward{inviterID: inviter.Id, quota: reward}
	return nil
}

func (topUp *TopUp) recordInvitationReward() {
	if topUp.invitationReward == nil {
		return
	}
	reward := topUp.invitationReward
	RecordLog(reward.inviterID, LogTypeSystem,
		fmt.Sprintf("Top-up invitation reward (10%%): %s, order %s",
			logger.LogQuota(reward.quota), topUp.TradeNo))
}
