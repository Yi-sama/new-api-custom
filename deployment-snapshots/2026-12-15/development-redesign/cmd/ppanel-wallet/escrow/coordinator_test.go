package escrow

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var (
	errUnavailable  = errors.New("native outcome uncertain")
	errInsufficient = errors.New("native quota insufficient")
)

type nativeCall struct {
	requestID string
	userID    int
	quota     int64
}

type nativeLease struct {
	nativeCall
	actual   int64
	finished bool
}

type fakeNative struct {
	available     int64
	leases        map[string]nativeLease
	reserves      []nativeCall
	finishes      []nativeCall
	availableErr  error
	reserveBefore error
	reserveAfter  error
	finishBefore  error
	finishAfter   error
	reserveHook   func(nativeCall)
	finishHook    func(nativeCall)
}

func (n *fakeNative) Available(int) (int64, error) { return n.available, n.availableErr }

func (n *fakeNative) Reserve(id string, user int, quota int64) error {
	call := nativeCall{id, user, quota}
	n.reserves = append(n.reserves, call)
	if n.reserveHook != nil {
		n.reserveHook(call)
	}
	if n.reserveBefore != nil {
		return n.reserveBefore
	}
	previous, exists := n.leases[id]
	if exists {
		if previous.userID != user || previous.quota != quota {
			return ErrBindingConflict
		}
	} else {
		if n.available < quota {
			return errInsufficient
		}
		n.available -= quota
		n.leases[id] = nativeLease{nativeCall: call}
	}
	return n.reserveAfter
}

func (n *fakeNative) Finish(id string, user int, actual int64) error {
	call := nativeCall{id, user, actual}
	n.finishes = append(n.finishes, call)
	if n.finishHook != nil {
		n.finishHook(call)
	}
	if n.finishBefore != nil {
		return n.finishBefore
	}
	previous, exists := n.leases[id]
	if !exists || previous.userID != user || actual < 0 || actual > previous.quota {
		return ErrBindingConflict
	}
	if previous.finished {
		if previous.actual != actual {
			return ErrBindingConflict
		}
	} else {
		n.available += previous.quota - actual
		previous.actual, previous.finished = actual, true
		n.leases[id] = previous
	}
	return n.finishAfter
}

type fixture struct {
	db     *gorm.DB
	native *fakeNative
	c      *Coordinator
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	require.NoError(t, db.Migrator().CreateTable(&wallet{}))
	require.NoError(t, db.Create(&[]wallet{{UserID: 1}, {UserID: 2}}).Error)
	native := &fakeNative{available: 10000 * QuotaPerFen, leases: make(map[string]nativeLease)}
	c := New(db, native)
	require.NoError(t, c.Init())
	return fixture{db: db, native: native, c: c}
}

func (f fixture) bind(t *testing.T) {
	t.Helper()
	require.NoError(t, f.c.Bind(1, 42))
}

func (f fixture) status(t *testing.T) Binding {
	t.Helper()
	b, err := f.c.Status(1)
	require.NoError(t, err)
	return b
}

func (f fixture) local(t *testing.T, balance, gift int64) {
	t.Helper()
	require.NoError(t, f.db.Model(&wallet{}).Where("user_id = ?", 1).
		Updates(map[string]any{"balance": balance, "gift_amount": gift}).Error)
}

func (f fixture) lease(t *testing.T, id string) LeaseAudit {
	t.Helper()
	var lease LeaseAudit
	require.NoError(t, f.db.Where("request_id = ?", id).First(&lease).Error)
	return lease
}

func TestInitCreatesOnlyMetadataAndPreservesWalletSchema(t *testing.T) {
	f := newFixture(t)
	type schema struct{ Name, SQL string }
	var before, after []schema
	require.NoError(t, f.db.Raw("SELECT name, sql FROM sqlite_master WHERE name = ?", "user_wallet").Scan(&before).Error)
	require.NoError(t, f.c.Init())
	require.NoError(t, f.db.Raw("SELECT name, sql FROM sqlite_master WHERE name = ?", "user_wallet").Scan(&after).Error)
	assert.Equal(t, before, after)
	var count int64
	require.NoError(t, f.db.Model(&wallet{}).Count(&count).Error)
	assert.EqualValues(t, 2, count)
	assert.ErrorIs(t, New(nil, f.native).Init(), ErrInvalidInput)
	assert.ErrorIs(t, New(f.db, nil).Init(), ErrInvalidInput)
}

