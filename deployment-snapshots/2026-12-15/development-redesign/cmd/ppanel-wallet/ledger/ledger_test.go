package ledger

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/alicebob/miniredis/v2"
	"github.com/glebarez/sqlite"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type fixture struct {
	db      *gorm.DB
	service *Service
	user    model.User
}

func newFixture(t *testing.T, quota int) fixture {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:ppanel-wallet-ledger-tests?mode=memory&cache=shared"),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	oldDB, oldRedis, oldRDB := model.DB, common.RedisEnabled, common.RDB
	oldBatch := common.BatchUpdateEnabled
	oldMain, oldLog := common.MainDatabaseType(), common.LogDatabaseType()
	model.DB, common.RedisEnabled, common.BatchUpdateEnabled = db, false, false
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	t.Cleanup(func() {
		model.DB, common.RedisEnabled, common.RDB = oldDB, oldRedis, oldRDB
		common.BatchUpdateEnabled = oldBatch
		common.SetDatabaseTypes(oldMain, oldLog)
		require.NoError(t, pool.Close())
	})
	// Test-only native schema; production Initialize must never migrate these.
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.WalletPreConsumeRecord{}))
	require.NoError(t, Initialize(db))
	service, err := New(db)
	require.NoError(t, err)
	user := model.User{
		Username: "vpn-wallet-test", Password: "unused", AffCode: "vpn-wallet-test",
		Status: common.UserStatusEnabled, AuthVersion: 1, Quota: quota,
	}
	require.NoError(t, db.Create(&user).Error)
	return fixture{db: db, service: service, user: user}
}

func (f fixture) balance(t *testing.T) model.WalletBalance {
	t.Helper()
	balance, err := model.GetWalletBalance(f.user.Id)
	require.NoError(t, err)
	return balance
}

func (f fixture) redis(t *testing.T) *miniredis.Miniredis {
	t.Helper()
	server := miniredis.RunT(t)
	common.RedisEnabled = true
	common.RDB = redis.NewClient(&redis.Options{Addr: server.Addr(), MaxRetries: -1})
	client := common.RDB
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	return server
}

func TestInitializeOnlyCreatesOwnTable(t *testing.T) {
	f := newFixture(t, 1000)
	require.NoError(t, f.db.Migrator().DropTable(&operation{}))
	type schema struct {
		Name string
		SQL  string
	}
	var before, after []schema
	require.NoError(t, f.db.Raw("SELECT name, sql FROM sqlite_master WHERE type = 'table' ORDER BY name").Scan(&before).Error)
	require.NoError(t, Initialize(f.db))
	require.NoError(t, Initialize(f.db))
	require.NoError(t, f.db.Raw("SELECT name, sql FROM sqlite_master WHERE type = 'table' AND name <> ? ORDER BY name",
		operation{}.TableName()).Scan(&after).Error)
	assert.Equal(t, before, after)
	assert.Same(t, f.db, model.DB)
	assert.ErrorIs(t, Initialize(nil), ErrInvalidInput)
	_, err := New(nil)
	assert.ErrorIs(t, err, ErrInvalidInput)
	other, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	pool, err := other.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	_, err = New(other)
	assert.ErrorIs(t, err, ErrInvalidInput)
}

