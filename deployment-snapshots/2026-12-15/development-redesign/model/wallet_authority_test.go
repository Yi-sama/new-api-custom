package model

import (
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWalletIgnoresInflatedAndStaleRedisBalances(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)
	redis := useUserCacheMiniRedis(t)
	common.BatchUpdateEnabled = true
	user := createReserveTestUser(t, 100)
	require.NoError(t, populateUserCache(user))
	key := fmt.Sprintf("user:%d", user.Id)

	reserved, err := PreConsumeWalletQuota("wallet-cache-first", user.Id, 80)
	require.NoError(t, err)
	require.True(t, reserved)
	// A delayed fill can still publish a pre-commit identity snapshot. Its
	// quota field must not become authorization for a second wallet spend.
	redis.HSet(key, "Quota", "100")
	reserved, err = PreConsumeWalletQuota("wallet-cache-second", user.Id, 80)
	require.NoError(t, err)
	assert.False(t, reserved)
	reserved, err = TryReserveUserQuota(user.Id, 80)
	require.NoError(t, err)
	assert.False(t, reserved)
	assert.Equal(t, 20, getUserQuotaFromDB(t, user.Id))
	fresh, err := GetUserCache(user.Id)
	require.NoError(t, err)
	assert.Equal(t, 20, fresh.Quota)

	require.NoError(t, RefundWalletPreConsume("wallet-cache-first", user.Id))
	require.NoError(t, RefundWalletPreConsume("wallet-cache-first", user.Id))
	require.NoError(t, populateUserCache(user))
	redis.HSet(key, "Quota", "180")
	reserved, err = PreConsumeWalletQuota("wallet-cache-overdraw", user.Id, 150)
	require.NoError(t, err)
	assert.False(t, reserved)
	quota, err := GetUserQuota(user.Id, false)
	require.NoError(t, err)
	assert.Equal(t, 100, quota)
	fresh, err = GetUserCache(user.Id)
	require.NoError(t, err)
	assert.Equal(t, 100, fresh.Quota)
	batchUpdate()
	assert.Equal(t, 100, getUserQuotaFromDB(t, user.Id), "flushing counters cannot replay wallet debits")
}

func TestWalletCreditsAndLateChargesCommitWithBatchingEnabled(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)
	useUserCacheMiniRedis(t)
	common.BatchUpdateEnabled = true
	user := createReserveTestUser(t, 100)
	require.NoError(t, IncreaseUserQuota(user.Id, 80, false))
	assert.Equal(t, 180, getUserQuotaFromDB(t, user.Id))
	require.NoError(t, DecreaseUserQuota(user.Id, 30, false))
	assert.Equal(t, 150, getUserQuotaFromDB(t, user.Id))
	batchUpdate()
	assert.Equal(t, 150, getUserQuotaFromDB(t, user.Id))
}

func TestWalletNewReservationsRejectDisabledAndDeletedUsers(t *testing.T) {
	truncateTables(t)
	resetBatchUpdateTestState(t)
	useUserCacheMiniRedis(t)
	user := createReserveTestUser(t, 100)
	require.NoError(t, populateUserCache(user))
	require.NoError(t, DB.Model(&User{}).Where("id = ?", user.Id).Update("status", common.UserStatusDisabled).Error)
	reserved, err := PreConsumeWalletQuota("wallet-disabled", user.Id, 20)
	require.NoError(t, err)
	assert.False(t, reserved)
	reserved, err = TryReserveUserQuota(user.Id, 20)
	require.NoError(t, err)
	assert.False(t, reserved)
	assert.Equal(t, 100, getUserQuotaFromDB(t, user.Id))
	require.NoError(t, DB.Delete(&user).Error)
	reserved, err = PreConsumeWalletQuota("wallet-deleted", user.Id, 20)
	require.Error(t, err)
	assert.False(t, reserved)
}
