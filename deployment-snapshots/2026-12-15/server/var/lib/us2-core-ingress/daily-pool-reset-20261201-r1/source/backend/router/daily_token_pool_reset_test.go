package router

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestManualDailyTokenPoolResetRequiresRoot(t *testing.T) {
	oldDB, oldLogDB, oldRedis := model.DB, model.LOG_DB, common.RedisEnabled
	oldMaster, oldPath := common.IsMasterNode, common.SQLitePath
	oldMainType, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
	t.Setenv("SQL_DSN", "local")
	common.IsMasterNode, common.SQLitePath = false, filepath.Join(t.TempDir(), "daily-pool.db")
	common.RedisEnabled = false
	require.NoError(t, model.InitDB())
	db := model.DB
	model.LOG_DB = db
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() {
		model.DB, model.LOG_DB, common.RedisEnabled = oldDB, oldLogDB, oldRedis
		common.IsMasterNode, common.SQLitePath = oldMaster, oldPath
		common.SetDatabaseTypes(oldMainType, oldLogType)
		require.NoError(t, sqlDB.Close())
	})
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	require.NoError(t, db.AutoMigrate(
		&model.User{}, &model.Option{}, &model.DailyTokenPoolDay{},
		&model.DailyTokenPoolReservation{}, &model.Log{},
	))
	now := time.Now()
	config := model.DefaultDailyTokenPoolConfig()
	config.Enabled, config.FreeUsage = true, true
	config.Groups, config.ChannelIDs = []string{"shared"}, []int{34}
	require.NoError(t, model.SaveDailyTokenPoolConfig(config))
	reservation, err := model.ReserveDailyTokenPool(config, 120, now)
	require.NoError(t, err)
	require.NoError(t, model.SettleDailyTokenPool(reservation, 100))

	const path = "/api/daily-token-pool/admin/reset"
	router := gin.New()
	SetApiRouter(router)
	for _, tc := range []struct {
		name           string
		role, wantCode int
		wantUsed       int64
	}{
		{name: "anonymous", wantCode: http.StatusUnauthorized, wantUsed: 100},
		{name: "ordinary administrator", role: common.RoleAdminUser, wantCode: http.StatusForbidden, wantUsed: 100},
		{name: "root administrator", role: common.RoleRootUser, wantCode: http.StatusOK, wantUsed: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, path, nil)
			if tc.role != 0 {
				name := tc.name[:4]
				user := model.User{Username: name, AffCode: name, Role: tc.role, Status: common.UserStatusEnabled, Group: "default"}
				token := "test-token-" + name
				user.SetAccessToken(token)
				require.NoError(t, db.Create(&user).Error)
				req.Header.Set("Authorization", "Bearer "+token)
			}
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			require.Equal(t, tc.wantCode, res.Code, res.Body.String())
			status, err := model.GetDailyTokenPoolStatus(config, now)
			require.NoError(t, err)
			assert.Equal(t, tc.wantUsed, status.UsedTokens)
		})
	}
	stored, err := model.GetDailyTokenPoolConfig()
	require.NoError(t, err)
	assert.Equal(t, config, stored)

	require.Eventually(t, func() bool {
		var count int64
		return db.Model(&model.Log{}).
			Where("type = ? AND content = ?", model.LogTypeManage, http.MethodPost+" "+path).
			Count(&count).Error == nil && count == 1
	}, 2*time.Second, 10*time.Millisecond)
}