func TestBindMappingIsImmutableAndOneToOne(t *testing.T) {
	f := newFixture(t)
	f.bind(t)
	require.NoError(t, f.c.Bind(1, 42))
	assert.ErrorIs(t, f.c.Bind(1, 43), ErrBindingConflict)
	assert.ErrorIs(t, f.c.Bind(2, 42), ErrBindingConflict)
	assert.ErrorIs(t, f.c.Bind(0, 42), ErrInvalidInput)
	assert.ErrorIs(t, f.c.Bind(1, 0), ErrInvalidInput)
	b := f.status(t)
	assert.Equal(t, PhaseIdle, b.Phase)
	assert.Equal(t, 42, b.NewAPIID)
	assert.EqualValues(t, 0, b.Balance)
	require.NoError(t, f.c.Ensure(1, 10))
	active := f.status(t)
	require.NoError(t, f.c.Bind(1, 42), "same mapping replay does not modify an active lease")
	assert.Equal(t, active, f.status(t))
}

func TestBindRejectsExistingMoneyOrGift(t *testing.T) {
	for _, local := range []struct{ balance, gift int64 }{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
		t.Run(fmt.Sprint(local), func(t *testing.T) {
			f := newFixture(t)
			f.local(t, local.balance, local.gift)
			require.ErrorIs(t, f.c.Bind(1, 42), ErrWalletConflict)
			_, err := f.c.Status(1)
			assert.ErrorIs(t, err, ErrNotBound)
			var w wallet
			require.NoError(t, f.db.First(&w, "user_id = ?", 1).Error)
			assert.Equal(t, local.balance, w.Balance)
			assert.Equal(t, local.gift, w.GiftAmount)
		})
	}
}

func TestBindInitializesNativeLazyWalletWithoutCredit(t *testing.T) {
	f := newFixture(t)
	require.NoError(t, f.db.Where("user_id = ?", 1).Delete(&wallet{}).Error)
	require.NoError(t, f.c.Bind(1, 42))
	b := f.status(t)
	assert.Zero(t, b.Balance)
	assert.Zero(t, b.GiftAmount)
	assert.Equal(t, PhaseIdle, b.Phase)
	assert.Empty(t, f.native.reserves)
	require.NoError(t, f.c.Bind(1, 42))
	var count int64
	require.NoError(t, f.db.Model(&wallet{}).Where("user_id = ?", 1).Count(&count).Error)
	assert.EqualValues(t, 1, count)
}

func TestNativeBoundaryRollbackKeepsCreditReplayable(t *testing.T) {
	f := newFixture(t)
	f.bind(t)
	fail := true
	f.c.SetWalletBoundary(func(tx *gorm.DB, ppID int64) (func() error, error) {
		_, transactional := tx.Statement.ConnPool.(gorm.TxCommitter)
		require.True(t, transactional)
		var local wallet
		require.NoError(t, tx.First(&local, "user_id = ?", ppID).Error)
		assert.EqualValues(t, 100, local.Balance)
		if fail {
			return nil, errors.New("native access refresh failed")
		}
		return nil, nil
	})
	require.Error(t, f.c.Ensure(1, 1))
	b := f.status(t)
	assert.Equal(t, PhaseReserving, b.Phase)
	assert.Zero(t, b.Balance)
	assert.Len(t, f.native.leases, 1)
	fail = false
	require.NoError(t, f.c.Ensure(1, 1))
	assert.EqualValues(t, 100, f.status(t).Balance)
	assert.Len(t, f.native.leases, 1, "native reserve replay cannot charge twice")
}

func TestNativeCacheFlushMustSucceedBeforeRefundAfterRestart(t *testing.T) {
	f := newFixture(t)
	f.bind(t)
	require.NoError(t, f.c.Ensure(1, 1))
	f.local(t, 63, 0)
	flushFails := true
	boundary := func(tx *gorm.DB, ppID int64) (func() error, error) {
		var local wallet
		require.NoError(t, tx.First(&local, "user_id = ?", ppID).Error)
		assert.Zero(t, local.Balance)
		return func() error {
			if flushFails {
				return errors.New("native cache unavailable")
			}
			return nil
		}, nil
	}
	f.c.SetWalletBoundary(boundary)
	require.Error(t, f.c.Release(1))
	assert.Equal(t, PhaseSettling, f.status(t).Phase)
	assert.Empty(t, f.native.finishes, "do not refund against stale published access")
	f.c = New(f.db, f.native)
	f.c.SetWalletBoundary(boundary)
	require.Error(t, f.c.Release(1))
	assert.Empty(t, f.native.finishes)
	flushFails = false
	require.NoError(t, f.c.Release(1))
	assert.Equal(t, PhaseIdle, f.status(t).Phase)
	require.Len(t, f.native.finishes, 1)
	assert.EqualValues(t, 37*QuotaPerFen, f.native.finishes[0].quota)
}

