// Package ledger provides durable, idempotent VPN wallet holds.
//
// The host owns model.DB, Redis setup and all NewAPI migrations. Initialize
// explicitly creates only this package's audit table. Keep that table forever:
// native final wallet records have a separate, finite retention period.
//
// Quotas are integer NewAPI units, not a currency conversion. Finish cannot
// exceed its reservation. Finish(..., 0) refunds; a positive amount settles.
//
// Native wallet mutations use immediate, conditional database writes. Redis
// remains enabled for identity caching, but cannot authorize wallet spending.
package ledger

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrInvalidInput           = errors.New("invalid VPN wallet input")
	ErrConflict               = errors.New("VPN wallet request payload conflict")
	ErrNotFound               = errors.New("VPN wallet request not found")
	ErrNotReserved            = errors.New("VPN wallet reservation not confirmed")
	ErrInsufficientQuota      = errors.New("insufficient VPN wallet quota")
	ErrAccountUnavailable     = errors.New("VPN wallet account unavailable")
	ErrReconciliationRequired = errors.New("VPN wallet requires reconciliation")
)

type Status string

const (
	StatusReserving Status = "reserving"
	StatusReserved  Status = "reserved"
	StatusFinishing Status = "finishing"
	StatusSettled   Status = "settled"
	StatusRefunded  Status = "refunded"
	MaxQuota               = int64(common.MaxWalletQuota)
)

// Receipt is durable operation state, not a fresh balance. A non-nil
// ActualQuota in a finishing receipt is immutable intent, not proof of success.
type Receipt struct {
	RequestID       string `json:"request_id"`
	WalletRequestID string `json:"wallet_request_id"`
	UserID          int    `json:"user_id"`
	Quota           int64  `json:"quota"`
	ActualQuota     *int64 `json:"actual_quota"`
	Status          Status `json:"status"`
	CreatedAt       int64  `json:"created_at"`
	UpdatedAt       int64  `json:"updated_at"`
}

type operation struct {
	WalletRequestID string `gorm:"type:varchar(64);primaryKey"`
	RequestID       string `gorm:"type:varchar(64);not null"`
	UserID          int    `gorm:"not null"`
	Quota           int64  `gorm:"type:bigint;not null"`
	ActualQuota     *int64 `gorm:"type:bigint"`
	Status          Status `gorm:"type:varchar(16);not null"`
	CreatedAt       int64  `gorm:"type:bigint;not null"`
	UpdatedAt       int64  `gorm:"type:bigint;not null"`
}

func (operation) TableName() string { return "ppanel_vpn_wallet_operations" }

func (o operation) receipt() Receipt {
	return Receipt{
		RequestID: o.RequestID, WalletRequestID: o.WalletRequestID,
		UserID: o.UserID, Quota: o.Quota, ActualQuota: o.ActualQuota,
		Status: o.Status, CreatedAt: o.CreatedAt, UpdatedAt: o.UpdatedAt,
	}
}

// Balance includes the native database snapshot. Negative debt is not spendable.
// Gifted quota is deliberately indistinguishable from other wallet quota.
type Balance struct {
	model.WalletBalance
	AvailableQuota int64 `json:"available_quota"`
}

type Service struct {
	db       *gorm.DB
	walletDB *gorm.DB
}

// Initialize creates only the durable audit table if absent. It does not open a
// database, migrate existing tables, set globals or install background jobs.
// The host should call it once at startup, before accepting requests.
func Initialize(db *gorm.DB) error {
	if db == nil {
		return fmt.Errorf("%w: database is nil", ErrInvalidInput)
	}
	if db.Migrator().HasTable(&operation{}) {
		return nil
	}
	return db.Migrator().CreateTable(&operation{})
}

// New attaches to an already initialized NewAPI database. The supplied handle
// and model.DB must use the same sql.DB; the host must not swap model.DB or
// database/Redis configuration later. These calls do not need model.initCol.
// PostgreSQL/MySQL need at least two pool connections because the durable
// operation lock and native wallet transaction use separate connections.
func New(db *gorm.DB) (*Service, error) {
	if db == nil || model.DB == nil {
		return nil, fmt.Errorf("%w: NewAPI database is not initialized", ErrInvalidInput)
	}
	pool, err := db.DB()
	if err != nil {
		return nil, err
	}
	modelPool, err := model.DB.DB()
	if err != nil {
		return nil, err
	}
	if pool != modelPool {
		return nil, fmt.Errorf("%w: audit and wallet databases differ", ErrInvalidInput)
	}
	if db.Dialector.Name() != "sqlite" && pool.Stats().MaxOpenConnections == 1 {
		return nil, fmt.Errorf("%w: wallet pool needs at least two connections", ErrInvalidInput)
	}
	return &Service{db: db, walletDB: db}, nil
}

