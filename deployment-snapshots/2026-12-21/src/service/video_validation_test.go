package service_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func localVideoLogDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	previousDB, previousLogs := model.DB, model.LOG_DB
	logging, redis := constant.ErrorLogEnabled, common.RedisEnabled
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogs
		constant.ErrorLogEnabled, common.RedisEnabled = logging, redis
		assert.NoError(t, conn.Close())
	})
	model.DB, model.LOG_DB = db, db
	constant.ErrorLogEnabled, common.RedisEnabled = true, false
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Log{}))
	require.NoError(t, db.Create(&model.User{Id: 17, Username: "video-test", Status: common.UserStatusEnabled}).Error)
	return db
}

func TestLocalVideoDistribute(t *testing.T) {
	require.NoError(t, i18n.Init())
	limit := constant.MaxRequestBodyMB
	constant.MaxRequestBodyMB = 1
	t.Cleanup(func() { constant.MaxRequestBodyMB = limit })
	for _, tc := range []struct {
		name, path, body string
		status           int
		reason           string
	}{
		{"malformed JSON", "/v1/videos", `{"prompt":"private-note",`, 400, "video_invalid_body"},
		{"oversize", "/v1/video/generations", strings.Repeat("x", 1<<20+1), 413, "video_body_too_large"},
		{"missing model", "/pg/videos", `{"prompt":"private-note"}`, 400, "video_missing_model"},
		{"invalid group", "/pg/video/generations", `{"group":[]}`, 400, "video_invalid_body"},
		{"unsupported Auto", "/v1/videos", `{"model":"Auto"}`, 400, "video_invalid_model"},
		{"other endpoint", "/v1/chat/completions", `{"prompt":"private-note"}`, 400, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := localVideoLogDB(t)
			router := gin.New()
			router.POST(tc.path, func(c *gin.Context) {
				defer common.CleanupBodyStorage(c)
				c.Set("id", 17)
				c.Set("token_id", 23)
				c.Set(common.RequestIdKey, "video-distribute")
				c.Next()
			}, middleware.Distribute(), func(*gin.Context) { t.Fatal("rejection reached relay") })
			req := httptest.NewRequest(http.MethodPost, tc.path+"?key=private-query", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", gin.MIMEJSON)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			require.Equal(t, tc.status, rec.Code, rec.Body.String())
			assert.NotContains(t, rec.Body.String(), "local_video_validation")
			var logs []model.Log
			require.NoError(t, db.Find(&logs).Error)
			if tc.reason == "" {
				assert.Empty(t, logs)
				return
			}
			require.Len(t, logs, 1)
			entry := logs[0]
			assert.Equal(t, "video-distribute", entry.RequestId)
			assert.Equal(t, 17, entry.UserId)
			assert.Equal(t, 23, entry.TokenId)
			assert.Zero(t, entry.ChannelId)
			if tc.reason == "video_invalid_model" {
				assert.Equal(t, "Auto", entry.ModelName)
			} else {
				assert.Empty(t, entry.ModelName)
			}
			assert.NotContains(t, entry.Other+entry.Content, "private-")
			var meta map[string]any
			require.NoError(t, common.UnmarshalJsonStr(entry.Other, &meta))
			assert.Equal(t, tc.path, meta["request_path"])
			assert.Equal(t, float64(tc.status), meta["status_code"])
			assert.Equal(t, "local_video_validation", meta["error_type"])
			assert.Equal(t, tc.reason, meta["error_code"])
		})
	}
}

