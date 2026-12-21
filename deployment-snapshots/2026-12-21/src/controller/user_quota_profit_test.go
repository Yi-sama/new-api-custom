package controller

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestManageUserQuotaProfitAddOnce(t *testing.T) {
	db := setupManageUserTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.ProfitabilityEntry{}))
	operator := createQuotaTestOperator(t, db, common.RoleAdminUser)
	user := model.User{Username: "quota-customer", Role: common.RoleCommonUser, Quota: 1000}
	require.NoError(t, db.Create(&user).Error)
	previousUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500_000
	t.Cleanup(func() { common.QuotaPerUnit = previousUnit })

	for _, tc := range []struct {
		requestID string
		success   bool
		credits   int
	}{
		{"credit-1", true, 1},
		{"credit-1", false, 1},
		{"credit-2", true, 2},
	} {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		body := fmt.Sprintf(`{"id":%d,"action":"add_quota","mode":"add","value":625000}`, user.Id)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/user/manage", strings.NewReader(body))
		c.Set("id", operator.Id)
		c.Set("role", operator.Role)
		c.Set(common.RequestIdKey, tc.requestID)
		ManageUser(c)
		assert.Contains(t, recorder.Body.String(), fmt.Sprintf(`"success":%t`, tc.success))
		require.NoError(t, db.First(&user, user.Id).Error)
		assert.Equal(t, 1000+tc.credits*625_000, user.Quota)

		var entries []model.ProfitabilityEntry
		require.NoError(t, db.Order("id").Find(&entries).Error)
		require.Len(t, entries, tc.credits)
		entry := entries[tc.credits-1]
		assert.Equal(t, model.ProfitabilityEntryAdminAdjustment, entry.EntryType)
		assert.Equal(t, "admin", entry.Source)
		assert.Equal(t, tc.requestID, entry.SourceId)
		assert.Equal(t, operator.Id, entry.CreatedBy)
		assert.Equal(t, user.Id, entry.UserId)
		assert.Equal(t, user.Username, entry.Username)
		assert.EqualValues(t, 625_000, entry.Quota)
		assert.EqualValues(t, 125, entry.AmountCents)
		assert.Positive(t, entry.OccurredAt)
		var topups int64
		require.NoError(t, model.LOG_DB.Model(&model.Log{}).Where("type = ?", model.LogTypeTopup).Count(&topups).Error)
		assert.EqualValues(t, tc.credits, topups)
	}
	var audits []model.AuditLog
	require.NoError(t, model.LOG_DB.Order("id").Find(&audits).Error)
	require.Len(t, audits, 3)
	assert.True(t, audits[0].Success)
	assert.False(t, audits[1].Success)
	assert.True(t, audits[2].Success)
}

func TestManageUserQuotaProfitExclusionsAndRollback(t *testing.T) {
	for _, tc := range []struct {
		name, mode         string
		role, value, after int
		success            bool
	}{
		{"subtract", "subtract", common.RoleCommonUser, 500, 500, true},
		{"positive_override", "override", common.RoleCommonUser, 1500, 1500, true},
		{"admin_target", "add", common.RoleAdminUser, 500, 1500, true},
		{"zero", "add", common.RoleCommonUser, 0, 1000, false},
		{"overflow", "add", common.RoleCommonUser, common.MaxWalletQuota, 1000, false},
		{"wallet_failure", "add", common.RoleCommonUser, 500, 1000, false},
		{"ledger_failure", "add", common.RoleCommonUser, 500, 1000, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupManageUserTestDB(t)
			require.NoError(t, db.AutoMigrate(&model.ProfitabilityEntry{}))
			createQuotaTestOperator(t, db, common.RoleRootUser)
			user := model.User{Username: "quota-target", Role: tc.role, Quota: 1000}
			require.NoError(t, db.Create(&user).Error)
			switch tc.name {
			case "wallet_failure":
				require.NoError(t, db.Callback().Update().Before("gorm:update").Register("test:fail_wallet", func(tx *gorm.DB) {
					if tx.Statement.Table == "users" {
						tx.AddError(errors.New("wallet unavailable"))
					}
				}))
			case "ledger_failure":
				require.NoError(t, db.Callback().Create().Before("gorm:create").Register("test:fail_ledger", func(tx *gorm.DB) {
					if tx.Statement.Table == "profitability_entries" {
						tx.AddError(errors.New("ledger unavailable"))
					}
				}))
			}
			body := fmt.Sprintf(`{"id":%d,"action":"add_quota","mode":%q,"value":%d}`, user.Id, tc.mode, tc.value)
			recorder := performManageUserRequest(t, body)
			assert.Contains(t, recorder.Body.String(), fmt.Sprintf(`"success":%t`, tc.success))
			require.NoError(t, db.First(&user, user.Id).Error)
			assert.Equal(t, tc.after, user.Quota)
			var count int64
			require.NoError(t, db.Model(&model.ProfitabilityEntry{}).Count(&count).Error)
			assert.Zero(t, count)
			var audits []model.AuditLog
			require.NoError(t, model.LOG_DB.Find(&audits).Error)
			require.Len(t, audits, 1)
			assert.Equal(t, tc.success, audits[0].Success)
			if !tc.success {
				require.NoError(t, model.LOG_DB.Model(&model.Log{}).Count(&count).Error)
				assert.Zero(t, count)
			}
		})
	}
}