func TestCurrencyConsumptionAndDurableCompletedLease(t *testing.T) {
	f := newFixture(t)
	f.bind(t)
	initial := f.native.available
	f.native.reserveHook = func(call nativeCall) {
		var b Binding
		require.NoError(t, f.db.First(&b, "ppanel_id = ?", 1).Error)
		assert.Equal(t, PhaseReserving, b.Phase)
		assert.Equal(t, b.RequestID, call.requestID)
		assert.Equal(t, b.HeldMinor*QuotaPerFen, call.quota)
		assert.Equal(t, PhaseReserving, f.lease(t, call.requestID).Phase)
	}
	require.NoError(t, f.c.Ensure(1, 10))
	active := f.status(t)
	assert.Equal(t, PhaseActive, active.Phase)
	assert.EqualValues(t, 100, active.Balance)
	assert.EqualValues(t, 500000, f.native.reserves[0].quota, "100 fen = one CNY = 500000 quota")
	assert.True(t, strings.HasPrefix(active.RequestID, "vpn-"))
	require.LessOrEqual(t, len(active.RequestID), 64)
	require.NoError(t, f.c.Ensure(1, 20))
	assert.Len(t, f.native.reserves, 1, "adequate lease must not add another credit")
	f.local(t, 63, 0)
	f.native.finishHook = func(call nativeCall) {
		b := f.statusWithoutMutex(t)
		assert.Equal(t, PhaseSettling, b.Phase)
		assert.Zero(t, b.Balance)
		assert.Equal(t, int64(37)*QuotaPerFen, b.ActualQuota)
		assert.Equal(t, b.ActualQuota, call.quota)
		assert.Equal(t, b.ActualQuota, f.lease(t, call.requestID).ActualQuota)
	}
	require.NoError(t, f.c.Release(1))
	final := f.status(t)
	assert.Equal(t, PhaseIdle, final.Phase)
	assert.Empty(t, final.RequestID)
	assert.Zero(t, final.HeldMinor)
	assert.Zero(t, final.Balance)
	assert.Equal(t, initial-37*QuotaPerFen, f.native.available)
	audit := f.lease(t, active.RequestID)
	assert.Equal(t, PhaseIdle, audit.Phase)
	assert.EqualValues(t, 185000, audit.ActualQuota)
	assert.Positive(t, audit.FinishedAt)
	require.NoError(t, New(f.db, f.native).Release(1))
	assert.Len(t, f.native.finishes, 1)
}

// Native hooks run while Coordinator holds its mutex. Read the database
// directly to inspect the state committed before the remote operation.
func (f fixture) statusWithoutMutex(t *testing.T) Binding {
	t.Helper()
	b, err := f.c.read(f.db, 1, false)
	require.NoError(t, err)
	return b
}

func TestEnsureRollsConsumedLeaseBeforeOpeningNewOne(t *testing.T) {
	f := newFixture(t)
	f.bind(t)
	initial := f.native.available
	require.NoError(t, f.c.Ensure(1, 100))
	first := f.status(t)
	f.local(t, 15, 0)
	require.NoError(t, f.c.Ensure(1, 40))
	second := f.status(t)
	assert.NotEqual(t, first.RequestID, second.RequestID)
	assert.EqualValues(t, 100, second.Balance)
	require.Len(t, f.native.finishes, 1)
	assert.Equal(t, int64(85)*QuotaPerFen, f.native.finishes[0].quota)
	assert.Equal(t, initial-(85+100)*QuotaPerFen, f.native.available)
	assert.Equal(t, PhaseIdle, f.lease(t, first.RequestID).Phase)
	assert.Equal(t, PhaseActive, f.lease(t, second.RequestID).Phase)
}