func TestLocalVideoValidationLog(t *testing.T) {
	const sensitiveResolution = "private-resolution-7ac9"
	for _, tc := range []struct {
		name, code, message, reason string
	}{
		{"mapped prompt", "video_prompt_too_long", "private-text", "video_prompt_too_long"},
		{"marker", "video_invalid_reference", "@image99 private-text", "video_invalid_reference"},
		{"duration", "invalid_zbc_video_request", "ZBC video seconds must match this model's supported durations", "video_invalid_duration"},
		{"duration bound", "invalid_seconds", "private-text", "video_invalid_duration"},
		{"URL", "invalid_zbc_video_request", "ZBC video reference URLs must use HTTPS", "video_invalid_reference"},
		{"reference duration", "invalid_zenveo_video_request", "reference videos must be readable MP4 files of at most 45 seconds", "video_invalid_reference"},
		{"reference limit", "invalid_zenveo_video_request", "当前模型最多支持 2 张参考图，已提交 4 张", "video_invalid_reference"},
		{"ratio", "invalid_gway_video_request", "video aspect ratio is not available for this model", "video_invalid_aspect_ratio"},
		{"resolution", "invalid_video_request", "unsupported video resolution: " + sensitiveResolution, "video_invalid_resolution"},
		{"model", "invalid_zbc_video_request", "ZBCAPI video model duration profile is unavailable", "video_invalid_model"},
		{"format", "invalid_zbc_video_request", "ZBC video requires JSON or a video form", "video_invalid_format"},
		{"prompt", "invalid_request", "prompt is required", "video_invalid_prompt"},
		{"unknown detail", "invalid_request", "private-detail https://private.invalid", "video_invalid_request"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := localVideoLogDB(t)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos?key=private-query", strings.NewReader("private-body"))
			c.Request.Header.Set("Authorization", "Bearer private-credential")
			c.Set("id", 17)
			c.Set("username", "video-test")
			c.Set("group", "default")
			c.Set("token_id", 23)
			c.Set("token_name", "test token")
			c.Set("token_key", "private-token")
			c.Set("original_model", "Y1-seedance2.5-480-v1")
			c.Set("channel_id", 88)
			c.Set("channel_key", "private-channel")
			c.Set(common.RequestIdKey, "video-validation")
			taskErr := &taskdto.TaskError{LocalError: true, StatusCode: 400, Code: tc.code, Message: tc.message,
				Error: errors.New("private-error"), Data: "private-data"}
			before := *taskErr
			service.RecordLocalVideoValidation(c, taskErr)
			assert.Equal(t, before, *taskErr)
			assert.False(t, c.Writer.Written())
			assert.Equal(t, 88, c.GetInt("channel_id"))
			var logs []model.Log
			require.NoError(t, db.Find(&logs).Error)
			require.Len(t, logs, 1)
			entry := logs[0]
			assert.Equal(t, model.LogTypeError, entry.Type)
			assert.Equal(t, 17, entry.UserId)
			assert.Equal(t, "video-test", entry.Username)
			assert.Equal(t, "default", entry.Group)
			assert.Equal(t, 23, entry.TokenId)
			assert.Equal(t, "test token", entry.TokenName)
			assert.Equal(t, "video-validation", entry.RequestId)
			assert.Equal(t, "Y1-seedance2.5-480-v1", entry.ModelName)
			assert.Zero(t, entry.ChannelId)
			assert.Zero(t, entry.Quota)
			assert.NotEmpty(t, entry.Content)
			assert.NotContains(t, entry.Content, tc.message)
			assert.NotContains(t, entry.Content, "private")
			record, err := common.Marshal(entry)
			require.NoError(t, err)
			assert.NotContains(t, string(record), sensitiveResolution)
			assert.NotContains(t, string(record), "private-")
			var meta map[string]any
			require.NoError(t, common.UnmarshalJsonStr(entry.Other, &meta))
			assert.Equal(t, map[string]any{
				"request_path": "/v1/videos", "error_type": "local_video_validation",
				"error_code": tc.reason, "status_code": float64(400),
				"admin_info": map[string]any{"channel_id": float64(0)},
			}, meta)

			admin := entry
			model.FormatAdminLogs([]*model.Log{&admin})
			assert.JSONEq(t, entry.Other, admin.Other)
			ownerLogs, err := model.GetLogByTokenId(entry.TokenId)
			require.NoError(t, err)
			require.Len(t, ownerLogs, 1)
			var publicMeta map[string]any
			require.NoError(t, common.UnmarshalJsonStr(ownerLogs[0].Other, &publicMeta))
			assert.Equal(t, map[string]any{
				"request_path": "/v1/videos", "error_type": "local_video_validation",
				"error_code": tc.reason, "status_code": float64(400),
			}, publicMeta)
		})
	}
}

func TestLocalVideoValidationExclusions(t *testing.T) {
	db := localVideoLogDB(t)
	for _, tc := range []struct {
		name, method, path, code string
		status                   int
		local                    bool
	}{
		{"fetch", "GET", "/v1/videos", "invalid_request", 400, true},
		{"remix", "POST", "/v1/videos/123/remix", "invalid_request", 400, true},
		{"similar route", "POST", "/pg/videos/upload", "invalid_request", 413, true},
		{"upstream", "POST", "/v1/videos", "invalid_request", 400, false},
		{"upstream size", "POST", "/v1/videos", "read_request_body_failed", 413, false},
		{"upstream marked local", "POST", "/v1/videos", "task_failed", 400, true},
		{"auth", "POST", "/v1/videos", "access_denied", 400, true},
		{"quota", "POST", "/v1/videos", "insufficient_user_quota", 400, true},
		{"price", "POST", "/v1/videos", "model_price_error", 400, true},
		{"forbidden", "POST", "/v1/videos", "invalid_request", 403, true},
		{"rate limit", "POST", "/v1/videos", "invalid_request", 429, true},
		{"server error", "POST", "/v1/videos", "invalid_request", 500, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(tc.method, tc.path, nil)
			c.Set("id", 17)
			service.RecordLocalVideoValidation(c, &taskdto.TaskError{
				LocalError: tc.local, StatusCode: tc.status, Code: tc.code, Message: "unsupported video duration",
			})
			var rows int64
			require.NoError(t, db.Model(&model.Log{}).Count(&rows).Error)
			assert.Zero(t, rows)
		})
	}
}

func TestLocalVideoValidationContext(t *testing.T) {
	db := localVideoLogDB(t)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/pg/video/generations", nil)
	taskErr := &taskdto.TaskError{LocalError: true, StatusCode: 400, Code: "invalid_request"}
	service.RecordLocalVideoValidation(c, taskErr) // No authenticated user.
	c.Set("id", 17)
	constant.ErrorLogEnabled = false
	service.RecordLocalVideoValidation(c, taskErr)
	constant.ErrorLogEnabled = true
	common.SetContextKey(c, constant.ContextKeyUpstreamRequestAttempted, true)
	service.RecordLocalVideoValidation(c, taskErr)
	common.SetContextKey(c, constant.ContextKeyUpstreamRequestAttempted, false)
	service.RecordLocalVideoValidation(c, nil)
	var logs []model.Log
	require.NoError(t, db.Find(&logs).Error)
	require.Empty(t, logs)

	c.Set("original_model", "https://private.invalid/model")
	c.Set("token_name", "private-key")
	c.Set("token_key", "private-key")
	service.RecordLocalVideoValidation(c, taskErr)
	require.NoError(t, db.Find(&logs).Error)
	require.Len(t, logs, 1)
	assert.Empty(t, logs[0].ModelName)
	assert.Empty(t, logs[0].TokenName)
	assert.Zero(t, logs[0].TokenId)
}