// Reserve binds a request ID permanently to its user and quota. Replays return
// the same operation, including finishing and final states, without debiting
// again. Insufficient-quota attempts retain their immutable reserving intent;
// the same payload may be retried after funding the account.
//
// ErrInsufficientQuota is returned only for native (false, nil), a confirmed
// denial under its wallet lock. Other native/audit failures can follow a
// committed hold: retain coordinator intent and retry the SAME request ID.
func (s *Service) Reserve(requestID string, userID int, quota int64) (Receipt, error) {
	if err := validate(requestID, userID); err != nil {
		return Receipt{}, err
	}
	if quota <= 0 || quota > MaxQuota {
		return Receipt{}, ErrInvalidInput
	}
	o, err := s.load(requestID, userID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Receipt{}, err
	}
	if errors.Is(err, ErrNotFound) {
		if err := s.checkAccount(userID); err != nil {
			return Receipt{}, err
		}
		now := time.Now().Unix()
		o = operation{
			WalletRequestID: walletRequestID(requestID), RequestID: requestID,
			UserID: userID, Quota: quota, Status: StatusReserving,
			CreatedAt: now, UpdatedAt: now,
		}
		err = s.db.Transaction(func(tx *gorm.DB) error {
			created := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&o)
			if created.Error != nil {
				return created.Error
			}
			if created.RowsAffected == 0 {
				return nil
			}
			// Check only on first ownership claim, in the same transaction.
			// Other ledger callers cannot race this check by creating a hold.
			var native model.WalletPreConsumeRecord
			err := tx.Where("request_id = ?", o.WalletRequestID).First(&native).Error
			if err == nil {
				return ErrConflict
			}
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		})
		if err != nil {
			return Receipt{}, err
		}
		o, err = s.load(requestID, userID)
		if err != nil {
			return Receipt{}, err
		}
	}
	return s.withOperation(requestID, userID, func(locked *Service, o operation) (Receipt, error) {
		return locked.reserve(o, quota)
	})
}

func (s *Service) reserve(o operation, quota int64) (Receipt, error) {
	if o.Quota != quota {
		return Receipt{}, ErrConflict
	}
	if o.Status != StatusReserving {
		return o.receipt(), nil
	}
	native, err := s.native(o)
	if err == nil {
		if native.Status != "pending" {
			return Receipt{}, ErrReconciliationRequired
		}
		return s.confirmReservation(o)
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return Receipt{}, err
	}
	if err := s.checkAccount(o.UserID); err != nil {
		return Receipt{}, err
	}
	reserved, err := model.PreConsumeWalletQuota(o.WalletRequestID, o.UserID, int(quota))
	if err != nil {
		return Receipt{}, err
	}
	if !reserved {
		return Receipt{}, ErrInsufficientQuota
	}
	return s.confirmReservation(o)
}

// Finish durably binds the final amount before invoking the native operation.
// Repeating that amount is safe; changing it (including refund vs charge) is a
// conflict even if the native call or the final audit write previously failed.
// Native errors are returned unchanged; there are no implicit retries.
func (s *Service) Finish(requestID string, userID int, actualQuota int64) (Receipt, error) {
	if err := validate(requestID, userID); err != nil {
		return Receipt{}, err
	}
	if actualQuota < 0 || actualQuota > MaxQuota {
		return Receipt{}, ErrInvalidInput
	}
	// Commit immutable finish intent BEFORE the transaction that invokes the
	// native wallet. A crash cannot erase the amount already sent for charging.
	intent, err := s.withOperation(requestID, userID, func(locked *Service, o operation) (Receipt, error) {
		if actualQuota > o.Quota {
			return Receipt{}, ErrInvalidInput
		}
		if o.ActualQuota != nil && *o.ActualQuota != actualQuota {
			return Receipt{}, ErrConflict
		}
		if o.Status == StatusSettled || o.Status == StatusRefunded {
			return o.receipt(), nil
		}
		if o.Status == StatusReserving {
			native, err := locked.native(o)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return Receipt{}, ErrNotReserved
			}
			if err != nil {
				return Receipt{}, err
			}
			if native.Status != "pending" {
				return Receipt{}, ErrReconciliationRequired
			}
			if _, err := locked.confirmReservation(o); err != nil {
				return Receipt{}, err
			}
		}
		if err := locked.db.Model(&operation{}).
			Where("wallet_request_id = ? AND status = ? AND actual_quota IS NULL", o.WalletRequestID, StatusReserved).
			Updates(map[string]any{"status": StatusFinishing, "actual_quota": actualQuota, "updated_at": time.Now().Unix()}).Error; err != nil {
			return Receipt{}, err
		}
		return locked.Get(requestID, userID)
	})
	if err != nil {
		return Receipt{}, err
	}
	if intent.Status == StatusSettled || intent.Status == StatusRefunded {
		return intent, nil
	}
	return s.withOperation(requestID, userID, func(locked *Service, o operation) (Receipt, error) {
		if o.ActualQuota == nil || *o.ActualQuota != actualQuota {
			return Receipt{}, ErrConflict
		}
		if o.Status == StatusSettled || o.Status == StatusRefunded {
			return o.receipt(), nil
		}
		if o.Status != StatusFinishing {
			return Receipt{}, ErrReconciliationRequired
		}
		return locked.finish(o, actualQuota)
	})
}