func TestReserveSettleReplaySurvivesNativeCleanup(t *testing.T) {
	f := newFixture(t, 1000)
	first, err := f.service.Reserve("vpn-charge", f.user.Id, 100)
	require.NoError(t, err)
	assert.Equal(t, StatusReserved, first.Status)
	assert.Nil(t, first.ActualQuota)
	assert.NotEqual(t, first.RequestID, first.WalletRequestID)
	assert.Len(t, first.WalletRequestID, 64)
	assert.Equal(t, model.WalletBalance{Quota: 900, SettledQuota: 1000, PendingQuota: 100, PendingRequestCount: 1}, f.balance(t))
	again, err := f.service.Reserve("vpn-charge", f.user.Id, 100)
	require.NoError(t, err)
	assert.Equal(t, first, again)
	final, err := f.service.Finish("vpn-charge", f.user.Id, 70)
	require.NoError(t, err)
	assert.Equal(t, StatusSettled, final.Status)
	require.NotNil(t, final.ActualQuota)
	assert.EqualValues(t, 70, *final.ActualQuota)
	require.NoError(t, f.db.Model(&model.WalletPreConsumeRecord{}).
		Where("request_id = ?", first.WalletRequestID).Update("updated_at", 1).Error)
	deleted, err := model.CleanupWalletPreConsumeRecords(1)
	require.NoError(t, err)
	assert.EqualValues(t, 1, deleted)
	restarted, err := New(f.db.Session(&gorm.Session{NewDB: true}))
	require.NoError(t, err)
	again, err = restarted.Reserve("vpn-charge", f.user.Id, 100)
	require.NoError(t, err)
	assert.Equal(t, final, again)
	again, err = restarted.Finish("vpn-charge", f.user.Id, 70)
	require.NoError(t, err)
	assert.Equal(t, final, again)
	_, err = restarted.Finish("vpn-charge", f.user.Id, 71)
	assert.ErrorIs(t, err, ErrConflict)
	_, err = restarted.Reserve("vpn-charge", f.user.Id, 101)
	assert.ErrorIs(t, err, ErrConflict)
	_, err = restarted.Get("vpn-charge", f.user.Id+1)
	assert.ErrorIs(t, err, ErrConflict)
	assert.Equal(t, model.WalletBalance{Quota: 930, SettledQuota: 930}, f.balance(t))
}

func TestRefundAndGiftedQuota(t *testing.T) {
	f := newFixture(t, 1000)
	// There are no top-up or payment tables: all wallet quota is eligible.
	_, err := f.service.Reserve("vpn-gift", f.user.Id, 1000)
	require.NoError(t, err)
	_, err = f.service.Finish("vpn-gift", f.user.Id, 1001)
	assert.ErrorIs(t, err, ErrInvalidInput)
	final, err := f.service.Finish("vpn-gift", f.user.Id, 0)
	require.NoError(t, err)
	assert.Equal(t, StatusRefunded, final.Status)
	require.NotNil(t, final.ActualQuota)
	assert.Zero(t, *final.ActualQuota)
	_, err = f.service.Finish("vpn-gift", f.user.Id, 1)
	assert.ErrorIs(t, err, ErrConflict)
	require.NoError(t, f.db.Delete(&f.user).Error)
	again, err := f.service.Reserve("vpn-gift", f.user.Id, 1000)
	require.NoError(t, err)
	assert.Equal(t, final, again)
	again, err = f.service.Finish("vpn-gift", f.user.Id, 0)
	require.NoError(t, err)
	assert.Equal(t, final, again)
}

func TestBigintQuotaDoesNotTruncateToRequestInt32(t *testing.T) {
	f := newFixture(t, int(MaxQuota))
	reserved, err := f.service.Reserve("vpn-bigint", f.user.Id, MaxQuota)
	require.NoError(t, err)
	assert.Equal(t, MaxQuota, reserved.Quota)
	assert.Zero(t, f.balance(t).Quota)
	final, err := f.service.Finish("vpn-bigint", f.user.Id, MaxQuota-1)
	require.NoError(t, err)
	require.NotNil(t, final.ActualQuota)
	assert.Equal(t, MaxQuota-1, *final.ActualQuota)
	assert.EqualValues(t, 1, f.balance(t).Quota)
}

