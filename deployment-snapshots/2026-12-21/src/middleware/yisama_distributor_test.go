package middleware

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Non-master InitDB reads options before the routing fixtures migrate their tables.
func prepareRoutingSQLiteOptions(t *testing.T) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(common.SQLitePath), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(&model.Option{}))
}

func TestYisamaAutoRewriteKeepsEndpointModelAndBodyInSync(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"Auto","group":"fixed","input":"hello"}`))
	c.Request.Header.Set("Content-Type", gin.MIMEJSON)
	defer common.CleanupBodyStorage(c)
	request, err := getModelFromRequest(c)
	require.NoError(t, err)
	c.Set(contextKeyTaskPluginEndpointModel, *request)

	for _, candidate := range []string{"first", "second"} {
		require.NoError(t, RewriteJSONRequestModel(c, candidate))
		selected, err := getModelFromRequest(c)
		require.NoError(t, err)
		assert.Equal(t, ModelRequest{Model: candidate, Group: "fixed"}, *selected)
		body, err := io.ReadAll(c.Request.Body)
		require.NoError(t, err)
		assert.Equal(t, int64(len(body)), c.Request.ContentLength)
		assert.JSONEq(t, `{"model":"`+candidate+`","group":"fixed","input":"hello"}`, string(body))
	}
}

func TestYisamaVideoMultipartModelSelectionPreservesReferenceBody(t *testing.T) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	require.NoError(t, writer.WriteField("model", "video-example"))
	file, err := writer.CreateFormFile("input_reference", "frame.png")
	require.NoError(t, err)
	_, err = file.Write([]byte{0, 1, 2, 255})
	require.NoError(t, err)
	require.NoError(t, writer.Close())

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", bytes.NewReader(body.Bytes()))
	c.Request.Header.Set("Content-Type", writer.FormDataContentType())
	defer common.CleanupBodyStorage(c)
	request, choose, err := getModelRequest(c)
	require.NoError(t, err)
	require.True(t, choose)
	assert.Equal(t, "video-example", request.Model)
	remaining, err := io.ReadAll(c.Request.Body)
	require.NoError(t, err)
	assert.Equal(t, body.Bytes(), remaining)
}

func TestYisamaAutoCandidateStartsAtItsHighestPriority(t *testing.T) {
	db := setupAutoModelResolverTest(t)
	createAutoModelResolverChannel(t, db, 3301, "default", "global-second")
	createAutoModelResolverChannel(t, db, 3302, "default", "global-second")
	require.NoError(t, db.Model(&model.Channel{}).Where("id = ?", 3301).Update("priority", 10).Error)
	require.NoError(t, db.Model(&model.Ability{}).Where("channel_id = ?", 3301).Update("priority", 10).Error)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	common.SetContextKey(c, constant.ContextKeyAutoRoutingGroup, "default")
	common.SetContextKey(c, constant.ContextKeyAutoModelCandidates, []string{"first", "missing", "global-second"})
	name, found := NextAutoModelCandidate(c)
	require.True(t, found)
	require.Equal(t, "global-second", name)
	common.SetContextKey(c, constant.ContextKeyAutoGroupRetryIndex, 2)
	param := &service.RetryParam{Ctx: c, TokenGroup: "default", ModelName: name, RequestPath: c.Request.URL.Path}
	for offset, expected := range []int{3301, 3302} {
		param.SetRetry(2 + offset)
		channel, _, err := service.CacheGetRandomSatisfiedChannel(param)
		require.NoError(t, err)
		require.NotNil(t, channel)
		assert.Equal(t, expected, channel.Id)
	}
}

func TestYisamaPoolRetryCannotBecomePaid(t *testing.T) {
	db := setupAutoModelResolverTest(t)
	createAutoModelResolverChannel(t, db, 3401, "default", "deepseek-flash")
	createAutoModelResolverChannel(t, db, 3402, "other", "deepseek-flash")
	config := model.DefaultDailyTokenPoolConfig()
	config.FreeUsage, config.Enabled = true, true
	config.Groups, config.ChannelIDs = []string{"default"}, []int{3402}
	require.NoError(t, model.SaveDailyTokenPoolConfig(config))
	probe, _ := gin.CreateTestContext(httptest.NewRecorder())
	for _, group := range []string{"default", "other"} {
		channel, selectedGroup, err := service.CacheGetRandomSatisfiedChannel(&service.RetryParam{
			Ctx: probe, TokenGroup: group, ModelName: "deepseek-flash",
		})
		require.NoError(t, err)
		require.NotNil(t, channel)
		assert.Equal(t, group, selectedGroup)
		assert.Equal(t, 3402, channel.Id)
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	param := &service.RetryParam{Ctx: c, TokenGroup: "default", ModelName: "deepseek-flash@effort:max", RequestPath: c.Request.URL.Path}
	channel, _, selectionErr := service.SelectChannelForRequest(c, param.ModelName, param)
	require.Nil(t, selectionErr)
	require.NotNil(t, channel)
	assert.Equal(t, 3402, channel.Id)

	config.FreeUsage = false
	require.NoError(t, model.SaveDailyTokenPoolConfig(config))
	param.IncreaseRetry()
	channel, _, err := service.CacheGetRandomSatisfiedChannel(param)
	assert.Error(t, err)
	assert.Nil(t, channel, "an already-free request cannot retry on a paid route")
}

func TestYisamaDistributionRechecksPoolAfterEndpointSelection(t *testing.T) {
	db := setupAutoModelResolverTest(t)
	createAutoModelResolverChannel(t, db, 3501, "default", "global-first")
	createAutoModelResolverChannel(t, db, 3502, "other", "global-first")
	config := model.DefaultDailyTokenPoolConfig()
	config.FreeUsage, config.Enabled = true, true
	config.Groups, config.ChannelIDs = []string{"default"}, []int{3501}
	require.NoError(t, model.SaveDailyTokenPoolConfig(config))
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"global-first"}`))
	c.Request.Header.Set("Content-Type", gin.MIMEJSON)
	defer common.CleanupBodyStorage(c)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
	param := &service.RetryParam{Ctx: c, TokenGroup: "default", ModelName: "global-first", RequestPath: c.Request.URL.Path}
	selected, _, selectionErr := service.SelectChannelForRequest(c, param.ModelName, param)
	require.Nil(t, selectionErr)
	require.NotNil(t, selected)
	require.Equal(t, 3501, selected.Id)
	c.Set(contextKeyTaskPluginEndpointSelection, taskPluginEndpointSelection{Model: param.ModelName, Channel: selected})
	config.ChannelIDs = []int{3502}
	require.NoError(t, model.SaveDailyTokenPoolConfig(config))
	Distribute()(c)
	require.False(t, c.IsAborted())
	assert.Equal(t, 3502, common.GetContextKeyInt(c, constant.ContextKeyChannelId))
}
