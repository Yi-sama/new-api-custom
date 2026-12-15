// Package escrow coordinates a PPanel wallet with idempotent native wallet
// holds. All amounts in PPanel are integer fen; no floating point is used.
//
// Run one Coordinator per PPanel database, protected by the host's process
// advisory lock. Its mutex serializes callers, not PPanel's billing writers.
// Native must preserve request IDs and immutable payloads across all retries.
package escrow

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	QuotaPerFen  int64 = 5000
	WindowFen    int64 = 100
	MaxTargetFen int64 = 100000
)

var (
	ErrInvalidInput    = errors.New("invalid escrow input")
	ErrNotBound        = errors.New("PPanel wallet is not bound")
	ErrBindingConflict = errors.New("escrow binding or lease conflict")
	ErrWalletConflict  = errors.New("PPanel wallet requires reconciliation")
	ErrNative          = errors.New("native wallet operation failed")
)

type Phase string

const (
	PhaseIdle      Phase = "idle"
	PhaseReserving Phase = "reserving"
	PhaseActive    Phase = "active"
	PhaseSettling  Phase = "settling"
)

// Native is implemented by the host's ledger adapter. Reserve and Finish must
// be idempotent for the same request ID and reject conflicting payloads.
type Native interface {
	Reserve(requestID string, userID int, quota int64) error
	Finish(requestID string, userID int, actualQuota int64) error
	Available(userID int) (int64, error)
}

type Binding struct {
	PPanelID    int64  `gorm:"column:ppanel_id;primaryKey;autoIncrement:false" json:"ppanel_id"`
	NewAPIID    int    `gorm:"column:new_api_id;not null;uniqueIndex:idx_escrow_native_user" json:"new_api_id"`
	Phase       Phase  `gorm:"type:varchar(16);not null" json:"phase"`
	RequestID   string `gorm:"type:varchar(64);not null" json:"request_id"`
	HeldMinor   int64  `gorm:"type:bigint;not null" json:"held_minor"`
	ActualQuota int64  `gorm:"type:bigint;not null" json:"actual_quota"`
	LastError   string `gorm:"type:text" json:"last_error,omitempty"`
	CreatedAt   int64  `gorm:"type:bigint;not null" json:"created_at"`
	UpdatedAt   int64  `gorm:"type:bigint;not null" json:"updated_at"`
	Balance     int64  `gorm:"-" json:"balance"`
	GiftAmount  int64  `gorm:"-" json:"gift_amount"`
}

func (Binding) TableName() string { return "ppanel_newapi_wallet_bindings" }

// LeaseAudit is never deleted by the coordinator. PhaseIdle with FinishedAt
// set is a completed lease; Binding can then start a different request ID.
type LeaseAudit struct {
	RequestID   string `gorm:"type:varchar(64);primaryKey" json:"request_id"`
	PPanelID    int64  `gorm:"column:ppanel_id;not null;index:idx_escrow_lease_ppanel" json:"ppanel_id"`
	NewAPIID    int    `gorm:"column:new_api_id;not null" json:"new_api_id"`
	HeldMinor   int64  `gorm:"type:bigint;not null" json:"held_minor"`
	ActualQuota int64  `gorm:"type:bigint;not null" json:"actual_quota"`
	Phase       Phase  `gorm:"type:varchar(16);not null" json:"phase"`
	LastError   string `gorm:"type:text" json:"last_error,omitempty"`
	CreatedAt   int64  `gorm:"type:bigint;not null" json:"created_at"`
	UpdatedAt   int64  `gorm:"type:bigint;not null" json:"updated_at"`
	FinishedAt  int64  `gorm:"type:bigint;not null" json:"finished_at"`
}

func (LeaseAudit) TableName() string { return "ppanel_newapi_wallet_leases" }

type wallet struct {
	UserID     int64 `gorm:"column:user_id;primaryKey;autoIncrement:false"`
	Balance    int64 `gorm:"type:bigint"`
	GiftAmount int64 `gorm:"type:bigint"`
}

func (wallet) TableName() string { return "user_wallet" }

type Coordinator struct {
	db       *gorm.DB
	native   Native
	boundary WalletBoundary
	// ponytail: one bridge writer; keep the host advisory lock for restarts
	// and multiple processes. Per-user concurrency can be added if needed.
	mu sync.Mutex
}

