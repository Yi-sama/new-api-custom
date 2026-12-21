package model

import (
	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// Store a keyed phone digest rather than a phone number. The number is needed
// only for the provider call, not for subsequent account lookup.
type SMSIdentity struct {
	UserID    int    `gorm:"primaryKey;autoIncrement:false"`
	PhoneHash string `gorm:"type:char(64);not null;uniqueIndex"`
}

// ResetSMSPassword commits the credential change and one-time proof together.
func ResetSMSPassword(token string, match AuthFlowMatch, phoneHash, password string) (int, error) {
	hash, err := common.Password2Hash(password)
	if err != nil {
		return 0, err
	}
	var userID int
	_, err = ConsumeAuthFlowWithAction(token, match, func(tx *gorm.DB, _ *AuthFlow) error {
		var identity SMSIdentity
		if err := lockForUpdate(tx).Where("phone_hash = ?", phoneHash).First(&identity).Error; err != nil {
			return err
		}
		result := tx.Model(&User{}).Where("id = ? AND status = ?", identity.UserID, common.UserStatusEnabled).
			Update("password", hash)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrInvalidCredentials
		}
		userID = identity.UserID
		_, err := IncrementUserAuthVersionWithTx(tx, userID)
		return err
	})
	return userID, err
}
