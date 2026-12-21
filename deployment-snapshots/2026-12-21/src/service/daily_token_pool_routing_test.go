package service

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func prepareDailyPoolRoutingTest(t *testing.T, memory bool) model.DailyTokenPoolConfig {
	t.Helper()
	truncate(t)
	config := freeDailyPoolConfig(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Ability{}))
	t.Setenv("LOG_SQL_DSN", "")
	require.NoError(t, model.InitLogDB())
	previousMemory := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = memory
	t.Cleanup(func() {
		common.MemoryCacheEnabled = previousMemory
		require.NoError(t, model.DB.Where("channel_id IN ?", []int{55, 84, 85}).Delete(&model.Ability{}).Error)
	})
	for _, fixture := range []struct {
		id       int
		group    string
		priority int64
	}{
		{55, "shared", 0}, {84, "paid", 10}, {85, "paid", 0},
	} {
		channel := &model.Channel{
			Id: fixture.id, Name: fixture.group, Group: fixture.group,
			Type: 1, Status: common.ChannelStatusEnabled, Key: "sk-local-test-only",
			Models: "gpt-6-astra", Priority: common.GetPointer(fixture.priority),
		}
		require.NoError(t, model.DB.Create(channel).Error)
		require.NoError(t, channel.AddAbilities(nil))
	}
	config.ChannelIDs = []int{55}
	require.NoError(t, model.SaveDailyTokenPoolConfig(config))
	if memory {
		model.InitChannelCache()
	}
	return config
}

func TestDailyPoolRoutingUsesCurrentConfiguredChannelOnInitialAndRetry(t *testing.T) {
	for _, memory := range []bool{false, true} {
		t.Run(map[bool]string{false: "database", true: "memory cache"}[memory], func(t *testing.T) {
			config := prepareDailyPoolRoutingTest(t, memory)
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			common.SetContextKey(ctx, constant.ContextKeyUsingGroup, "shared")
			info := &relaycommon.RelayInfo{TokenGroup: "shared"}
			param := &RetryParam{Ctx: ctx, TokenGroup: "shared", ModelName: "gpt-6-astra", RequestPath: "/v1/responses"}
			for retry, expected := range []int{55, 84, 85} {
				config.ChannelIDs = []int{expected}
				require.NoError(t, model.SaveDailyTokenPoolConfig(config))
				param.SetRetry(retry)
				selected, group, err := CacheGetRandomSatisfiedChannel(param)
				require.NoError(t, err)
				require.NotNil(t, selected)
				assert.Equal(t, expected, selected.Id)
				assert.Equal(t, "shared", group)
				common.SetContextKey(ctx, constant.ContextKeyChannelId, selected.Id)
				require.Nil(t, PrepareDailyTokenPoolBilling(ctx, info))
				require.Nil(t, PreConsumeBilling(ctx, 500, info))
				assert.True(t, info.DailyTokenPoolFree)
				assert.Nil(t, info.Billing)
				assert.Zero(t, info.FinalPreConsumedQuota)
			}
			var channel model.Channel
			require.NoError(t, model.DB.First(&channel, 84).Error)
			assert.Equal(t, "paid", channel.Group, "routing must not rewrite unrelated channel groups")
		})
	}
}

func TestDailyPoolRoutingDoesNotFallBackOutsideConfiguredPool(t *testing.T) {
	for _, scenario := range []string{"disabled pool", "disabled channel", "unsupported model", "missing channel"} {
		t.Run(scenario, func(t *testing.T) {
			config := prepareDailyPoolRoutingTest(t, false)
			config.ChannelIDs = []int{84}
			modelName := "gpt-6-astra"
			switch scenario {
			case "disabled pool":
				config.Enabled = false
			case "disabled channel":
				require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 84).Update("status", common.ChannelStatusManuallyDisabled).Error)
			case "unsupported model":
				modelName = "unsupported-test-model"
			case "missing channel":
				config.ChannelIDs = []int{999}
			}
			require.NoError(t, model.SaveDailyTokenPoolConfig(config))
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			selected, group, err := CacheGetRandomSatisfiedChannel(&RetryParam{
				Ctx: ctx, TokenGroup: "shared", ModelName: modelName, RequestPath: "/v1/responses",
			})
			assert.Nil(t, selected)
			assert.Equal(t, "shared", group)
			if scenario == "disabled pool" || scenario == "missing channel" {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestDailyPoolRoutingPreservesPriorityAndPaidRouting(t *testing.T) {
	config := prepareDailyPoolRoutingTest(t, false)
	config.ChannelIDs = []int{84, 85}
	require.NoError(t, model.SaveDailyTokenPoolConfig(config))
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	for _, test := range []struct {
		retry    int
		expected int
	}{{0, 84}, {1, 85}, {99, 85}} {
		param := &RetryParam{Ctx: ctx, TokenGroup: "shared", ModelName: "gpt-6-astra"}
		param.SetRetry(test.retry)
		selected, _, err := CacheGetRandomSatisfiedChannel(param)
		require.NoError(t, err)
		require.NotNil(t, selected)
		assert.Equal(t, test.expected, selected.Id)
	}
	config.Enabled = false
	require.NoError(t, model.SaveDailyTokenPoolConfig(config))
	selected, group, err := CacheGetRandomSatisfiedChannel(&RetryParam{
		Ctx: ctx, TokenGroup: "paid", ModelName: "gpt-6-astra",
	})
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, 84, selected.Id)
	assert.Equal(t, "paid", group)
}