// WalletBoundary refreshes native access within the wallet transaction and
// returns its native post-commit cache invalidation. The production host must
// install PPanel's own implementation, not a second quota calculation.
type WalletBoundary func(tx *gorm.DB, ppID int64) (afterCommit func() error, err error)

func (c *Coordinator) SetWalletBoundary(boundary WalletBoundary) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.boundary = boundary
}

func New(db *gorm.DB, native Native) *Coordinator {
	return &Coordinator{db: db, native: native}
}

// Init creates only the two coordinator metadata tables, if absent. The host
// owns the existing user_wallet schema, database connection and migrations.
func (c *Coordinator) Init() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil || c.native == nil {
		return ErrInvalidInput
	}
	if !c.db.Migrator().HasTable(&wallet{}) {
		return fmt.Errorf("%w: user_wallet table is missing", ErrWalletConflict)
	}
	for _, table := range []any{&Binding{}, &LeaseAudit{}} {
		if !c.db.Migrator().HasTable(table) {
			if err := c.db.Migrator().CreateTable(table); err != nil {
				return err
			}
		}
	}
	return nil
}

// Bind creates an immutable one-to-one mapping on an empty, ungifted wallet.
// The host verifies both account identities before calling Bind.
// Replaying an already-identical binding is read-only, even during a lease.
func (c *Coordinator) Bind(ppID int64, newapiID int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ppID <= 0 || newapiID <= 0 || c.db == nil || c.native == nil {
		return ErrInvalidInput
	}
	var afterCommit func() error
	err := c.db.Transaction(func(tx *gorm.DB) error {
		var existing Binding
		err := tx.Where("ppanel_id = ?", ppID).First(&existing).Error
		if err == nil {
			if existing.NewAPIID != newapiID {
				return ErrBindingConflict
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		err = tx.Where("new_api_id = ?", newapiID).First(&existing).Error
		if err == nil {
			return ErrBindingConflict
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var local wallet
		err = lock(tx).Where("user_id = ?", ppID).First(&local).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// Native PPanel wallets are created on the first money movement.
			// Mirror its conflict-safe zero-row initialization, never a credit.
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).
				Create(&wallet{UserID: ppID}).Error; err != nil {
				return err
			}
			err = lock(tx).Where("user_id = ?", ppID).First(&local).Error
		}
		if err != nil {
			return err
		}
		if local.Balance != 0 || local.GiftAmount != 0 {
			return ErrWalletConflict
		}
		if c.boundary != nil {
			afterCommit, err = c.boundary(tx, ppID)
			if err != nil {
				return err
			}
		}
		now := time.Now().Unix()
		return tx.Create(&Binding{
			PPanelID: ppID, NewAPIID: newapiID, Phase: PhaseIdle,
			CreatedAt: now, UpdatedAt: now,
		}).Error
	})
	if err == nil && afterCommit != nil {
		err = afterCommit()
	}
	return err
}

// Ensure makes at least targetfen available at the local credit commit. An
// adequate active lease stays untouched. Otherwise the current lease settles
// before opening a new max(WindowFen, targetfen) lease, clipped to native
// availability only if that still covers the target. Targets are 1..100000.
//
// A reserving request is never resized or abandoned after any native error,
// including insufficient funds. Replay it unchanged when funding is available.
func (c *Coordinator) Ensure(ppID, targetfen int64) (err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ppID <= 0 || targetfen <= 0 || targetfen > MaxTargetFen || c.db == nil || c.native == nil {
		return ErrInvalidInput
	}
	defer func() {
		if errors.Is(err, ErrWalletConflict) || errors.Is(err, ErrBindingConflict) {
			err = c.recordConflict(ppID, err)
		}
	}()
	b, err := c.read(c.db, ppID, false)
	if err != nil {
		return err
	}
	if err := checkState(c.db, b); err != nil {
		return err
	}
	if b.Phase == PhaseReserving {
		b, err = c.completeReservation(b, true)
		if err != nil {
			return err
		}
		if b.HeldMinor >= targetfen {
			return nil
		}
	}
	if b.Phase == PhaseSettling {
		b, err = c.completeSettlement(b)
		if err != nil {
			return err
		}
	}
	if b.Phase == PhaseActive {
		if b.Balance >= targetfen {
			if b.LastError != "" && c.boundary != nil {
				_, err = c.change(b, func(*gorm.DB, *Binding) error { return nil })
				return err
			}
			return nil
		}
		b, err = c.drain(b)
		if err != nil {
			return err
		}
		b, err = c.completeSettlement(b)
		if err != nil {
			return err
		}
	}
	b, err = c.beginReservation(b, targetfen)
	if err != nil {
		return err
	}
	_, err = c.completeReservation(b, true)
	return err
}

// Release settles usage and refunds unused local credit. For a reserving lease
// it first resolves the SAME native reserve, then refunds without local credit.
// A gift, over-credit or debt blocks settlement and preserves the request and
// balance for reconciliation; Finish is never called above the native hold.
func (c *Coordinator) Release(ppID int64) (err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ppID <= 0 || c.db == nil || c.native == nil {
		return ErrInvalidInput
	}
	defer func() {
		if errors.Is(err, ErrWalletConflict) || errors.Is(err, ErrBindingConflict) {
			err = c.recordConflict(ppID, err)
		}
	}()
	b, err := c.read(c.db, ppID, false)
	if err != nil {
		return err
	}
	if err := checkState(c.db, b); err != nil {
		return err
	}
	switch b.Phase {
	case PhaseIdle:
		return nil
	case PhaseReserving:
		b, err = c.completeReservation(b, false)
	case PhaseActive:
		b, err = c.drain(b)
	case PhaseSettling:
	default:
		return ErrBindingConflict
	}
	if err != nil {
		return err
	}
	_, err = c.completeSettlement(b)
	return err
}

// Status is diagnostic: it returns fresh balance/gift values and retained
// conflict details without altering or recovering an unfinished lease.
func (c *Coordinator) Status(ppID int64) (Binding, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ppID <= 0 || c.db == nil {
		return Binding{}, ErrInvalidInput
	}
	return c.read(c.db, ppID, false)
}

func (c *Coordinator) beginReservation(b Binding, target int64) (Binding, error) {
	if b.Phase != PhaseIdle {
		return b, ErrBindingConflict
	}
	available, err := c.native.Available(b.NewAPIID)
	if err != nil {
		return b, fmt.Errorf("%w: available: %w", ErrNative, err)
	}
	held := max(WindowFen, target)
	availableFen := available / QuotaPerFen
	if availableFen >= target && availableFen < held {
		held = availableFen
	}
	requestID := "vpn-" + uuid.NewString()
	return c.change(b, func(tx *gorm.DB, current *Binding) error {
		current.Phase, current.RequestID = PhaseReserving, requestID
		current.HeldMinor, current.ActualQuota = held, 0
		now := time.Now().Unix()
		return tx.Create(&LeaseAudit{
			RequestID: requestID, PPanelID: b.PPanelID, NewAPIID: b.NewAPIID,
			HeldMinor: held, Phase: PhaseReserving, CreatedAt: now, UpdatedAt: now,
		}).Error
	})
}

func (c *Coordinator) completeReservation(b Binding, credit bool) (Binding, error) {
	if b.Phase != PhaseReserving {
		return b, ErrBindingConflict
	}
	if err := c.native.Reserve(b.RequestID, b.NewAPIID, b.HeldMinor*QuotaPerFen); err != nil {
		return b, fmt.Errorf("%w: reserve: %w", ErrNative, err)
	}
	return c.change(b, func(tx *gorm.DB, current *Binding) error {
		next := PhaseSettling
		if credit {
			result := tx.Model(&wallet{}).Where("user_id = ? AND balance = ? AND gift_amount = ?", b.PPanelID, 0, 0).
				Update("balance", b.HeldMinor)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrWalletConflict
			}
			current.Balance, next = b.HeldMinor, PhaseActive
		}
		if err := advanceLease(tx, b, next, 0); err != nil {
			return err
		}
		current.Phase, current.ActualQuota = next, 0
		return nil
	})
}

