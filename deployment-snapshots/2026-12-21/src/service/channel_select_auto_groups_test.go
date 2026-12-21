package service

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	kitdto "github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupChannelSelectAutoGroupsTest(t *testing.T) *gorm.DB {
	t.Helper()

	originalDB := model.DB
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	originalRetryTimes := common.RetryTimes
	originalAutoGroups := setting.AutoGroups2JsonString()
	originalUsableGroups := setting.UserUsableGroups2JSONString()
	originalGroupRatios := ratio_setting.GroupRatio2JSONString()
	originalMaxTokenAutoGroups := setting.GetMaxTokenAutoGroups()

	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.Ability{}, &model.Option{}))
	model.DB = db
	common.MemoryCacheEnabled = true
	common.RetryTimes = 0

	require.NoError(t, setting.UpdateAutoGroupsByJsonString(`[]`))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Default","vip":"VIP"}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"vip":2}`))
	require.NoError(t, setting.UpdateMaxTokenAutoGroups("2"))

	t.Cleanup(func() {
		model.DB = originalDB
		common.MemoryCacheEnabled = originalMemoryCacheEnabled
		common.RetryTimes = originalRetryTimes
		require.NoError(t, setting.UpdateAutoGroupsByJsonString(originalAutoGroups))
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(originalUsableGroups))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(originalGroupRatios))
		require.NoError(t, setting.UpdateMaxTokenAutoGroups(fmt.Sprintf("%d", originalMaxTokenAutoGroups)))

		if originalMemoryCacheEnabled && originalDB != nil &&
			originalDB.Migrator().HasTable(&model.Channel{}) && originalDB.Migrator().HasTable(&model.Ability{}) {
			model.InitChannelCache()
		}
		sqlDB, err := db.DB()
		if err == nil {
			require.NoError(t, sqlDB.Close())
		}
	})

	return db
}

func createChannelSelectAutoGroupsChannel(t *testing.T, db *gorm.DB, id int, group, modelName string) {
	t.Helper()
	priority := int64(0)
	weight := uint(100)
	require.NoError(t, db.Create(&model.Channel{
		Id:       id,
		Type:     constant.ChannelTypeOpenAI,
		Key:      fmt.Sprintf("key-%d", id),
		Status:   common.ChannelStatusEnabled,
		Name:     fmt.Sprintf("channel-%d", id),
		Weight:   &weight,
		Models:   modelName,
		Group:    group,
		Priority: &priority,
	}).Error)
	require.NoError(t, db.Create(&model.Ability{
		Group:     group,
		Model:     modelName,
		ChannelId: id,
		Enabled:   true,
		Priority:  &priority,
		Weight:    weight,
	}).Error)
}

func TestCacheGetRandomSatisfiedChannelUsesTokenAutoGroupsWhenGlobalAutoIsEmpty(t *testing.T) {
	db := setupChannelSelectAutoGroupsTest(t)
	const modelName = "auto-groups-runtime-model"
	createChannelSelectAutoGroupsChannel(t, db, 2101, "vip", modelName)
	createChannelSelectAutoGroupsChannel(t, db, 2102, "default", modelName)
	model.InitChannelCache()

	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	common.SetContextKey(ctx, constant.ContextKeyUserGroup, "default")
	common.SetContextKey(ctx, constant.ContextKeyTokenAutoGroups, []string{"vip", "default"})
	common.SetContextKey(ctx, constant.ContextKeyTokenCrossGroupRetry, true)

	retry := 0
	param := &RetryParam{
		Ctx:         ctx,
		TokenGroup:  "auto",
		ModelName:   modelName,
		RequestPath: "/v1/chat/completions",
		Retry:       &retry,
	}

	first, selectedGroup, err := CacheGetRandomSatisfiedChannel(param)
	require.NoError(t, err)
	require.NotNil(t, first)
	assert.Equal(t, 2101, first.Id)
	assert.Equal(t, "vip", selectedGroup)
	assert.Equal(t, "vip", common.GetContextKeyString(ctx, constant.ContextKeyAutoGroup))
	assert.Empty(t, setting.GetAutoGroups(), "the selection must not depend on the global Auto list")

	param.IncreaseRetry()
	second, selectedGroup, err := CacheGetRandomSatisfiedChannel(param)
	require.NoError(t, err)
	require.NotNil(t, second)
	assert.Equal(t, 2102, second.Id)
	assert.Equal(t, "default", selectedGroup)
	assert.Equal(t, "default", common.GetContextKeyString(ctx, constant.ContextKeyAutoGroup))
}

