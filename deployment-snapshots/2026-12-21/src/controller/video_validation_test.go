package controller

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const directVideoModel = "Y1-seedance2.5-480-v1"

type videoFixtureTransport func(*http.Request) (*http.Response, error)

func (f videoFixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func directVideoFixture(t *testing.T, transport videoFixtureTransport) (*gin.Engine, int) {
	t.Helper()
	require.NoError(t, i18n.Init())
	_, _, userID := setupStudioJobsTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Token{}, &model.ChannelStatusCheck{}))
	token := &model.Token{UserId: userID, Name: "fixture", Group: "default", Key: "fixture-private-key", RemainQuota: 10_000_000}
	require.NoError(t, model.DB.Create(token).Error)
	const profile = `{"provider":"zbcapi","zbcapi_unit_price":"0.26","video":{"currency":"USD","billing_unit":"second","durations":[5,10]}}`
	require.NoError(t, model.DB.Create(&model.Model{ModelName: directVideoModel, Tags: "zbcapi", Status: 1, Parameters: profile}).Error)
	url, mapping := "https://openzbc.top", `{"Y1-seedance2.5-480-v1":"alias","alias":"sd2.5-gw-jm-480p-lj"}`
	channel := &model.Channel{Id: model.ZBCAPIVideoChannelID, Type: constant.ChannelTypeOpenAI, Key: "dummy-channel-key",
		Status: common.ChannelStatusEnabled, Name: "test-video", Group: "default", Models: directVideoModel, BaseURL: &url, ModelMapping: &mapping}
	require.NoError(t, model.DB.Create(channel).Error)
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: directVideoModel, ChannelId: channel.Id, Enabled: true}).Error)
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	client := service.GetHttpClient()
	before, logging := client.Transport, constant.ErrorLogEnabled
	client.Transport, constant.ErrorLogEnabled = transport, true
	t.Cleanup(func() { client.Transport, constant.ErrorLogEnabled = before, logging })
	t.Cleanup(func() {
		// BillingSession refunds wallet and token asynchronously. Wait before
		// the in-memory database and cache settings are restored.
		require.Eventually(t, func() bool {
			var pending int64
			if model.DB.Model(&model.WalletPreConsumeRecord{}).Where("status NOT IN ?", []string{"settled", "refunded"}).Count(&pending).Error != nil || pending != 0 {
				return false
			}
			var current model.Token
			var user model.User
			return model.DB.First(&current, token.Id).Error == nil && model.DB.First(&user, userID).Error == nil &&
				current.RemainQuota == user.Quota
		}, 3*time.Second, 10*time.Millisecond)
	})
	router := gin.New()
	router.Use(func(c *gin.Context) {
		defer common.CleanupBodyStorage(c)
		user, err := model.GetUserCache(userID)
		require.NoError(t, err)
		user.WriteContext(c)
		require.NoError(t, middleware.SetupContextForToken(c, token))
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
		c.Set(common.RequestIdKey, "fixture-request")
		c.Next()
	})
	router.POST("/v1/videos", middleware.Distribute(), RelayTask)
	router.POST("/v1/video/generations", middleware.Distribute(), RelayTask)
	router.POST("/v1/chat/completions", middleware.Distribute(), func(c *gin.Context) { t.Fatal("unexpected relay") })
	return router, userID
}