func (c *Coordinator) drain(b Binding) (Binding, error) {
	return c.change(b, func(tx *gorm.DB, current *Binding) error {
		actual := (current.HeldMinor - current.Balance) * QuotaPerFen
		if current.Balance > 0 {
			result := tx.Model(&wallet{}).
				Where("user_id = ? AND balance = ? AND gift_amount = ?", b.PPanelID, current.Balance, 0).
				Update("balance", 0)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrWalletConflict
			}
		}
		if err := advanceLease(tx, b, PhaseSettling, actual); err != nil {
			return err
		}
		current.Phase, current.Balance, current.ActualQuota = PhaseSettling, 0, actual
		return nil
	})
}

func (c *Coordinator) completeSettlement(b Binding) (Binding, error) {
	if b.Phase != PhaseSettling || b.ActualQuota < 0 || b.ActualQuota > b.HeldMinor*QuotaPerFen {
		return b, ErrBindingConflict
	}
	// A failed post-commit invalidation must be retried before refunding,
	// including after a process restart with a persisted settling phase.
	if c.boundary != nil {
		var afterCommit func() error
		err := c.db.Transaction(func(tx *gorm.DB) error {
			var err error
			afterCommit, err = c.boundary(tx, b.PPanelID)
			return err
		})
		if err != nil {
			return b, err
		}
		if afterCommit != nil {
			if err := afterCommit(); err != nil {
				return b, err
			}
		}
	}
	// Revalidate after the drain commit and before calling the native side.
	// Late PPanel billing can otherwise turn the drained wallet into debt.
	current, err := c.read(c.db, b.PPanelID, false)
	if err != nil {
		return b, err
	}
	if err := checkState(c.db, current); err != nil {
		return b, err
	}
	if err := c.native.Finish(b.RequestID, b.NewAPIID, b.ActualQuota); err != nil {
		return b, fmt.Errorf("%w: finish: %w", ErrNative, err)
	}
	return c.change(b, func(tx *gorm.DB, current *Binding) error {
		if err := advanceLease(tx, b, PhaseIdle, b.ActualQuota); err != nil {
			return err
		}
		current.Phase, current.RequestID = PhaseIdle, ""
		current.HeldMinor, current.ActualQuota = 0, 0
		return nil
	})
}