func TestBadInputsNeverCreateOperations(t *testing.T) {
	f := newFixture(t, 1000)
	for _, id := range []string{"", "vpn-", "other-id", "VPN-id", "vpn-with space", "vpn-\n", "vpn-" + strings.Repeat("x", 61)} {
		_, err := f.service.Reserve(id, f.user.Id, 1)
		assert.ErrorIs(t, err, ErrInvalidInput, id)
	}
	for _, quota := range []int64{-1, 0, MaxQuota + 1} {
		_, err := f.service.Reserve("vpn-bad", f.user.Id, quota)
		assert.ErrorIs(t, err, ErrInvalidInput)
	}
	_, err := f.service.Reserve("vpn-bad", 0, 1)
	assert.ErrorIs(t, err, ErrInvalidInput)
	_, err = f.service.Finish("vpn-bad", f.user.Id, -1)
	assert.ErrorIs(t, err, ErrInvalidInput)
	_, err = f.service.Finish("vpn-bad", f.user.Id, MaxQuota+1)
	assert.ErrorIs(t, err, ErrInvalidInput)
	_, err = f.service.Finish("vpn-missing", f.user.Id, 0)
	assert.ErrorIs(t, err, ErrNotFound)
	_, err = f.service.GetBalance(0)
	assert.ErrorIs(t, err, ErrInvalidInput)
	var count int64
	require.NoError(t, f.db.Model(&operation{}).Count(&count).Error)
	assert.Zero(t, count)
	assert.EqualValues(t, 1000, f.balance(t).Quota)
	_, err = f.service.Reserve("vpn-"+strings.Repeat("x", 60), f.user.Id, MaxQuota)
	assert.ErrorIs(t, err, ErrInsufficientQuota, "64-byte IDs and maximum quota are valid inputs")
}

func TestInsufficientIsDefiniteAndRetryKeepsPayload(t *testing.T) {
	f := newFixture(t, 100)
	_, err := f.service.Reserve("vpn-poor", f.user.Id, 101)
	require.ErrorIs(t, err, ErrInsufficientQuota)
	assert.Equal(t, model.WalletBalance{Quota: 100, SettledQuota: 100}, f.balance(t))
	pending, err := f.service.Get("vpn-poor", f.user.Id)
	require.NoError(t, err)
	assert.Equal(t, StatusReserving, pending.Status)
	_, err = f.service.Finish("vpn-poor", f.user.Id, 0)
	assert.ErrorIs(t, err, ErrNotReserved)
	_, err = f.service.Reserve("vpn-poor", f.user.Id, 100)
	assert.ErrorIs(t, err, ErrConflict)
	require.NoError(t, model.IncreaseUserQuota(f.user.Id, 1, true))
	_, err = f.service.Reserve("vpn-poor", f.user.Id, 101)
	require.NoError(t, err)
	assert.EqualValues(t, 0, f.balance(t).Quota)
}

func TestNewReservesDenyDisabledAndDeletedAccounts(t *testing.T) {
	for _, state := range []string{"disabled", "deleted", "missing"} {
		t.Run(state, func(t *testing.T) {
			f := newFixture(t, 1000)
			switch state {
			case "disabled":
				require.NoError(t, f.db.Model(&f.user).Update("status", common.UserStatusDisabled).Error)
			case "deleted":
				require.NoError(t, f.db.Delete(&f.user).Error)
			case "missing":
				require.NoError(t, f.db.Unscoped().Delete(&f.user).Error)
			}
			_, err := f.service.Reserve("vpn-denied", f.user.Id, 100)
			assert.ErrorIs(t, err, ErrAccountUnavailable)
			_, err = f.service.GetBalance(f.user.Id)
			assert.ErrorIs(t, err, ErrAccountUnavailable)
			var count int64
			require.NoError(t, f.db.Model(&operation{}).Count(&count).Error)
			assert.Zero(t, count)
		})
	}
}

