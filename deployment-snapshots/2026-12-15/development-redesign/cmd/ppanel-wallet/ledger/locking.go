package ledger

import (
	"errors"
	"sync"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ponytail: serialize this low-throughput bridge's mutations in-process so
// audit transactions cannot consume every shared pool connection and deadlock
// native wallet transactions. Use a separate audit pool if throughput requires
// more concurrency. PostgreSQL/MySQL row locks also protect multiple processes;
// SQLite hosting is single-process only.
var walletOperationMu sync.Mutex

// Lock the audit operation, not users.quota. Native model functions own their
// separate wallet transaction. Their calls must never be nested by swapping
// model.DB, which is a process-global handle used by unrelated consumers.
func (s *Service) withOperation(requestID string, userID int, apply func(*Service, operation) (Receipt, error)) (Receipt, error) {
	walletOperationMu.Lock()
	defer walletOperationMu.Unlock()
	if s.db.Dialector.Name() == "sqlite" {
		o, err := s.load(requestID, userID)
		if err != nil {
			return Receipt{}, err
		}
		return apply(s, o)
	}
	var receipt Receipt
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var o operation
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("wallet_request_id = ?", walletRequestID(requestID)).First(&o).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if o.RequestID != requestID || o.UserID != userID {
			return ErrConflict
		}
		locked := &Service{db: tx, walletDB: s.walletDB}
		receipt, err = apply(locked, o)
		return err
	})
	if err != nil {
		return Receipt{}, err
	}
	return receipt, nil
}
