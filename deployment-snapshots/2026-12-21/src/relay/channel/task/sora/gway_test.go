package sora

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestGwayBillingUnitsAndForwardedRequest(t *testing.T) {
	before := ratio_setting.ModelPrice2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(before)) })
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"demo":0.3,"demo-480p":0.3,"demo-720p":0.45}`))
	for _, unit := range []string{"request", "second"} {
		for _, seconds := range []int{5, 15} {
			fields := map[string]any{"model": "demo", "prompt": "test", "seconds": seconds, "resolution": "720p", "watermark": false}
			profile := gwayVideoProfile{Currency: "CNY", BillingUnit: unit, Durations: []int{5, 15}, Resolutions: []string{"480p", "720p"}}
			billing, err := normalizeGwayVideo(fields, profile)
			require.NoError(t, err)
			// The same 0.45 retail rate rounds up in steps of 0.50 per request or 0.02 per second.
			quantity, wantUnitPrice := 1, 0.50
			if unit == "second" {
				quantity, wantUnitPrice = seconds, 0.46
			}
			assert.Equal(t, quantity, billing.Quantity)
			assert.Equal(t, wantUnitPrice, billing.UnitPrice)
			body, err := buildGwayVideoBody(billing, "upstream-demo")
			require.NoError(t, err)
			data, err := io.ReadAll(body)
			require.NoError(t, err)
			var sent map[string]any
			require.NoError(t, common.Unmarshal(data, &sent))
			assert.Equal(t, float64(seconds), sent["duration"])
			assert.Equal(t, "upstream-demo", sent["model"])
			assert.Equal(t, false, sent["watermark"])
			assert.NotContains(t, sent, "seconds")
		}
	}
}

func TestGwayRejectsInvalidBillingParameters(t *testing.T) {
	before := ratio_setting.ModelPrice2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(before)) })
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"demo":0.3,"demo-720p":0.45}`))
	profile := gwayVideoProfile{Currency: "CNY", BillingUnit: "second", Durations: []int{5, 15}, Resolutions: []string{"720p"}}
	for _, payload := range []string{
		`{"model":"demo","prompt":"x","seconds":0}`,
		`{"model":"demo","prompt":"x","seconds":-1}`,
		`{"model":"demo","prompt":"x","seconds":1.5}`,
		`{"model":"demo","prompt":"x","duration":"18446744073709551615"}`,
		`{"model":"demo","prompt":"x","seconds":5,"duration":15}`,
		`{"model":"demo","prompt":"x","seconds":31}`,
		`{"model":"demo","prompt":"x","resolution":"1080p"}`,
		`{"model":"demo","prompt":"x","n":2}`,
		`{"model":"demo","prompt":"x","metadata":{"n":2}}`,
		`{"model":"demo","prompt":"x","seconds":5,"metadata":{"seconds":15}}`,
	} {
		var fields map[string]any
		require.NoError(t, common.UnmarshalJsonStr(payload, &fields))
		_, err := normalizeGwayVideo(fields, profile)
		require.Error(t, err, payload)
	}
	profile.RequireDuration = true
	_, err := normalizeGwayVideo(map[string]any{"model": "demo", "prompt": "x"}, profile)
	require.Error(t, err)
}

func TestGwayPollingPreservesResultURLAndFailures(t *testing.T) {
	a := &TaskAdaptor{}
	task := &model.Task{TaskID: "task_public", PrivateData: model.TaskPrivateData{UpstreamTaskID: "provider-id"}}
	resp := &http.Response{StatusCode: http.StatusOK}
	result, err := a.ParseTaskResult(task, resp, []byte(`{"id":"provider-id","status":"completed","progress":100,"result_urls":["https://example.com/video.mp4"]}`))
	require.NoError(t, err)
	assert.Equal(t, model.TaskStatusSuccess, result.Status)
	assert.Equal(t, "https://example.com/video.mp4", result.Url)
	result, err = a.ParseTaskResult(task, resp, []byte(`{"id":"provider-id","status":"failed","error":{"message":"provider rejected"}}`))
	require.NoError(t, err)
	assert.Equal(t, model.TaskStatusFailure, result.Status)
	assert.Equal(t, "provider rejected", result.Reason)
}