func TestNativeRequestNamespaceAndCollision(t *testing.T) {
	f := newFixture(t, 1000)
	ok, err := model.PreConsumeWalletQuota("vpn-shared", f.user.Id, 100)
	require.NoError(t, err)
	require.True(t, ok)
	receipt, err := f.service.Reserve("vpn-shared", f.user.Id, 100)
	require.NoError(t, err)
	assert.NotEqual(t, "vpn-shared", receipt.WalletRequestID)
	_, err = f.service.Reserve("vpn-Shared", f.user.Id, 100)
	require.NoError(t, err, "case-sensitive external IDs stay distinct on all SQL collations")
	ok, err = model.PreConsumeWalletQuota(walletRequestID("vpn-collision"), f.user.Id, 100)
	require.NoError(t, err)
	require.True(t, ok)
	_, err = f.service.Reserve("vpn-collision", f.user.Id, 100)
	assert.ErrorIs(t, err, ErrConflict)
	_, err = f.service.Get("vpn-collision", f.user.Id)
	assert.ErrorIs(t, err, ErrNotFound, "failed ownership claim must roll back")
	assert.EqualValues(t, 600, f.balance(t).Quota)
}

func failAuditStatus(t *testing.T, db *gorm.DB, status Status) {
	t.Helper()
	const name = "vpn-test-fail-audit"
	require.NoError(t, db.Callback().Update().Before("gorm:update").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Table != (operation{}).TableName() {
			return
		}
		values, ok := tx.Statement.Dest.(map[string]interface{})
		if ok && values["status"] == status {
			_ = tx.AddError(errors.New("injected audit write failure"))
		}
	}))
	t.Cleanup(func() { require.NoError(t, db.Callback().Update().Remove(name)) })
}

func TestReserveCrashAfterNativeCommitRecoversWithoutDoubleDebit(t *testing.T) {
	f := newFixture(t, 1000)
	failAuditStatus(t, f.db, StatusReserved)
	_, err := f.service.Reserve("vpn-reserve-crash", f.user.Id, 100)
	require.ErrorContains(t, err, "injected audit")
	assert.NotErrorIs(t, err, ErrInsufficientQuota, "a committed hold must never look like a definite denial")
	assert.EqualValues(t, 900, f.balance(t).Quota)
	state, err := f.service.Get("vpn-reserve-crash", f.user.Id)
	require.NoError(t, err)
	assert.Equal(t, StatusReserving, state.Status)
	require.NoError(t, f.db.Callback().Update().Remove("vpn-test-fail-audit"))
	restarted, err := New(f.db)
	require.NoError(t, err)
	state, err = restarted.Reserve("vpn-reserve-crash", f.user.Id, 100)
	require.NoError(t, err)
	assert.Equal(t, StatusReserved, state.Status)
	assert.Equal(t, model.WalletBalance{Quota: 900, SettledQuota: 1000, PendingQuota: 100, PendingRequestCount: 1}, f.balance(t))
}

func TestFinishCrashRecoversImmutableReceipt(t *testing.T) {
	for _, actual := range []int64{0, 70, 100} {
		t.Run(fmt.Sprint(actual), func(t *testing.T) {
			f := newFixture(t, 1000)
			_, err := f.service.Reserve("vpn-finish-crash", f.user.Id, 100)
			require.NoError(t, err)
			target := StatusSettled
			if actual == 0 {
				target = StatusRefunded
			}
			failAuditStatus(t, f.db, target)
			_, err = f.service.Finish("vpn-finish-crash", f.user.Id, actual)
			require.ErrorContains(t, err, "injected audit")
			state, err := f.service.Get("vpn-finish-crash", f.user.Id)
			require.NoError(t, err)
			assert.Equal(t, StatusFinishing, state.Status)
			require.NotNil(t, state.ActualQuota)
			assert.Equal(t, actual, *state.ActualQuota)
			_, err = f.service.Finish("vpn-finish-crash", f.user.Id, (actual+1)%101)
			assert.ErrorIs(t, err, ErrConflict)
			require.NoError(t, f.db.Callback().Update().Remove("vpn-test-fail-audit"))
			restarted, err := New(f.db)
			require.NoError(t, err)
			state, err = restarted.Finish("vpn-finish-crash", f.user.Id, actual)
			require.NoError(t, err)
			assert.Equal(t, target, state.Status)
			assert.Equal(t, model.WalletBalance{Quota: 1000 - actual, SettledQuota: 1000 - actual}, f.balance(t))
		})
	}
}

