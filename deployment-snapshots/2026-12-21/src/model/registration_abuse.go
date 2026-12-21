package model

import (
	"context"
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

func EnforceRegistrationAbuseCallIP(ctx context.Context, userID int, rawIP string) (bool, error) {
	ip, watched := common.RegistrationAbuseWatchedIP(rawIP)
	if !watched || common.RegistrationAbuseProtectedUser(userID) {
		return false, nil
	}
	var disabled bool
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// SQLite cannot upgrade concurrent read snapshots to writers. Acquire
		// its writer lock before reading, without changing the auth version.
		if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
			if err := tx.Model(&User{}).Where("id = ?", userID).
				UpdateColumn("auth_version", gorm.Expr("auth_version")).Error; err != nil {
				return err
			}
		}
		var current User
		if err := lockForUpdate(tx).First(&current, userID).Error; err != nil {
			return err
		}
		if current.Status != common.UserStatusEnabled {
			disabled = true
			return nil
		}
		if current.Role != common.RoleCommonUser || current.CreatedAt <= common.GetTimestamp()-common.RegistrationAbuseWindowSeconds {
			return nil
		}
		var paid int64
		if err := tx.Model(&TopUp{}).Where("user_id = ? AND status = ?", userID, common.TopUpStatusSuccess).
			Limit(1).Count(&paid).Error; err != nil {
			return err
		}
		if paid > 0 {
			return nil
		}
		if err := tx.Model(&SubscriptionOrder{}).Where("user_id = ? AND status = ?", userID, common.TopUpStatusSuccess).
			Limit(1).Count(&paid).Error; err != nil {
			return err
		}
		if paid > 0 {
			return nil
		}
		allowed, err := common.TakeRegistrationAbuseCallIP(ctx, ip, userID)
		if err != nil || allowed {
			return err
		}
		// Reuse the same status/auth-version mutation as administrative disable.
		// The partial user deliberately leaves financial and profile fields alone.
		update := User{Id: userID, Status: common.UserStatusDisabled}
		if err := update.UpdateWithTx(tx, false); err != nil {
			return err
		}
		disabled = true
		return nil
	})
	if err != nil || !disabled {
		return disabled, err
	}
	if err := PublishUserAuthCache(userID); err != nil {
		return true, err
	}
	if _, err := RevokeAllUserSessions(userID, "registration_call_ip_abuse"); err != nil {
		return true, err
	}
	RecordOperationAuditLog(userID, 0,
		fmt.Sprintf("Automatically disabled new unpaid account: call IP %s exceeded 3 accounts in 24 hours", ip),
		ip, "user.registration_abuse.disable",
		map[string]interface{}{"id": userID, "call_ip": ip, "limit": 3, "window_seconds": common.RegistrationAbuseWindowSeconds},
		nil, nil)
	return true, nil
}