func TestGwayWalletChargeAndFailureRefund(t *testing.T) {
	mockGwayTransport(t, func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, "/v1/media/upload", req.URL.Path)
		require.NoError(t, req.ParseMultipartForm(1<<20))
		defer req.MultipartForm.RemoveAll()
		assert.Equal(t, "image", req.FormValue("kind"))
		file, _, err := req.FormFile("file")
		require.NoError(t, err)
		actual, err := io.ReadAll(file)
		require.NoError(t, err)
		require.NoError(t, file.Close())
		assert.Equal(t, []byte("reference-image-bytes"), actual)
		return gwayMockResponse(http.StatusOK, `{"success":true,"data":{"items":[{"url":"https://media.example/reference.png"}]}}`), nil
	})
	beforePrices := ratio_setting.ModelPrice2JSONString()
	oldDB, oldLogDB := model.DB, model.LOG_DB
	oldRedis, oldBatch, oldLog := common.RedisEnabled, common.BatchUpdateEnabled, common.LogConsumeEnabled
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	model.DB, model.LOG_DB = db, db
	common.RedisEnabled, common.BatchUpdateEnabled, common.LogConsumeEnabled = false, false, true
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLogDB
		common.RedisEnabled, common.BatchUpdateEnabled, common.LogConsumeEnabled = oldRedis, oldBatch, oldLog
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(beforePrices))
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, db.AutoMigrate(
		&model.User{}, &model.Token{}, &model.Channel{}, &model.Task{}, &model.Log{}, &model.WalletPreConsumeRecord{},
		&model.Ability{}, &model.Model{}, &model.Vendor{},
	))
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"request-demo":0.6,"request-demo-720p":1.2,"second-demo":0.3,"second-demo-720p":0.45,"seedance-2.0-g5":0.65,"seedance-2.0-g5-720p":0.65}`))
	for index, tc := range []struct {
		name      string
		unit      string
		seconds   int
		charge    int
		multipart bool
	}{
		{"request-demo", "request", 5, 750000, false},
		{"request-demo", "request", 15, 750000, false},
		{"second-demo", "second", 5, 1150000, false},
		{"second-demo", "second", 15, 3450000, false},
		{"seedance-2.0-g5", "request", 4, 500000, false},
		{"seedance-2.0-g5", "request", 15, 500000, false},
		{"seedance-2.0-g5", "request", 4, 500000, true},
		{"seedance-2.0-g5", "request", 15, 500000, true},
	} {
		id := index + 1810
		const initial = 10000000
		require.NoError(t, db.Create(&model.User{Id: id, Username: strconv.Itoa(id), AffCode: strconv.Itoa(id), Quota: initial}).Error)
		token := &model.Token{Id: id, UserId: id, Key: tc.name + strconv.Itoa(id), Name: "gway-test", RemainQuota: initial}
		require.NoError(t, db.Create(token).Error)
		require.NoError(t, db.Create(&model.Channel{Id: id, Name: tc.name, Key: "test"}).Error)
		require.NoError(t, db.Where("model_name = ?", tc.name).Delete(&model.Model{}).Error)
		parameters, err := common.Marshal(map[string]any{
			"provider": "gway", "video": gwayVideoProfile{
				Currency: []string{"CNY", "USD"}[index%2], BillingUnit: tc.unit, Durations: []int{5, 4, 15}, Resolutions: []string{"720p"},
			},
		})
		require.NoError(t, err)
		require.NoError(t, db.Create(&model.Model{ModelName: tc.name, Status: 1, Parameters: string(parameters)}).Error)
		payload, err := common.Marshal(map[string]any{"model": tc.name, "prompt": "test", "seconds": strconv.Itoa(tc.seconds)})
		require.NoError(t, err)
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", bytes.NewReader(payload))
		c.Request.Header.Set("Content-Type", "application/json")
		reference := []byte("reference-image-bytes")
		if tc.multipart {
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			require.NoError(t, writer.WriteField("model", tc.name))
			require.NoError(t, writer.WriteField("prompt", "test"))
			require.NoError(t, writer.WriteField("seconds", strconv.Itoa(tc.seconds)))
			require.NoError(t, writer.WriteField("resolution", "720p"))
			part, err := writer.CreateFormFile("input_reference", "reference.png")
			require.NoError(t, err)
			_, err = part.Write(reference)
			require.NoError(t, err)
			require.NoError(t, writer.Close())
			c.Request = httptest.NewRequest(http.MethodPost, "/api/video-studio/jobs/videos", &body)
			c.Request.Header.Set("Content-Type", writer.FormDataContentType())
		}
		info := &relaycommon.RelayInfo{
			UserId: id, TokenId: id, TokenKey: token.Key, OriginModelName: tc.name, UsingGroup: "default", ForcePreConsume: true,
			UserSetting:   dto.UserSetting{BillingPreference: "wallet_only"},
			ChannelMeta:   &relaycommon.ChannelMeta{ChannelId: id, ChannelBaseUrl: "https://www.gway.dev", UpstreamModelName: tc.name},
			TaskRelayInfo: &relaycommon.TaskRelayInfo{},
		}
		a := &TaskAdaptor{}
		a.Init(info)
		require.Nil(t, a.ValidateRequestAndSetAction(c, info))
		forwarded, err := a.BuildRequestBody(c, info)
		require.NoError(t, err)
		var body map[string]any
		require.NoError(t, common.DecodeJson(forwarded, &body))
		assert.Equal(t, float64(tc.seconds), body["duration"])
		assert.NotContains(t, body, "seconds")
		if tc.multipart {
			assert.Equal(t, []any{"https://media.example/reference.png"}, body["images"])
		}
		info.PriceData, err = helper.ModelPriceHelperPerCall(c, info)
		require.NoError(t, err)
		for name, ratio := range a.EstimateBilling(c, info) {
			info.PriceData.AddOtherRatio(name, ratio)
		}
		info.PriceData.Quota = common.QuotaFromFloat(info.PriceData.ApplyOtherRatiosToFloat(float64(info.PriceData.Quota)))
		assert.InDelta(t, tc.charge, info.PriceData.Quota, 1)
		require.Nil(t, service.PreConsumeBilling(c, info.PriceData.Quota, info))
		task := &model.Task{
			TaskID: token.Key, UserId: id, ChannelId: id, Quota: info.PriceData.Quota, Group: "default",
			PrivateData: model.TaskPrivateData{TokenId: id, BillingSource: service.BillingSourceWallet},
		}
		require.NoError(t, db.Create(task).Error)
		require.NoError(t, service.SettleBilling(c, info, info.PriceData.Quota))
		service.LogTaskConsumption(c, info, task)
		var user model.User
		require.NoError(t, db.First(&user, id).Error)
		assert.InDelta(t, tc.charge, initial-user.Quota, 1)
		require.True(t, service.RefundTaskQuota(context.Background(), task, "mock upstream failure"))
		require.NoError(t, db.First(&user, id).Error)
		require.NoError(t, db.First(token, id).Error)
		assert.Equal(t, initial, user.Quota)
		assert.Equal(t, initial, token.RemainQuota)
		common.CleanupBodyStorage(c)
	}
}