func TestMissingNativeReceiptNeverRecreatesOrGuessesCharge(t *testing.T) {
	f := newFixture(t, 1000)
	first, err := f.service.Reserve("vpn-cleanup-window", f.user.Id, 100)
	require.NoError(t, err)
	failAuditStatus(t, f.db, StatusSettled)
	_, err = f.service.Finish("vpn-cleanup-window", f.user.Id, 70)
	require.ErrorContains(t, err, "injected audit")
	require.NoError(t, f.db.Callback().Update().Remove("vpn-test-fail-audit"))
	require.NoError(t, f.db.Model(&model.WalletPreConsumeRecord{}).
		Where("request_id = ?", first.WalletRequestID).Update("updated_at", 1).Error)
	deleted, err := model.CleanupWalletPreConsumeRecords(1)
	require.NoError(t, err)
	require.EqualValues(t, 1, deleted)
	_, err = f.service.Finish("vpn-cleanup-window", f.user.Id, 70)
	assert.ErrorIs(t, err, ErrReconciliationRequired)
	state, err := f.service.Reserve("vpn-cleanup-window", f.user.Id, 100)
	require.NoError(t, err)
	assert.Equal(t, StatusFinishing, state.Status)
	assert.Equal(t, model.WalletBalance{Quota: 930, SettledQuota: 930}, f.balance(t))
	var count int64
	require.NoError(t, f.db.Model(&model.WalletPreConsumeRecord{}).Count(&count).Error)
	assert.Zero(t, count)
}

func TestNativeFailureKeepsIntentAndRollsBackWallet(t *testing.T) {
	for _, phase := range []string{"reserve", "finish"} {
		t.Run(phase, func(t *testing.T) {
			f := newFixture(t, 1000)
			if phase == "finish" {
				_, err := f.service.Reserve("vpn-native-fail", f.user.Id, 100)
				require.NoError(t, err)
			}
			injected := errors.New("injected native failure")
			fail := func(tx *gorm.DB) {
				if tx.Statement.Table == "wallet_pre_consume_records" {
					_ = tx.AddError(injected)
				}
			}
			if phase == "reserve" {
				require.NoError(t, f.db.Callback().Create().Before("gorm:create").Register("vpn-native-fail", fail))
				_, err := f.service.Reserve("vpn-native-fail", f.user.Id, 100)
				require.ErrorIs(t, err, injected)
				assert.NotErrorIs(t, err, ErrInsufficientQuota)
				assert.EqualValues(t, 1000, f.balance(t).Quota)
				require.NoError(t, f.db.Callback().Create().Remove("vpn-native-fail"))
				_, err = f.service.Reserve("vpn-native-fail", f.user.Id, 100)
				require.NoError(t, err)
			} else {
				require.NoError(t, f.db.Callback().Update().Before("gorm:update").Register("vpn-native-fail", fail))
				_, err := f.service.Finish("vpn-native-fail", f.user.Id, 70)
				require.ErrorIs(t, err, injected)
				assert.EqualValues(t, 900, f.balance(t).Quota)
				_, err = f.service.Finish("vpn-native-fail", f.user.Id, 71)
				assert.ErrorIs(t, err, ErrConflict)
				require.NoError(t, f.db.Callback().Update().Remove("vpn-native-fail"))
				_, err = f.service.Finish("vpn-native-fail", f.user.Id, 70)
				require.NoError(t, err)
				assert.EqualValues(t, 930, f.balance(t).Quota)
			}
		})
	}
}

