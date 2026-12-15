package model

import (
	"fmt"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Opt-in verification creates its own schema, never users or holds in public.
func TestWalletPostgresConcurrentReservationAndRefund(t *testing.T) {
	dsn := os.Getenv("WALLET_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("WALLET_TEST_POSTGRES_DSN is not set")
	}
	parsed, err := url.Parse(dsn)
	require.NoError(t, err)
	require.Contains(t, []string{"postgres", "postgresql"}, parsed.Scheme)
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	adminPool, err := admin.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, adminPool.Close()) })
	schema := fmt.Sprintf("wallet_verify_%d", time.Now().UnixNano())
	require.NoError(t, admin.Exec(`CREATE SCHEMA "`+schema+`"`).Error)
	t.Cleanup(func() {
		require.NoError(t, admin.Exec(`DROP SCHEMA "`+schema+`" CASCADE`).Error)
	})
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	isolated, err := gorm.Open(postgres.Open(parsed.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := isolated.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(4)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	var searchPath string
	require.NoError(t, isolated.Raw("SHOW search_path").Scan(&searchPath).Error)
	require.Equal(t, schema, searchPath)
	oldDB := DB
	oldMain, oldLog := common.MainDatabaseType(), common.LogDatabaseType()
	DB = isolated
	common.SetMainDatabaseType(common.DatabaseTypePostgreSQL)
	initCol()
	t.Cleanup(func() {
		DB = oldDB
		common.SetDatabaseTypes(oldMain, oldLog)
		initCol()
	})
	resetBatchUpdateTestState(t)
	useUserCacheMiniRedis(t)
	common.BatchUpdateEnabled = true
	require.NoError(t, isolated.AutoMigrate(&User{}, &WalletPreConsumeRecord{}))
	user := createReserveTestUser(t, 100)
	require.NoError(t, populateUserCache(user))
	require.NoError(t, common.RDB.HSet(t.Context(), fmt.Sprintf("user:%d", user.Id), "Quota", 1000).Err())

	type result struct {
		id       string
		reserved bool
		err      error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	for _, id := range []string{"vpn-postgres-hold", "ai-postgres-hold"} {
		go func(id string) {
			<-start
			ok, err := PreConsumeWalletQuota(id, user.Id, 80)
			results <- result{id, ok, err}
		}(id)
	}
	close(start)
	var winner string
	var successes int
	for range 2 {
		got := <-results
		require.NoError(t, got.err)
		if got.reserved {
			successes++
			winner = got.id
		}
	}
	require.Equal(t, 1, successes, "AI and VPN cannot both spend the same 100-unit wallet")
	balance, err := GetWalletBalance(user.Id)
	require.NoError(t, err)
	assert.Equal(t, WalletBalance{Quota: 20, SettledQuota: 100, PendingQuota: 80, PendingRequestCount: 1}, balance)
	refunds := make(chan error, 2)
	var workers sync.WaitGroup
	for range 2 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			refunds <- RefundWalletPreConsume(winner, user.Id)
		}()
	}
	workers.Wait()
	close(refunds)
	for err := range refunds {
		require.NoError(t, err)
	}
	balance, err = GetWalletBalance(user.Id)
	require.NoError(t, err)
	assert.Equal(t, WalletBalance{Quota: 100, SettledQuota: 100}, balance)
	reserved, err := TryReserveUserQuota(user.Id, 150)
	require.NoError(t, err)
	assert.False(t, reserved)
	quota, err := GetUserQuota(user.Id, false)
	require.NoError(t, err)
	assert.Equal(t, 100, quota)
}