func TestWindowAvailabilityAndTargetBounds(t *testing.T) {
	for _, tc := range []struct {
		name      string
		target    int64
		available int64
		want      int64
	}{
		{"window", 1, 1000 * QuotaPerFen, 100},
		{"target", 250, 1000 * QuotaPerFen, 250},
		{"clipped", 10, 55*QuotaPerFen + 4999, 55},
		{"maximum", MaxTargetFen, MaxTargetFen * QuotaPerFen, MaxTargetFen},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.bind(t)
			f.native.available = tc.available
			require.NoError(t, f.c.Ensure(1, tc.target))
			b := f.status(t)
			assert.Equal(t, tc.want, b.HeldMinor)
			assert.Equal(t, tc.want, b.Balance)
			assert.Equal(t, tc.want*QuotaPerFen, f.native.reserves[0].quota)
		})
	}
	f := newFixture(t)
	f.bind(t)
	for _, target := range []int64{-1, 0, MaxTargetFen + 1} {
		assert.ErrorIs(t, f.c.Ensure(1, target), ErrInvalidInput)
	}
	assert.ErrorIs(t, f.c.Ensure(0, 10), ErrInvalidInput)
	assert.Empty(t, f.native.reserves)
	assert.Equal(t, PhaseIdle, f.status(t).Phase)
}

func TestInsufficientReserveRetainsSameFundableRequest(t *testing.T) {
	f := newFixture(t)
	f.bind(t)
	f.native.available = 0
	err := f.c.Ensure(1, 10)
	require.ErrorIs(t, err, ErrNative)
	require.ErrorIs(t, err, errInsufficient)
	pending := f.status(t)
	assert.Equal(t, PhaseReserving, pending.Phase)
	assert.Zero(t, pending.Balance)
	assert.Equal(t, PhaseReserving, f.lease(t, pending.RequestID).Phase)
	f.native.available = pending.HeldMinor * QuotaPerFen
	restarted := New(f.db, f.native)
	require.NoError(t, restarted.Ensure(1, 20))
	active := f.status(t)
	assert.Equal(t, pending.RequestID, active.RequestID)
	assert.Equal(t, pending.HeldMinor, active.Balance)
	require.Len(t, f.native.reserves, 2)
	assert.Equal(t, f.native.reserves[0], f.native.reserves[1])
}

func TestUncertainReserveReplaysWithoutDoubleDebitOrCredit(t *testing.T) {
	for _, committed := range []bool{false, true} {
		t.Run(fmt.Sprint(committed), func(t *testing.T) {
			f := newFixture(t)
			f.bind(t)
			initial := f.native.available
			if committed {
				f.native.reserveAfter = errUnavailable
			} else {
				f.native.reserveBefore = errUnavailable
			}
			require.ErrorIs(t, f.c.Ensure(1, 10), errUnavailable)
			pending := f.status(t)
			assert.Equal(t, PhaseReserving, pending.Phase)
			assert.Zero(t, pending.Balance)
			f.native.reserveBefore, f.native.reserveAfter = nil, nil
			restarted := New(f.db, f.native)
			require.NoError(t, restarted.Ensure(1, 10))
			active := f.status(t)
			assert.Equal(t, pending.RequestID, active.RequestID)
			assert.EqualValues(t, 100, active.Balance)
			assert.Equal(t, initial-100*QuotaPerFen, f.native.available)
			require.NoError(t, restarted.Ensure(1, 10))
			assert.Len(t, f.native.reserves, 2)
			assert.Len(t, f.native.leases, 1)
		})
	}
}

func TestPendingReserveKeepsOriginalPayloadBeforeLargerTarget(t *testing.T) {
	f := newFixture(t)
	f.bind(t)
	initial := f.native.available
	f.native.reserveAfter = errUnavailable
	require.ErrorIs(t, f.c.Ensure(1, 10), errUnavailable)
	pending := f.status(t)
	f.native.reserveAfter = nil
	require.NoError(t, New(f.db, f.native).Ensure(1, 250))
	active := f.status(t)
	assert.EqualValues(t, 250, active.Balance)
	assert.NotEqual(t, pending.RequestID, active.RequestID)
	require.Len(t, f.native.reserves, 3)
	assert.Equal(t, f.native.reserves[0], f.native.reserves[1])
	require.Len(t, f.native.finishes, 1)
	assert.Equal(t, pending.RequestID, f.native.finishes[0].requestID)
	assert.Zero(t, f.native.finishes[0].quota)
	assert.Equal(t, PhaseIdle, f.lease(t, pending.RequestID).Phase)
	assert.Equal(t, initial-250*QuotaPerFen, f.native.available)
}

func failBindingPhase(t *testing.T, db *gorm.DB, phase Phase) {
	t.Helper()
	const name = "escrow-test-fail-binding"
	require.NoError(t, db.Callback().Update().Before("gorm:update").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Table != (Binding{}).TableName() {
			return
		}
		patch, ok := tx.Statement.Dest.(map[string]interface{})
		if ok && patch["phase"] == phase {
			_ = tx.AddError(errors.New("injected binding write failure"))
		}
	}))
	t.Cleanup(func() { require.NoError(t, db.Callback().Update().Remove(name)) })
}