func lock(tx *gorm.DB) *gorm.DB {
	if tx.Dialector.Name() == "sqlite" {
		return tx
	}
	return tx.Clauses(clause.Locking{Strength: "UPDATE"})
}

func (c *Coordinator) read(db *gorm.DB, ppID int64, forUpdate bool) (Binding, error) {
	bindingQuery, walletQuery := db, db
	if forUpdate {
		bindingQuery, walletQuery = lock(db), lock(db)
	}
	var b Binding
	if err := bindingQuery.Where("ppanel_id = ?", ppID).First(&b).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return b, ErrNotBound
		}
		return b, err
	}
	var local wallet
	if err := walletQuery.Where("user_id = ?", ppID).First(&local).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return b, fmt.Errorf("%w: user_wallet row missing", ErrWalletConflict)
		}
		return b, err
	}
	b.Balance, b.GiftAmount = local.Balance, local.GiftAmount
	return b, nil
}

func checkWallet(b Binding) error {
	invalid := b.GiftAmount != 0 || b.Balance < 0
	switch b.Phase {
	case PhaseIdle, PhaseReserving, PhaseSettling:
		invalid = invalid || b.Balance != 0
	case PhaseActive:
		invalid = invalid || b.HeldMinor <= 0 || b.HeldMinor > MaxTargetFen || b.Balance > b.HeldMinor
	default:
		return ErrBindingConflict
	}
	if b.Phase != PhaseIdle && (b.HeldMinor <= 0 || b.HeldMinor > MaxTargetFen || b.RequestID == "") {
		return ErrBindingConflict
	}
	if b.Phase == PhaseIdle {
		if b.RequestID != "" || b.HeldMinor != 0 || b.ActualQuota != 0 {
			return ErrBindingConflict
		}
	} else if b.ActualQuota < 0 || b.ActualQuota > b.HeldMinor*QuotaPerFen ||
		(b.Phase != PhaseSettling && b.ActualQuota != 0) {
		return ErrBindingConflict
	}
	if invalid {
		return fmt.Errorf("%w: user=%d phase=%s balance=%d gift=%d hold=%d",
			ErrWalletConflict, b.PPanelID, b.Phase, b.Balance, b.GiftAmount, b.HeldMinor)
	}
	return nil
}