func TestConcurrentReplaysDoNotDoubleDebitOrRefund(t *testing.T) {
	f := newFixture(t, 1000)
	other, err := New(f.db.Session(&gorm.Session{NewDB: true}))
	require.NoError(t, err)
	for _, phase := range []string{"reserve", "refund"} {
		start := make(chan struct{})
		results := make(chan error, 2)
		var workers sync.WaitGroup
		for _, service := range []*Service{f.service, other} {
			workers.Add(1)
			go func(service *Service) {
				defer workers.Done()
				<-start
				var err error
				if phase == "reserve" {
					_, err = service.Reserve("vpn-parallel", f.user.Id, 100)
				} else {
					_, err = service.Finish("vpn-parallel", f.user.Id, 0)
				}
				results <- err
			}(service)
		}
		close(start)
		workers.Wait()
		close(results)
		for err := range results {
			require.NoError(t, err, phase)
		}
		if phase == "reserve" {
			assert.EqualValues(t, 900, f.balance(t).Quota)
		} else {
			assert.EqualValues(t, 1000, f.balance(t).Quota)
		}
	}
}

func TestConcurrentConflictingFinishOnlyAppliesWinningAmount(t *testing.T) {
	f := newFixture(t, 1000)
	_, err := f.service.Reserve("vpn-final-conflict", f.user.Id, 100)
	require.NoError(t, err)
	type result struct {
		receipt Receipt
		err     error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	for _, actual := range []int64{0, 70} {
		go func(actual int64) {
			<-start
			receipt, err := f.service.Finish("vpn-final-conflict", f.user.Id, actual)
			results <- result{receipt: receipt, err: err}
		}(actual)
	}
	close(start)
	var winner Receipt
	var conflicts int
	for range 2 {
		got := <-results
		if got.err == nil {
			winner = got.receipt
		} else {
			require.ErrorIs(t, got.err, ErrConflict)
			conflicts++
		}
	}
	assert.Equal(t, 1, conflicts)
	require.NotNil(t, winner.ActualQuota)
	assert.Equal(t, int64(1000)-*winner.ActualQuota, f.balance(t).Quota)
}

func TestBalanceUsesDatabaseRegardlessOfCachedQuota(t *testing.T) {
	f := newFixture(t, 1000)
	f.redis(t)
	_, err := model.GetUserCache(f.user.Id)
	require.NoError(t, err)
	key := fmt.Sprintf("user:%d", f.user.Id)
	for _, cached := range []int64{1200, 800, -5} {
		require.NoError(t, common.RDB.HSet(t.Context(), key, "Quota", cached).Err())
		balance, err := f.service.GetBalance(f.user.Id)
		require.NoError(t, err)
		assert.EqualValues(t, 1000, balance.AvailableQuota)
		assert.EqualValues(t, 1000, balance.Quota)
	}
	require.NoError(t, f.db.Model(&f.user).Update("status", common.UserStatusDisabled).Error)
	_, err = f.service.GetBalance(f.user.Id)
	assert.ErrorIs(t, err, ErrAccountUnavailable, "cached enabled status cannot override the database")
}

func TestRedisEnabledReservationsRefundsAndFinalReplays(t *testing.T) {
	f := newFixture(t, 1000)
	_, err := f.service.Reserve("vpn-pending", f.user.Id, 100)
	require.NoError(t, err)
	_, err = f.service.Reserve("vpn-final", f.user.Id, 100)
	require.NoError(t, err)
	final, err := f.service.Finish("vpn-final", f.user.Id, 70)
	require.NoError(t, err)
	f.redis(t)
	_, err = f.service.Reserve("vpn-redis", f.user.Id, 100)
	require.NoError(t, err)
	_, err = f.service.Finish("vpn-pending", f.user.Id, 0)
	require.NoError(t, err)
	state, err := f.service.Get("vpn-pending", f.user.Id)
	require.NoError(t, err)
	assert.Equal(t, StatusRefunded, state.Status)
	assert.EqualValues(t, 0, *state.ActualQuota)
	again, err := f.service.Finish("vpn-final", f.user.Id, 70)
	require.NoError(t, err)
	assert.Equal(t, final, again)
	assert.EqualValues(t, 830, f.balance(t).Quota)
}

type redisBeforeHook struct {
	before func(context.Context, redis.Cmder) error
	after  func(context.Context, redis.Cmder) error
}

func (h redisBeforeHook) BeforeProcess(ctx context.Context, cmd redis.Cmder) (context.Context, error) {
	if h.before == nil {
		return ctx, nil
	}
	return ctx, h.before(ctx, cmd)
}
func (h redisBeforeHook) AfterProcess(ctx context.Context, cmd redis.Cmder) error {
	if h.after != nil {
		return h.after(ctx, cmd)
	}
	return nil
}
func (redisBeforeHook) BeforeProcessPipeline(ctx context.Context, _ []redis.Cmder) (context.Context, error) {
	return ctx, nil
}
func (redisBeforeHook) AfterProcessPipeline(context.Context, []redis.Cmder) error { return nil }

func TestNativePreconsumeRejectsSpendFromStaleHydration(t *testing.T) {
	f := newFixture(t, 100)
	server := f.redis(t)
	_, err := model.GetUserCache(f.user.Id)
	require.NoError(t, err)
	ok, err := model.PreConsumeWalletQuota("vpn-native-first", f.user.Id, 80)
	require.NoError(t, err)
	require.True(t, ok)
	server.HSet(fmt.Sprintf("user:%d", f.user.Id), "Quota", "100")
	assert.EqualValues(t, 20, f.balance(t).Quota)
	cached, err := model.GetUserQuota(f.user.Id, false)
	require.NoError(t, err)
	assert.Equal(t, 20, cached)
	ok, err = model.PreConsumeWalletQuota("vpn-native-second", f.user.Id, 80)
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Equal(t, model.WalletBalance{Quota: 20, SettledQuota: 100, PendingQuota: 80, PendingRequestCount: 1}, f.balance(t))
}

func TestNativeRefundDuringCacheHydrationNeverDoubleCredits(t *testing.T) {
	f := newFixture(t, 100)
	server := f.redis(t)
	ok, err := model.PreConsumeWalletQuota("vpn-native-race", f.user.Id, 80)
	require.NoError(t, err)
	require.True(t, ok)
	assert.EqualValues(t, 20, f.balance(t).Quota)
	var intercepted atomic.Bool
	common.RDB.AddHook(redisBeforeHook{before: func(ctx context.Context, cmd redis.Cmder) error {
		if cmd.Name() != "del" || !intercepted.CompareAndSwap(false, true) {
			return nil
		}
		// Native SQL has committed the refund, but its Redis increment has
		// not run. Eviction and an unrelated reader refill the committed 100.
		server.Del(fmt.Sprintf("user:%d", f.user.Id))
		cached, err := model.GetUserCache(f.user.Id)
		if err != nil {
			return err
		}
		if cached.Quota != 100 {
			return fmt.Errorf("unexpected hydrated quota: %d", cached.Quota)
		}
		return nil
	}})
	require.NoError(t, model.RefundWalletPreConsume("vpn-native-race", f.user.Id))
	require.True(t, intercepted.Load())
	cached, err := model.GetUserQuota(f.user.Id, false)
	require.NoError(t, err)
	assert.Equal(t, 100, cached, "a cache refill must not receive the refund twice")
	assert.EqualValues(t, 100, f.balance(t).Quota)
	ok, err = model.PreConsumeWalletQuota("vpn-native-overdraw", f.user.Id, 150)
	require.NoError(t, err)
	assert.False(t, ok)
	assert.EqualValues(t, 100, f.balance(t).Quota)
	_, err = f.service.Reserve("vpn-redis-after-refund", f.user.Id, 1)
	require.NoError(t, err)
}