func TestCreditAndActivePhaseRollbackTogetherAfterNativeReserve(t *testing.T) {
	f := newFixture(t)
	f.bind(t)
	failBindingPhase(t, f.db, PhaseActive)
	require.ErrorContains(t, f.c.Ensure(1, 10), "injected binding")
	pending := f.status(t)
	assert.Equal(t, PhaseReserving, pending.Phase)
	assert.Zero(t, pending.Balance)
	assert.Equal(t, PhaseReserving, f.lease(t, pending.RequestID).Phase)
	require.NoError(t, f.db.Callback().Update().Remove("escrow-test-fail-binding"))
	require.NoError(t, New(f.db, f.native).Ensure(1, 10))
	assert.EqualValues(t, 100, f.status(t).Balance)
	assert.Len(t, f.native.leases, 1)
	assert.Equal(t, f.native.reserves[0], f.native.reserves[1])
}

func TestDrainAndSettlementIntentRollbackTogetherBeforeNativeFinish(t *testing.T) {
	f := newFixture(t)
	f.bind(t)
	require.NoError(t, f.c.Ensure(1, 10))
	f.local(t, 70, 0)
	active := f.status(t)
	failBindingPhase(t, f.db, PhaseSettling)
	require.ErrorContains(t, f.c.Release(1), "injected binding")
	assert.Equal(t, active, f.status(t))
	assert.Equal(t, PhaseActive, f.lease(t, active.RequestID).Phase)
	assert.Empty(t, f.native.finishes)
	require.NoError(t, f.db.Callback().Update().Remove("escrow-test-fail-binding"))
	require.NoError(t, f.c.Release(1))
	require.Len(t, f.native.finishes, 1)
	assert.Equal(t, int64(30)*QuotaPerFen, f.native.finishes[0].quota)
}

func TestFinishUncertaintyRetainsDrainedImmutableSettlement(t *testing.T) {
	for _, committed := range []bool{false, true} {
		t.Run(fmt.Sprint(committed), func(t *testing.T) {
			f := newFixture(t)
			f.bind(t)
			initial := f.native.available
			require.NoError(t, f.c.Ensure(1, 10))
			f.local(t, 70, 0)
			if committed {
				f.native.finishAfter = errUnavailable
			} else {
				f.native.finishBefore = errUnavailable
			}
			require.ErrorIs(t, f.c.Release(1), errUnavailable)
			pending := f.status(t)
			assert.Equal(t, PhaseSettling, pending.Phase)
			assert.Zero(t, pending.Balance)
			assert.Equal(t, int64(30)*QuotaPerFen, pending.ActualQuota)
			assert.Equal(t, pending.ActualQuota, f.lease(t, pending.RequestID).ActualQuota)
			f.native.finishBefore, f.native.finishAfter = nil, nil
			require.NoError(t, New(f.db, f.native).Release(1))
			assert.Equal(t, PhaseIdle, f.status(t).Phase)
			require.Len(t, f.native.finishes, 2)
			assert.Equal(t, f.native.finishes[0], f.native.finishes[1])
			assert.Equal(t, initial-30*QuotaPerFen, f.native.available)
		})
	}
}

func TestNativeFinishCommitBeforeIdleAuditWriteReplaysSafely(t *testing.T) {
	f := newFixture(t)
	f.bind(t)
	initial := f.native.available
	require.NoError(t, f.c.Ensure(1, 10))
	f.local(t, 70, 0)
	failBindingPhase(t, f.db, PhaseIdle)
	require.ErrorContains(t, f.c.Release(1), "injected binding")
	pending := f.status(t)
	assert.Equal(t, PhaseSettling, pending.Phase)
	assert.Equal(t, PhaseSettling, f.lease(t, pending.RequestID).Phase)
	assert.True(t, f.native.leases[pending.RequestID].finished)
	require.NoError(t, f.db.Callback().Update().Remove("escrow-test-fail-binding"))
	require.NoError(t, New(f.db, f.native).Release(1))
	assert.Equal(t, PhaseIdle, f.status(t).Phase)
	assert.Equal(t, initial-30*QuotaPerFen, f.native.available)
	assert.Equal(t, f.native.finishes[0], f.native.finishes[1])
}