func (s *Service) finish(o operation, actualQuota int64) (Receipt, error) {
	target := "settled"
	if actualQuota == 0 {
		target = "refunded"
	}
	native, err := s.native(o)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// Cleanup can remove a committed final record in the crash window.
		// Absence cannot prove whether a charge happened. Never recreate it.
		return Receipt{}, ErrReconciliationRequired
	}
	if err != nil {
		return Receipt{}, err
	}
	if native.Status == "pending" {
		if actualQuota == 0 {
			err = model.RefundWalletPreConsume(o.WalletRequestID, o.UserID)
		} else {
			err = model.SettleWalletPreConsume(o.WalletRequestID, o.UserID, int(actualQuota))
		}
		if err != nil {
			return Receipt{}, err
		}
		native, err = s.native(o)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return Receipt{}, ErrReconciliationRequired
		}
		if err != nil {
			return Receipt{}, err
		}
	}
	if native.Status != target || native.ActualQuota != actualQuota {
		return Receipt{}, ErrReconciliationRequired
	}
	if err := s.db.Model(&operation{}).
		Where("wallet_request_id = ? AND status = ? AND actual_quota = ?", o.WalletRequestID, StatusFinishing, actualQuota).
		Updates(map[string]any{"status": Status(target), "updated_at": time.Now().Unix()}).Error; err != nil {
		return Receipt{}, err
	}
	return s.Get(o.RequestID, o.UserID)
}

// Get returns durable state even after the account or native receipt is deleted.
// It never makes a wallet mutation or silently reconciles an unfinished request.
func (s *Service) Get(requestID string, userID int) (Receipt, error) {
	if err := validate(requestID, userID); err != nil {
		return Receipt{}, err
	}
	o, err := s.load(requestID, userID)
	if err != nil {
		return Receipt{}, err
	}
	return o.receipt(), nil
}

// GetBalance reads account eligibility and balance afresh, never treating
// settled_quota (which includes pending holds) as spendable quota.
func (s *Service) GetBalance(userID int) (Balance, error) {
	if userID <= 0 {
		return Balance{}, ErrInvalidInput
	}
	if err := s.checkAccount(userID); err != nil {
		return Balance{}, err
	}
	balance, err := model.GetWalletBalance(userID)
	if err != nil {
		return Balance{}, err
	}
	available := balance.Quota
	if available < 0 {
		available = 0
	}
	return Balance{WalletBalance: balance, AvailableQuota: available}, nil
}

func validate(requestID string, userID int) error {
	if userID <= 0 || !strings.HasPrefix(requestID, "vpn-") || len(requestID) <= 4 || len(requestID) > 64 {
		return ErrInvalidInput
	}
	for _, c := range requestID {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-_.:", c)) {
			return ErrInvalidInput
		}
	}
	return nil
}

func walletRequestID(requestID string) string {
	digest := sha256.Sum256([]byte("ppanel-wallet:v1:" + requestID))
	// A separate, lowercase, 240-bit namespace fits the native 64-byte limit
	// and avoids case-insensitive SQL collations merging external request IDs.
	return "vpn-" + hex.EncodeToString(digest[:30])
}

func (s *Service) load(requestID string, userID int) (operation, error) {
	var o operation
	err := s.db.Where("wallet_request_id = ?", walletRequestID(requestID)).First(&o).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return o, ErrNotFound
	}
	if err != nil {
		return o, err
	}
	if o.RequestID != requestID || o.UserID != userID {
		return o, ErrConflict
	}
	return o, nil
}

func (s *Service) native(o operation) (model.WalletPreConsumeRecord, error) {
	var native model.WalletPreConsumeRecord
	err := s.walletDB.Where("request_id = ?", o.WalletRequestID).First(&native).Error
	if err == nil && (native.UserId != o.UserID || native.Quota != o.Quota) {
		return native, ErrReconciliationRequired
	}
	return native, err
}

func (s *Service) confirmReservation(o operation) (Receipt, error) {
	if err := s.db.Model(&operation{}).
		Where("wallet_request_id = ? AND status = ?", o.WalletRequestID, StatusReserving).
		Updates(map[string]any{"status": StatusReserved, "updated_at": time.Now().Unix()}).Error; err != nil {
		return Receipt{}, err
	}
	return s.Get(o.RequestID, o.UserID)
}

func (s *Service) checkAccount(userID int) error {
	var user model.User
	err := s.walletDB.Select("id", "status").First(&user, userID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrAccountUnavailable
	}
	if err != nil {
		return err
	}
	if user.Status != common.UserStatusEnabled {
		return ErrAccountUnavailable
	}
	return nil
}
