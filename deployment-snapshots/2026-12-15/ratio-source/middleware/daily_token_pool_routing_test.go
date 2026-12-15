package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestDistributeDailyPoolOverridesOldAffinityAndAppliesConfigWithoutRestart(t *testing.T) {
	gin.SetMode(gin.TestMode)
	require.NoError(t, i18n.Init())
	previousDB, previousMemory, previousRedis := model.DB, common.MemoryCacheEnabled, common.RedisEnabled
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Option{}, &model.Channel{}, &model.Ability{}))
	model.DB, common.MemoryCacheEnabled, common.RedisEnabled = db, true, false
	t.Cleanup(func() {
		model.DB, common.MemoryCacheEnabled, common.RedisEnabled = previousDB, previousMemory, previousRedis
	})
	for _, fixture := range []struct {
		id    int
		group string
	}{{55, "shared"}, {84, "paid"}} {
		channel := &model.Channel{
			Id: fixture.id, Name: fixture.group, Group: fixture.group, Models: "gpt-6-astra",
			Key: "sk-local-test-only", Status: common.ChannelStatusEnabled, Type: 1,
		}
		require.NoError(t, db.Create(channel).Error)
		require.NoError(t, channel.AddAbilities(nil))
	}
	model.InitChannelCache()
	config := model.DefaultDailyTokenPoolConfig()
	config.Enabled, config.FreeUsage = true, true
	config.Groups, config.ChannelIDs = []string{"shared"}, []int{84}
	require.NoError(t, model.SaveDailyTokenPoolConfig(config))

	setting := operation_setting.GetChannelAffinitySetting()
	original := *setting
	setting.Enabled, setting.SwitchOnSuccess = true, true
	setting.Rules = []operation_setting.ChannelAffinityRule{{
		Name: "daily-pool-routing-regression", ModelRegex: []string{"^gpt-6-astra$"},
		KeySources:       []operation_setting.ChannelAffinityKeySource{{Type: "request_header", Key: "X-Affinity-Key"}},
		IncludeModelName: true, IncludeRuleName: true, TTLSeconds: 60, SkipRetryOnFailure: true,
	}}
	t.Cleanup(func() { *setting = original })
	affinity, _ := gin.CreateTestContext(httptest.NewRecorder())
	affinity.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	affinity.Request.Header.Set("X-Affinity-Key", "daily-pool-routing-regression")
	service.GetPreferredChannelByAffinity(affinity, "gpt-6-astra", "shared")
	service.RecordChannelAffinity(affinity, 55)
	oldChannel, found := service.GetPreferredChannelByAffinity(affinity, "gpt-6-astra", "shared")
	require.True(t, found)
	require.Equal(t, 55, oldChannel)
	t.Cleanup(func() { service.ClearCurrentChannelAffinityCache(affinity) })

	router := gin.New()
	router.Use(func(c *gin.Context) {
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "shared")
		common.SetContextKey(c, constant.ContextKeyUserGroup, "shared")
	})
	router.POST("/v1/responses", Distribute(), func(c *gin.Context) {
		assert.False(t, service.ShouldSkipRetryAfterChannelAffinityFailure(c), "a stale affinity must not disable retries")
		info := &relaycommon.RelayInfo{TokenGroup: "shared"}
		if apiErr := service.PrepareDailyTokenPoolBilling(c, info); apiErr != nil {
			c.JSON(apiErr.StatusCode, gin.H{"message": apiErr.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"channel_id": common.GetContextKeyInt(c, constant.ContextKeyChannelId),
			"free":       info.DailyTokenPoolFree,
		})
	})
	for _, expected := range []int{84, 55} {
		config.ChannelIDs = []int{expected}
		require.NoError(t, model.SaveDailyTokenPoolConfig(config))
		req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-6-astra","input":"local test"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Affinity-Key", "daily-pool-routing-regression")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var body struct {
			ChannelID int  `json:"channel_id"`
			Free      bool `json:"free"`
		}
		require.NoError(t, common.Unmarshal(response.Body.Bytes(), &body))
		assert.Equal(t, expected, body.ChannelID)
		assert.True(t, body.Free)
	}
	config.Enabled = false
	require.NoError(t, model.SaveDailyTokenPoolConfig(config))
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-6-astra","input":"local test"}`))
	req.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	assert.Equal(t, http.StatusServiceUnavailable, response.Code, response.Body.String())
	assert.NotContains(t, response.Body.String(), `"channel_id"`)
}