func TestEnsureDoesNotReplaceLeaseUntilUncertainFinishIsConfirmed(t *testing.T) {
	f := newFixture(t)
	f.bind(t)
	initial := f.native.available
	require.NoError(t, f.c.Ensure(1, 10))
	f.local(t, 70, 0)
	f.native.finishAfter = errUnavailable
	require.ErrorIs(t, f.c.Release(1), errUnavailable)
	pending := f.status(t)
	restarted := New(f.db, f.native)
	require.ErrorIs(t, restarted.Ensure(1, 40), errUnavailable)
	assert.Equal(t, pending.RequestID, f.status(t).RequestID)
	assert.Equal(t, PhaseSettling, f.status(t).Phase)
	assert.Zero(t, f.status(t).Balance)
	assert.Len(t, f.native.reserves, 1)
	f.native.finishAfter = nil
	require.NoError(t, restarted.Ensure(1, 40))
	active := f.status(t)
	assert.NotEqual(t, pending.RequestID, active.RequestID)
	assert.EqualValues(t, 100, active.Balance)
	require.Len(t, f.native.finishes, 3)
	assert.Equal(t, f.native.finishes[0], f.native.finishes[1])
	assert.Equal(t, f.native.finishes[0], f.native.finishes[2])
	assert.Equal(t, initial-130*QuotaPerFen, f.native.available)
}

func TestReleasePendingReserveRefundsWithoutLocalCredit(t *testing.T) {
	f := newFixture(t)
	f.bind(t)
	initial := f.native.available
	f.native.reserveAfter = errUnavailable
	require.ErrorIs(t, f.c.Ensure(1, 10), errUnavailable)
	pending := f.status(t)
	f.native.reserveAfter = nil
	var localWrites int
	require.NoError(t, f.db.Callback().Update().Before("gorm:update").Register("observe-local-credit", func(tx *gorm.DB) {
		if tx.Statement.Table == "user_wallet" {
			localWrites++
		}
	}))
	t.Cleanup(func() { require.NoError(t, f.db.Callback().Update().Remove("observe-local-credit")) })
	require.NoError(t, New(f.db, f.native).Release(1))
	assert.Zero(t, localWrites)
	assert.Equal(t, PhaseIdle, f.status(t).Phase)
	assert.Zero(t, f.status(t).Balance)
	assert.Equal(t, initial, f.native.available)
	assert.Equal(t, f.native.reserves[0], f.native.reserves[1])
	require.Len(t, f.native.finishes, 1)
	assert.Equal(t, pending.RequestID, f.native.finishes[0].requestID)
	assert.Zero(t, f.native.finishes[0].quota)
}

func TestWalletConflictsPreserveDebtRequestAndAudit(t *testing.T) {
	for _, local := range []struct{ balance, gift int64 }{{-1, 0}, {101, 0}, {70, 1}} {
		t.Run(fmt.Sprint(local), func(t *testing.T) {
			f := newFixture(t)
			f.bind(t)
			require.NoError(t, f.c.Ensure(1, 10))
			active := f.status(t)
			f.local(t, local.balance, local.gift)
			require.ErrorIs(t, f.c.Release(1), ErrWalletConflict)
			failed := f.status(t)
			assert.Equal(t, active.RequestID, failed.RequestID)
			assert.Equal(t, PhaseActive, failed.Phase)
			assert.Equal(t, local.balance, failed.Balance)
			assert.Equal(t, local.gift, failed.GiftAmount)
			assert.NotEmpty(t, failed.LastError)
			audit := f.lease(t, active.RequestID)
			assert.Equal(t, PhaseActive, audit.Phase)
			assert.NotEmpty(t, audit.LastError)
			assert.Empty(t, f.native.finishes)
			require.ErrorIs(t, f.c.Ensure(1, 10), ErrWalletConflict)
			assert.Len(t, f.native.reserves, 1)
		})
	}
}

func TestLateDebtAfterDrainBlocksReplayWithoutOverHoldCharge(t *testing.T) {
	f := newFixture(t)
	f.bind(t)
	require.NoError(t, f.c.Ensure(1, 10))
	f.local(t, 70, 0)
	f.native.finishHook = func(nativeCall) { f.local(t, -5, 0) }
	require.ErrorIs(t, f.c.Release(1), ErrWalletConflict)
	pending := f.status(t)
	assert.Equal(t, PhaseSettling, pending.Phase)
	assert.EqualValues(t, -5, pending.Balance)
	assert.Equal(t, int64(30)*QuotaPerFen, pending.ActualQuota)
	assert.NotEmpty(t, f.lease(t, pending.RequestID).LastError)
	f.native.finishHook = nil
	require.ErrorIs(t, New(f.db, f.native).Release(1), ErrWalletConflict)
	require.Len(t, f.native.finishes, 1)
	assert.LessOrEqual(t, f.native.finishes[0].quota, pending.HeldMinor*QuotaPerFen)
}