func TestLocalVideoRejections(t *testing.T) {
	for _, tc := range []struct {
		name, path, body, reason string
	}{
		{"bad JSON", "/v1/videos", `{"prompt":"private-note",`, "video_invalid_body"},
		{"no model", "/v1/video/generations", `{"prompt":"private-note"}`, "video_missing_model"},
		{"unsupported duration", "/v1/videos", `{"model":"Y1-seedance2.5-480-v1","prompt":"private-note","seconds":6}`, "video_invalid_duration"},
		{"reference URL", "/v1/videos", `{"model":"Y1-seedance2.5-480-v1","prompt":"private-note","seconds":5,"images":["http://example.invalid/private-url"]}`, "video_invalid_reference"},
		{"out of range", "/v1/videos", `{"model":"Y1-seedance2.5-480-v1","prompt":"private-note @image2","seconds":5,"images":["https://example.invalid/private-url"]}`, "video_invalid_reference"},
		{"zero index", "/v1/video/generations", `{"model":"Y1-seedance2.5-480-v1","prompt":"private-note @image0","seconds":5,"images":["https://example.invalid/private-url"]}`, "video_invalid_reference"},
		{"wrong media", "/v1/videos", `{"model":"Y1-seedance2.5-480-v1","prompt":"private-note @video1","seconds":5,"images":["https://example.invalid/private-url"]}`, "video_invalid_reference"},
		{"ambiguous image", "/v1/videos", `{"model":"Y1-seedance2.5-480-v1","prompt":"private-note","seconds":5,"images":["https://example.invalid/first"],"input_reference":"https://example.invalid/second"}`, "video_invalid_reference"},
		{"insecure alias", "/v1/videos", `{"model":"Y1-seedance2.5-480-v1","prompt":"private-note","seconds":5,"image":"http://example.invalid/private-url"}`, "video_invalid_reference"},
		{"too long after markers", "/v1/videos", "multipart", "video_prompt_too_long"},
		{"unrelated endpoint", "/v1/chat/completions", `{"prompt":"private-note"}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			router, uid := directVideoFixture(t, func(req *http.Request) (*http.Response, error) {
				calls++
				return nil, fmt.Errorf("unexpected upstream attempt")
			})
			var payload bytes.Buffer
			contentType := "application/json"
			if tc.body == "multipart" {
				w := multipart.NewWriter(&payload)
				require.NoError(t, w.WriteField("model", directVideoModel))
				require.NoError(t, w.WriteField("seconds", "5"))
				require.NoError(t, w.WriteField("prompt", strings.Repeat("x", 14992)))
				part, err := w.CreateFormFile("input_reference", "private-name.png")
				require.NoError(t, err)
				_, err = part.Write([]byte("private-note"))
				require.NoError(t, err)
				require.NoError(t, w.Close())
				contentType = w.FormDataContentType()
			} else {
				payload.WriteString(tc.body)
			}
			req := httptest.NewRequest(http.MethodPost, tc.path+"?x=private-query", &payload)
			req.Header.Set("Content-Type", contentType)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			require.Equal(t, 400, rec.Code, rec.Body.String())
			assert.Zero(t, calls)
			var holds, tasks int64
			require.NoError(t, model.DB.Model(&model.WalletPreConsumeRecord{}).Count(&holds).Error)
			require.NoError(t, model.DB.Model(&model.Task{}).Count(&tasks).Error)
			assert.Zero(t, holds)
			assert.Zero(t, tasks)
			balance, err := model.GetUserQuota(uid, false)
			require.NoError(t, err)
			assert.Equal(t, 10_000_000, balance)
			var token model.Token
			require.NoError(t, model.DB.First(&token).Error)
			assert.Equal(t, 10_000_000, token.RemainQuota)
			var logs []model.Log
			require.NoError(t, model.LOG_DB.Find(&logs).Error)
			if tc.reason == "" {
				assert.Empty(t, logs)
				return
			}
			require.Len(t, logs, 1)
			entry := logs[0]
			assert.Equal(t, uid, entry.UserId)
			assert.Equal(t, token.Id, entry.TokenId)
			assert.Equal(t, "fixture-request", entry.RequestId)
			assert.Zero(t, entry.ChannelId)
			assert.Equal(t, model.LogTypeError, entry.Type)
			assert.Zero(t, entry.Quota)
			assert.NotContains(t, entry.Content+entry.Other, "private-")
			assert.NotContains(t, entry.Content+entry.Other, "dummy-channel-key")
			var meta map[string]any
			require.NoError(t, common.UnmarshalJsonStr(entry.Other, &meta))
			assert.Equal(t, tc.path, meta["request_path"])
			assert.Equal(t, float64(400), meta["status_code"])
			assert.Equal(t, "local_video_validation", meta["error_type"])
			assert.Equal(t, tc.reason, meta["error_code"])
			if strings.Contains(tc.body, directVideoModel) || tc.body == "multipart" {
				assert.Equal(t, directVideoModel, entry.ModelName)
			}
		})
	}
}

func TestVideoDirectSubmission(t *testing.T) {
	for _, field := range []string{"images", "input_reference", "image"} {
		t.Run(field, func(t *testing.T) {
			checkVideoDirectSubmission(t, field)
		})
	}
}

func checkVideoDirectSubmission(t *testing.T, field string) {
	t.Helper()
	calls := 0
	var operationID string
	router, uid := directVideoFixture(t, func(req *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, "/v1/videos", req.URL.Path)
		operationID = req.Header.Get("Idempotency-Key")
		require.NotEmpty(t, operationID)
		var sent map[string]any
		require.NoError(t, common.DecodeJson(req.Body, &sent))
		assert.Equal(t, "sd2.5-gw-jm-480p-lj", sent["model"])
		assert.Equal(t, "pan\n\n@image1", sent["prompt"])
		assert.Equal(t, []any{"https://example.invalid/first"}, sent["images"])
		assert.NotContains(t, sent, "input_reference")
		assert.NotContains(t, sent, "image")
		assert.Equal(t, false, sent["watermark"])
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(
			`{"id":"accepted-fixture","object":"video","status":"queued"}`))}, nil
	})
	const ref = "https://example.invalid/first"
	input := map[string]any{"model": directVideoModel, "seconds": 5, "prompt": "pan", field: ref, "watermark": false}
	if field == "images" {
		input[field] = []string{ref}
	}
	raw, err := common.Marshal(input)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/v1/videos", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, 200, rec.Code, rec.Body.String())
	assert.Equal(t, 1, calls)
	var tasks []model.Task
	require.NoError(t, model.DB.Find(&tasks).Error)
	require.Len(t, tasks, 1)
	assert.Equal(t, constant.TaskActionImageToVideo, tasks[0].Action)
	assert.Equal(t, operationID, tasks[0].TaskID)
	assert.Equal(t, "accepted-fixture", tasks[0].PrivateData.UpstreamTaskID)
	assert.Equal(t, 650000, tasks[0].Quota)
	balance, err := model.GetUserQuota(uid, false)
	require.NoError(t, err)
	assert.Equal(t, 10_000_000-650000, balance)
	var holds []model.WalletPreConsumeRecord
	require.NoError(t, model.DB.Find(&holds).Error)
	require.Len(t, holds, 1)
	assert.Equal(t, "settled", holds[0].Status)
	assert.EqualValues(t, 650000, holds[0].ActualQuota)
	var errors int64
	require.NoError(t, model.LOG_DB.Model(&model.Log{}).Where("type = ?", model.LogTypeError).Count(&errors).Error)
	assert.Zero(t, errors)
}

func TestVideoDirectAmbiguousResponse(t *testing.T) {
	calls := 0
	router, uid := directVideoFixture(t, func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 502, Header: make(http.Header),
			Body: io.NopCloser(strings.NewReader(`{"error":{"message":"receipt unavailable"}}`))}, nil
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/videos", strings.NewReader(
		`{"model":"Y1-seedance2.5-480-v1","seconds":5,"prompt":"pan","images":["https://example.invalid/first"]}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, 502, rec.Code, rec.Body.String())
	assert.Equal(t, 1, calls, "never replay a submission after an uncertain response")
	require.Eventually(t, func() bool {
		balance, err := model.GetUserQuota(uid, false)
		var token model.Token
		return err == nil && balance == 10_000_000 && model.DB.First(&token).Error == nil && token.RemainQuota == balance
	}, 3*time.Second, 10*time.Millisecond)
	var holds []model.WalletPreConsumeRecord
	require.NoError(t, model.DB.Find(&holds).Error)
	require.Len(t, holds, 1)
	assert.Equal(t, "refunded", holds[0].Status)
	assert.Zero(t, holds[0].ActualQuota)
	var errors []model.Log
	require.NoError(t, model.LOG_DB.Where("type = ?", model.LogTypeError).Find(&errors).Error)
	require.Len(t, errors, 1)
	assert.Equal(t, model.ZBCAPIVideoChannelID, errors[0].ChannelId)
	assert.NotContains(t, errors[0].Other, "local_video_validation")
}