func checkState(db *gorm.DB, b Binding) error {
	if err := checkWallet(b); err != nil {
		return err
	}
	if b.Phase == PhaseIdle {
		return nil
	}
	var audit LeaseAudit
	if err := db.Where("request_id = ?", b.RequestID).First(&audit).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("%w: lease receipt missing", ErrBindingConflict)
		}
		return err
	}
	if audit.PPanelID != b.PPanelID || audit.NewAPIID != b.NewAPIID ||
		audit.HeldMinor != b.HeldMinor || audit.ActualQuota != b.ActualQuota ||
		audit.Phase != b.Phase || audit.FinishedAt != 0 {
		return fmt.Errorf("%w: lease receipt differs from binding", ErrBindingConflict)
	}
	return nil
}

// change commits local wallet, binding phase and lease audit together. It must
// never call Native: network uncertainty is resolved by the durable phase.
func (c *Coordinator) change(expected Binding, apply func(*gorm.DB, *Binding) error) (Binding, error) {
	var result Binding
	var afterCommit func() error
	err := c.db.Transaction(func(tx *gorm.DB) error {
		current, err := c.read(tx, expected.PPanelID, true)
		if err != nil {
			return err
		}
		if current.NewAPIID != expected.NewAPIID || current.Phase != expected.Phase ||
			current.RequestID != expected.RequestID || current.HeldMinor != expected.HeldMinor ||
			current.ActualQuota != expected.ActualQuota {
			return ErrBindingConflict
		}
		if err := checkState(tx, current); err != nil {
			return err
		}
		previousBalance := current.Balance
		if err := apply(tx, &current); err != nil {
			return err
		}
		if c.boundary != nil && (current.Balance != previousBalance || expected.LastError != "" ||
			(current.Phase == PhaseSettling && expected.Phase != PhaseSettling)) {
			afterCommit, err = c.boundary(tx, current.PPanelID)
			if err != nil {
				return err
			}
		}
		current.UpdatedAt, current.LastError = time.Now().Unix(), ""
		err = tx.Model(&Binding{}).Where("ppanel_id = ?", current.PPanelID).
			Updates(map[string]any{
				"phase": current.Phase, "request_id": current.RequestID,
				"held_minor": current.HeldMinor, "actual_quota": current.ActualQuota,
				"last_error": "", "updated_at": current.UpdatedAt,
			}).Error
		result = current
		return err
	})
	if err == nil && afterCommit != nil {
		err = afterCommit()
		if err != nil {
			err = c.recordConflict(result.PPanelID, err)
		}
	}
	return result, err
}

func advanceLease(tx *gorm.DB, previous Binding, next Phase, actual int64) error {
	updates := map[string]any{
		"phase": next, "actual_quota": actual, "last_error": "", "updated_at": time.Now().Unix(),
	}
	if next == PhaseIdle {
		updates["finished_at"] = time.Now().Unix()
	}
	result := tx.Model(&LeaseAudit{}).
		Where("request_id = ? AND ppanel_id = ? AND new_api_id = ? AND held_minor = ? AND phase = ? AND actual_quota = ?",
			previous.RequestID, previous.PPanelID, previous.NewAPIID, previous.HeldMinor, previous.Phase, previous.ActualQuota).
		Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrBindingConflict
	}
	return nil
}

func (c *Coordinator) recordConflict(ppID int64, cause error) error {
	err := c.db.Transaction(func(tx *gorm.DB) error {
		var b Binding
		if err := tx.Where("ppanel_id = ?", ppID).First(&b).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		updates := map[string]any{"last_error": cause.Error(), "updated_at": time.Now().Unix()}
		if err := tx.Model(&Binding{}).Where("ppanel_id = ?", ppID).Updates(updates).Error; err != nil {
			return err
		}
		if b.RequestID != "" {
			return tx.Model(&LeaseAudit{}).Where("request_id = ?", b.RequestID).Updates(updates).Error
		}
		return nil
	})
	if err != nil {
		return errors.Join(cause, fmt.Errorf("record escrow conflict: %w", err))
	}
	return cause
}