func TestChannelSelectionFiltersBeforePriorityAndKeepsAvailabilityErrors(t *testing.T) {
	db := setupChannelSelectAutoGroupsTest(t)
	const name = "gpt-image-routing-test"
	const path = "/v1/chat/completions"
	for _, tc := range []struct {
		id, kind int
		priority int64
	}{
		{3101, constant.ChannelTypeOpenAI, 40},
		{3102, constant.ChannelTypeAdvancedCustom, 30},
		{3103, constant.ChannelTypeAdvancedCustom, 20},
		{3104, constant.ChannelTypeAdvancedCustom, 10},
	} {
		channel := &model.Channel{
			Id: tc.id, Type: tc.kind, Models: name, Group: "default", Status: common.ChannelStatusEnabled,
			Priority: &tc.priority, Key: "test",
		}
		if tc.kind == constant.ChannelTypeAdvancedCustom {
			channel.SetOtherSettings(kitdto.ChannelOtherSettings{AdvancedCustom: &kitdto.AdvancedCustomConfig{
				Routes: []kitdto.AdvancedCustomRoute{{IncomingPath: path, Models: []string{name}}},
			}})
		}
		if tc.id == 3102 {
			channel.ChannelInfo = model.ChannelInfo{
				IsMultiKey: true, MultiKeySize: 1, MultiKeyStatusList: map[int]int{0: common.ChannelStatusAutoDisabled},
			}
		}
		require.NoError(t, db.Create(channel).Error)
		require.NoError(t, channel.AddAbilities(db))
	}
	for _, memory := range []bool{false, true} {
		common.MemoryCacheEnabled = memory
		model.InitChannelCache()
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		param := &RetryParam{Ctx: ctx, TokenGroup: "default", ModelName: name, RequestPath: path}
		for retry, expected := range []int{3103, 3104, 3104} {
			param.SetRetry(retry)
			selected, _, err := CacheGetRandomSatisfiedChannel(param)
			require.NoError(t, err)
			require.NotNil(t, selected)
			assert.Equal(t, expected, selected.Id, "cache=%t retry=%d", memory, retry)
		}

		GetChannelConstraints(ctx).AddFilter(dto.ChannelFilter{Kind: dto.FilterTaskPluginIdentity, TaskPluginKey: "unbound"})
		for _, test := range []struct {
			model  string
			status int
		}{{name, http.StatusServiceUnavailable}, {"unknown", http.StatusNotFound}} {
			param.ModelName = test.model
			selected, _, selectionErr := SelectChannelForRequest(ctx, test.model, param)
			require.Nil(t, selected)
			require.NotNil(t, selectionErr)
			assert.Equal(t, test.status, selectionErr.StatusCode, "cache=%t model=%s", memory, test.model)
			assert.Equal(t, "model_not_found", string(selectionErr.Code))
		}
	}
}

func TestFreeChannelSelectionUsesOnlyCompatibleLivePoolMembers(t *testing.T) {
	db := setupChannelSelectAutoGroupsTest(t)
	const name = "shared-model"
	for _, tc := range []struct {
		id       int
		group    string
		plugin   string
		priority int64
	}{{3201, "default", "wanted", 30}, {3202, "vip", "unrelated", 20}, {3203, "vip", "wanted", 10}} {
		channel := &model.Channel{
			Id: tc.id, Type: constant.ChannelTypeTaskPlugin, Status: common.ChannelStatusEnabled,
			Group: tc.group, Models: name, Key: "test", Priority: &tc.priority,
			Setting: common.GetPointer(`{"task_plugin_key":"` + tc.plugin + `"}`),
		}
		require.NoError(t, db.Create(channel).Error)
		require.NoError(t, channel.AddAbilities(db))
	}
	config := model.DefaultDailyTokenPoolConfig()
	config.Enabled, config.FreeUsage = true, true
	config.Groups = []string{"default"}
	for _, memory := range []bool{false, true} {
		common.MemoryCacheEnabled = memory
		model.InitChannelCache()
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		GetChannelConstraints(ctx).AddFilter(dto.ChannelFilter{Kind: dto.FilterTaskPluginIdentity, TaskPluginKey: "wanted"})
		param := &RetryParam{Ctx: ctx, TokenGroup: "default", ModelName: name}
		config.ChannelIDs = []int{3202, 3203}
		require.NoError(t, model.SaveDailyTokenPoolConfig(config))
		channel, group, selectionErr := SelectChannelForRequest(ctx, name, param)
		require.Nil(t, selectionErr)
		require.NotNil(t, channel)
		assert.Equal(t, 3203, channel.Id)
		assert.Equal(t, "default", group)

		config.ChannelIDs = []int{3202}
		require.NoError(t, model.SaveDailyTokenPoolConfig(config))
		param.IncreaseRetry()
		channel, group, err := CacheGetRandomSatisfiedChannel(param)
		require.NoError(t, err)
		assert.Nil(t, channel, "an ordinary group channel is not a free fallback")
		assert.Equal(t, "default", group)
		channel, _, selectionErr = SelectChannelForRequest(ctx, name, param)
		require.Nil(t, channel)
		require.NotNil(t, selectionErr)
		assert.Equal(t, http.StatusServiceUnavailable, selectionErr.StatusCode)
	}
}