func TestLeaseAuditConflictsBlockNativeAndLocalMoneyChanges(t *testing.T) {
	for _, tc := range []struct {
		name   string
		phase  Phase
		remove bool
	}{
		{"pending hold mismatch", PhaseReserving, false},
		{"active receipt missing", PhaseActive, true},
		{"active hold mismatch", PhaseActive, false},
		{"settlement hold mismatch", PhaseSettling, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.bind(t)
			if tc.phase == PhaseReserving {
				f.native.reserveAfter = errUnavailable
				require.ErrorIs(t, f.c.Ensure(1, 10), errUnavailable)
				f.native.reserveAfter = nil
			} else {
				require.NoError(t, f.c.Ensure(1, 10))
			}
			if tc.phase == PhaseSettling {
				f.local(t, 70, 0)
				f.native.finishBefore = errUnavailable
				require.ErrorIs(t, f.c.Release(1), errUnavailable)
				f.native.finishBefore = nil
			}
			before := f.status(t)
			if tc.remove {
				require.NoError(t, f.db.Where("request_id = ?", before.RequestID).Delete(&LeaseAudit{}).Error)
			} else {
				require.NoError(t, f.db.Model(&LeaseAudit{}).Where("request_id = ?", before.RequestID).
					Update("held_minor", before.HeldMinor+1).Error)
			}
			reserveCalls, finishCalls, available := len(f.native.reserves), len(f.native.finishes), f.native.available
			require.ErrorIs(t, f.c.Ensure(1, 10), ErrBindingConflict)
			require.ErrorIs(t, f.c.Release(1), ErrBindingConflict)
			after := f.status(t)
			assert.Equal(t, before.Phase, after.Phase)
			assert.Equal(t, before.RequestID, after.RequestID)
			assert.Equal(t, before.HeldMinor, after.HeldMinor)
			assert.Equal(t, before.ActualQuota, after.ActualQuota)
			assert.Equal(t, before.Balance, after.Balance)
			assert.NotEmpty(t, after.LastError)
			assert.Len(t, f.native.reserves, reserveCalls)
			assert.Len(t, f.native.finishes, finishCalls)
			assert.Equal(t, available, f.native.available)
			if !tc.remove {
				audit := f.lease(t, before.RequestID)
				assert.Equal(t, before.HeldMinor+1, audit.HeldMinor)
				assert.NotEmpty(t, audit.LastError)
			}
		})
	}
}

func TestConcurrentEnsureCreditsOneLeaseOnce(t *testing.T) {
	f := newFixture(t)
	f.bind(t)
	start := make(chan struct{})
	results := make(chan error, 2)
	var workers sync.WaitGroup
	for range 2 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			results <- f.c.Ensure(1, 10)
		}()
	}
	close(start)
	workers.Wait()
	close(results)
	for err := range results {
		require.NoError(t, err)
	}
	assert.EqualValues(t, 100, f.status(t).Balance)
	assert.Len(t, f.native.reserves, 1)
	assert.Len(t, f.native.leases, 1)
}

func TestNativeAvailabilityFailureDoesNotCreateLease(t *testing.T) {
	f := newFixture(t)
	f.bind(t)
	f.native.availableErr = errUnavailable
	require.ErrorIs(t, f.c.Ensure(1, 10), errUnavailable)
	assert.Equal(t, PhaseIdle, f.status(t).Phase)
	assert.Empty(t, f.native.reserves)
	var count int64
	require.NoError(t, f.db.Model(&LeaseAudit{}).Count(&count).Error)
	assert.Zero(t, count)
}

func TestBindingRequiresNativeWalletBoundaryApproval(t *testing.T) {
	f := newFixture(t)
	pending := errors.New("native order activation pending")
	f.c.SetWalletBoundary(func(tx *gorm.DB, ppID int64) (func() error, error) {
		return nil, pending
	})
	require.ErrorIs(t, f.c.Bind(1, 42), pending)
	var count int64
	require.NoError(t, f.db.Model(&Binding{}).Count(&count).Error)
	assert.Zero(t, count)
	assert.Empty(t, f.native.reserves)
	flushed := false
	f.c.SetWalletBoundary(func(tx *gorm.DB, ppID int64) (func() error, error) {
		return func() error { flushed = true; return nil }, nil
	})
	require.NoError(t, f.c.Bind(1, 42))
	assert.True(t, flushed)
	assert.Equal(t, PhaseIdle, f.status(t).Phase)
}

