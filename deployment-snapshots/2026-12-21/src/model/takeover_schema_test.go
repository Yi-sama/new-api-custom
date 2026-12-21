package model

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func TestTakeoverSubscriptionOrderMigration(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			dsn := "local"
			switch dialect {
			case "sqlite":
				previous := common.SQLitePath
				common.SQLitePath = filepath.Join(t.TempDir(), "orders.db")
				t.Cleanup(func() { common.SQLitePath = previous })
			case "mysql":
				dsn = os.Getenv("TEST_MYSQL_DSN")
			case "postgres":
				dsn = os.Getenv("TEST_POSTGRES_DSN")
			}
			if dsn == "" {
				t.Skip("test database DSN is not configured")
			}
			t.Setenv("MIGRATION_TEST_DSN", dsn)
			db, _, err := chooseDB("MIGRATION_TEST_DSN", false)
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			t.Cleanup(func() { assert.NoError(t, sqlDB.Close()) })

			const table = "takeover_order_test"
			require.False(t, db.Migrator().HasTable(table))
			recorder := &migrationSQLRecorder{}
			orders := db.Table(table).Session(&gorm.Session{Logger: recorder})
			require.NoError(t, orders.AutoMigrate(&SubscriptionOrder{}))
			t.Cleanup(func() { assert.NoError(t, db.Migrator().DropTable(table)) })
			require.NoError(t, db.Exec("CREATE INDEX takeover_order_created ON ? (create_time)", clause.Table{Name: table}).Error)
			original := 1234.567891
			want := []SubscriptionOrder{
				{TradeNo: "discounted", Money: 987.65, OriginalMoney: &original, RepurchaseDiscount: true},
				{TradeNo: "regular", Money: 12.34},
			}
			require.NoError(t, orders.Create(&want).Error)
			for pass := range 2 {
				recorder.reset()
				require.NoError(t, orders.AutoMigrate(&SubscriptionOrder{}))
				assert.Empty(t, recorder.schemaMutations(), "repeat migration %d", pass+1)
				assert.True(t, db.Migrator().HasIndex(table, "takeover_order_created"))
			}
			var got []SubscriptionOrder
			require.NoError(t, orders.Order("id").Find(&got).Error)
			assert.Equal(t, want, got)
			assert.Error(t, orders.Create(&SubscriptionOrder{TradeNo: "discounted"}).Error)
		})
	}
}

func TestTakeoverSchema(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			db := useSystemTaskMatrixDB(t, dialect)
			m := db.Migrator()
			require.False(t, m.HasTable(&User{}))
			require.False(t, m.HasTable(&SystemTaskLock{}))
			require.NoError(t, db.AutoMigrate(&User{}, &SystemTaskLock{}))
			t.Cleanup(func() { assert.NoError(t, m.DropTable(&SystemTaskLock{}, &User{})) })

			users := db.NamingStrategy.TableName("User")
			tasks := db.NamingStrategy.TableName("SystemTask")
			assert.True(t, m.HasIndex(&User{}, db.NamingStrategy.IndexName(users, "phone")))
			assert.True(t, m.HasIndex(&SystemTask{}, db.NamingStrategy.IndexName(tasks, "type")))
			assert.True(t, m.HasIndex(&SystemTask{}, db.NamingStrategy.IndexName(tasks, "type_id")))

			// Only a legacy writer may populate the compatibility column.
			user := User{Username: "fixture", Phone: "ignore-on-create"}
			require.NoError(t, db.Create(&user).Error)
			var phone sql.NullString
			require.NoError(t, db.Table(users).Select("phone").Where("id = ?", user.Id).Row().Scan(&phone))
			assert.False(t, phone.Valid)
			require.NoError(t, db.Table(users).Where("id = ?", user.Id).Update("phone", "legacy-value").Error)
			require.NoError(t, db.AutoMigrate(&User{}, &SystemTask{}))
			var loaded User
			require.NoError(t, db.First(&loaded, user.Id).Error)
			assert.Empty(t, loaded.Phone)
			loaded.Phone = "ignore-on-save"
			encoded, err := common.Marshal(loaded)
			require.NoError(t, err)
			assert.NotContains(t, string(encoded), `"phone"`)
			assert.NotContains(t, string(encoded), loaded.Phone)
			loaded.DisplayName = "updated"
			require.NoError(t, db.Save(&loaded).Error)
			var displayName string
			require.NoError(t, db.Table(users).Select("display_name, phone").Where("id = ?", user.Id).Row().Scan(&displayName, &phone))
			assert.Equal(t, "updated", displayName)
			assert.Equal(t, "legacy-value", phone.String)

			// A worker restricted to one custom task type must not expire another's lease.
			for _, kind := range []string{SystemTaskTypeNikoGroupSync, SystemTaskTypeChannelStatus} {
				require.NoError(t, db.Create(&SystemTask{Type: kind, TaskID: kind, Status: SystemTaskStatusRunning}).Error)
				require.NoError(t, db.Create(&SystemTaskLock{Type: kind, TaskID: kind, LockedUntil: 1}).Error)
			}
			require.NoError(t, ExpireStaleSystemTaskLocks(2, SystemTaskTypeNikoGroupSync))
			latest, err := GetLatestSystemTasks([]string{SystemTaskTypeNikoGroupSync, SystemTaskTypeChannelStatus})
			require.NoError(t, err)
			require.NotNil(t, latest[SystemTaskTypeNikoGroupSync])
			require.NotNil(t, latest[SystemTaskTypeChannelStatus])
			assert.Equal(t, SystemTaskStatusFailed, latest[SystemTaskTypeNikoGroupSync].Status)
			assert.Equal(t, SystemTaskStatusRunning, latest[SystemTaskTypeChannelStatus].Status)
			var locks []string
			require.NoError(t, db.Model(&SystemTaskLock{}).Pluck("type", &locks).Error)
			assert.Equal(t, []string{SystemTaskTypeChannelStatus}, locks)
		})
	}
}