func TestZeroBalanceDrainStillWaitsForNativeOrderActivation(t *testing.T) {
	f := newFixture(t)
	f.bind(t)
	require.NoError(t, f.c.Ensure(1, 10))
	f.local(t, 0, 0)
	before := f.status(t)
	pending := errors.New("native order activation pending")
	f.c.SetWalletBoundary(func(tx *gorm.DB, ppID int64) (func() error, error) {
		return nil, pending
	})
	require.ErrorIs(t, f.c.Release(1), pending)
	assert.Equal(t, PhaseActive, f.status(t).Phase)
	assert.Equal(t, before.RequestID, f.status(t).RequestID)
	assert.Empty(t, f.native.finishes)
	f.c.SetWalletBoundary(func(tx *gorm.DB, ppID int64) (func() error, error) {
		return nil, nil
	})
	require.NoError(t, f.c.Release(1))
	assert.Equal(t, PhaseIdle, f.status(t).Phase)
	require.Len(t, f.native.finishes, 1)
	assert.Equal(t, before.HeldMinor*QuotaPerFen, f.native.finishes[0].quota)
}

func TestCreditCacheFailureRecoversWithoutAnotherMoneyMovement(t *testing.T) {
	f := newFixture(t)
	f.bind(t)
	failed := errors.New("native cache unavailable")
	f.c.SetWalletBoundary(func(tx *gorm.DB, ppID int64) (func() error, error) {
		return func() error { return failed }, nil
	})
	require.ErrorIs(t, f.c.Ensure(1, 1), failed)
	active := f.status(t)
	assert.Equal(t, PhaseActive, active.Phase)
	assert.EqualValues(t, 100, active.Balance)
	assert.NotEmpty(t, active.LastError)
	restarted := New(f.db, f.native)
	flushed := false
	restarted.SetWalletBoundary(func(tx *gorm.DB, ppID int64) (func() error, error) {
		return func() error { flushed = true; return nil }, nil
	})
	require.NoError(t, restarted.Ensure(1, 1))
	assert.True(t, flushed)
	assert.Empty(t, f.status(t).LastError)
	assert.Equal(t, active.RequestID, f.status(t).RequestID)
	assert.EqualValues(t, 100, f.status(t).Balance)
	assert.Len(t, f.native.reserves, 1)
	assert.Empty(t, f.native.finishes)
}

func TestPostgresEmitsRowLocksAndQuotedWalletPredicates(t *testing.T) {
	f := newFixture(t)
	pool, err := f.db.DB()
	require.NoError(t, err)
	// SQL-generation only: no PostgreSQL server, connection or mutation.
	pg, err := gorm.Open(postgres.New(postgres.Config{Conn: pool}), &gorm.Config{
		DryRun: true, DisableAutomaticPing: true, SkipDefaultTransaction: true,
		Logger: logger.Default.LogMode(logger.Silent),
	})
	require.NoError(t, err)
	binding := lock(pg).Where("ppanel_id = ?", 1).First(&Binding{})
	assert.NoError(t, binding.Error)
	assert.Contains(t, binding.Statement.SQL.String(), `FROM "ppanel_newapi_wallet_bindings"`)
	assert.Contains(t, binding.Statement.SQL.String(), "FOR UPDATE")
	local := lock(pg).Where("user_id = ?", 1).First(&wallet{})
	assert.NoError(t, local.Error)
	assert.Contains(t, local.Statement.SQL.String(), `FROM "user_wallet"`)
	assert.Contains(t, local.Statement.SQL.String(), "FOR UPDATE")
	update := pg.Model(&wallet{}).Where("user_id = ? AND balance = ? AND gift_amount = ?", 1, int64(70), int64(0)).
		Update("balance", 0)
	assert.NoError(t, update.Error)
	assert.Contains(t, update.Statement.SQL.String(), `UPDATE "user_wallet" SET "balance"=$1`)
	assert.Equal(t, []interface{}{0, 1, int64(70), int64(0)}, update.Statement.Vars)
	// The same lock helper must not emit unsupported syntax on SQLite.
	lite := lock(f.db.Session(&gorm.Session{DryRun: true})).Where("user_id = ?", 1).First(&wallet{})
	assert.NotContains(t, lite.Statement.SQL.String(), "FOR UPDATE")
}
