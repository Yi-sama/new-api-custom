package sora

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
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func zenveoTestCatalog(t *testing.T, prices string) *gorm.DB {
	t.Helper()
	oldDB, oldPrices := model.DB, ratio_setting.ModelPrice2JSONString()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() {
		model.DB = oldDB
		require.NoError(t, conn.Close())
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(oldPrices))
	})
	model.DB = db
	require.NoError(t, db.AutoMigrate(&model.Model{}))
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(prices))
	return db
}

func zenveoTestRequest(t *testing.T, name string, body io.Reader, contentType string) (*gin.Context, *relaycommon.RelayInfo, *TaskAdaptor) {
	t.Helper()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", body)
	c.Request.Header.Set("Content-Type", contentType)
	t.Cleanup(func() { common.CleanupBodyStorage(c) })
	info := &relaycommon.RelayInfo{
		OriginModelName: name, UsingGroup: "default",
		ChannelMeta:   &relaycommon.ChannelMeta{ChannelId: 90, ChannelBaseUrl: "https://zenveo.vip", UpstreamModelName: name},
		TaskRelayInfo: &relaycommon.TaskRelayInfo{},
	}
	a := &TaskAdaptor{}
	a.Init(info)
	return c, info, a
}

func TestZenveoSyncedVideoPricing(t *testing.T) {
	const name = "Y2-dola2.5-720-69d17e23-v1"
	const profile = `{"provider":"zenveo","fixed_resolution":true,"reference_limits":{"images":9,"videos":0,"audios":0},
		"video":{"currency":"USD","billing_unit":"request","durations":[5,15],"resolutions":["720p"],"require_duration":true},
		"zenveo_tariff":{"unit":"request","generation":{"720p":"1.00"},"reference":{"720p":"0"}}}`
	db := zenveoTestCatalog(t, `{"`+name+`":1.5,"Y2-second":0.26,"Y2-second-720p":9}`)
	require.NoError(t, db.Create(&model.Model{ModelName: name, Status: 1, Parameters: profile}).Error)
	t.Run("canvas reference image without legacy resolution price", func(t *testing.T) {
		var uploads, submissions int
		mockGwayTransport(t, func(req *http.Request) (*http.Response, error) {
			if req.URL.Path == "/v1/videos" {
				submissions++
				require.Equal(t, 1, uploads)
				assert.Equal(t, "application/json", req.Header.Get("Content-Type"))
				assert.Equal(t, "Bearer fixture-key", req.Header.Get("Authorization"))
				var sent map[string]any
				require.NoError(t, common.DecodeJson(req.Body, &sent))
				assert.Equal(t, map[string]any{"model": "dola2.5", "prompt": "test", "seconds": "15", "ratio": "9:16", "images": []any{"https://media.example/ref.png?sig=abc"}}, sent)
				return gwayMockResponse(200, `{"id":"fixture-job"}`), nil
			}
			uploads++
			require.Equal(t, "https://zenveo.vip/v1/media", req.URL.String())
			require.Equal(t, "Bearer fixture-key", req.Header.Get("Authorization"))
			require.NoError(t, req.ParseMultipartForm(1<<20))
			defer req.MultipartForm.RemoveAll()
			require.Empty(t, req.MultipartForm.Value)
			file, _, err := req.FormFile("file")
			require.NoError(t, err)
			defer file.Close()
			data, err := io.ReadAll(file)
			require.NoError(t, err)
			assert.Equal(t, "image fixture", string(data))
			return gwayMockResponse(200, `{"url":"https://media.example/ref.png?sig=abc","expires_at":4102444800}`), nil
		})
		var payload bytes.Buffer
		w := multipart.NewWriter(&payload)
		for key, value := range map[string]string{"model": name, "prompt": "test", "mode": "reference", "seconds": "15", "resolution": "720p", "aspect_ratio": "9:16"} {
			require.NoError(t, w.WriteField(key, value))
		}
		f, err := w.CreateFormFile("input_reference", "test.png")
		require.NoError(t, err)
		_, err = f.Write([]byte("image fixture"))
		require.NoError(t, err)
		require.NoError(t, w.Close())
		c, info, a := zenveoTestRequest(t, name, &payload, w.FormDataContentType())
		a.apiKey = "fixture-key"
		c.Set("model_mapping", `{"`+name+`":"dola2.5"}`)
		require.Nil(t, a.ValidateRequestAndSetAction(c, info))
		require.NoError(t, helper.ModelMappedHelper(c, info, nil))
		price, err := helper.ModelPriceHelperPerCall(c, info)
		require.NoError(t, err)
		assert.Equal(t, 1.5, price.ModelPrice)
		assert.Equal(t, 750000, price.Quota)
		assert.Empty(t, a.EstimateBilling(c, info))
		body, err := a.BuildRequestBody(c, info)
		require.NoError(t, err)
		require.Equal(t, 1, uploads)
		resp, err := a.DoRequest(c, info, body)
		require.NoError(t, err)
		defer resp.Body.Close()
		assert.Equal(t, 1, submissions)
	})
	t.Run("text framing aliases and automatic framing", func(t *testing.T) {
		for _, tt := range []struct{ extra, want string }{
			{`,"aspect_ratio":"auto"`, ""}, {`,"ratio":"16:9"`, "16:9"}, {`,"aspect_ratio":"1:1"`, "1:1"},
			{`,"ratio":"9:16","aspect_ratio":"16:9"`, "reject"},
		} {
			c, info, a := zenveoTestRequest(t, name, strings.NewReader(`{"model":"`+name+`","prompt":"test","seconds":"15"`+tt.extra+`}`), "application/json")
			common.SetContextKey(c, constant.ContextKeyStudioJobID, "studio")
			rejection := a.ValidateRequestAndSetAction(c, info)
			if tt.want == "reject" {
				require.NotNil(t, rejection)
				continue
			}
			require.Nil(t, rejection)
			out, err := a.BuildRequestBody(c, info)
			require.NoError(t, err)
			var sent map[string]any
			require.NoError(t, common.DecodeJson(out, &sent))
			assert.NotContains(t, sent, "aspect_ratio")
			if tt.want == "" {
				assert.NotContains(t, sent, "ratio")
			} else {
				assert.Equal(t, tt.want, sent["ratio"])
			}
		}
	})
	t.Run("bad media stops submission even after a valid first upload", func(t *testing.T) {
		for _, reply := range []struct {
			status int
			body   string
		}{
			{400, `{"error":"not an image"}`}, {200, `{"data":{"url":"https://media.example/invalid"}}`},
			{200, `{"url":"http://media.example/invalid"}`}, {200, `{"url":"https://media.example/expired","expires_at":1}`},
		} {
			uploads := 0
			mockGwayTransport(t, func(req *http.Request) (*http.Response, error) {
				require.Equal(t, "/v1/media", req.URL.Path)
				uploads++
				if uploads == 1 {
					return gwayMockResponse(200, `{"url":"https://media.example/first","expires_at":4102444800}`), nil
				}
				return gwayMockResponse(reply.status, reply.body), nil
			})
			var b bytes.Buffer
			w := multipart.NewWriter(&b)
			for k, v := range map[string]string{"model": name, "prompt": "fixture", "seconds": "15"} {
				require.NoError(t, w.WriteField(k, v))
			}
			for _, n := range []string{"a.png", "b.png"} {
				part, err := w.CreateFormFile("input_reference", n)
				require.NoError(t, err)
				_, err = part.Write([]byte("fixture"))
				require.NoError(t, err)
			}
			require.NoError(t, w.Close())
			c, info, a := zenveoTestRequest(t, name, &b, w.FormDataContentType())
			require.Nil(t, a.ValidateRequestAndSetAction(c, info))
			body, err := a.BuildRequestBody(c, info)
			require.Error(t, err)
			require.Nil(t, body)
			assert.Equal(t, 2, uploads)
		}
	})
	t.Run("per second ignores unrelated legacy price and charges once", func(t *testing.T) {
		p := strings.NewReplacer(`"request"`, `"second"`, `"1.00"`, `"0.22"`).Replace(profile)
		require.NoError(t, db.Create(&model.Model{ModelName: "Y2-second", Status: 1, Parameters: p}).Error)
		body := `{"model":"Y2-second","prompt":"test","seconds":15,"mode":"text","metadata":{"resolution":"720p","watermark":false}}`
		c, info, a := zenveoTestRequest(t, "Y2-second", strings.NewReader(body), "application/json")
		c.Set("model_mapping", `{"Y2-second":"upstream-name"}`)
		require.Nil(t, a.ValidateRequestAndSetAction(c, info))
		require.NoError(t, helper.ModelMappedHelper(c, info, nil))
		price, err := helper.ModelPriceHelperPerCall(c, info)
		require.NoError(t, err)
		assert.Equal(t, 3.9, price.ModelPrice)
		assert.Equal(t, 1950000, price.Quota)
		assert.Empty(t, a.EstimateBilling(c, info))
		out, err := a.BuildRequestBody(c, info)
		require.NoError(t, err)
		var fields map[string]any
		require.NoError(t, common.DecodeJson(out, &fields))
		assert.Equal(t, map[string]any{"model": "upstream-name", "prompt": "test", "seconds": "15", "watermark": false}, fields)
	})
	for _, tc := range []struct{ label, fields, want string }{
		{"duration", `"seconds":16`, "unsupported video duration"},
		{"conflict", `"seconds":15,"metadata":{"seconds":5}`, "conflicting"},
		{"resolution", `"seconds":15,"resolution":"1080p"`, "unsupported video resolution"},
		{"forbidden reference", `"seconds":15,"videos":["https://example.invalid/example.mp4"]`, "当前模型不支持上传参考视频"},
		{"count", `"seconds":15,"n":2`, "exactly one output"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			body := `{"model":"` + name + `","prompt":"test",` + tc.fields + `}`
			c, info, a := zenveoTestRequest(t, name, strings.NewReader(body), "application/json")
			rejected := a.ValidateRequestAndSetAction(c, info)
			require.NotNil(t, rejected)
			assert.Equal(t, http.StatusBadRequest, rejected.StatusCode)
			assert.Contains(t, rejected.Message, tc.want)
			assert.Nil(t, c.Value(model.ZenveoVideoQuoteContextKey))
		})
	}
	t.Run("missing Zenveo tariff is not a free or fallback request", func(t *testing.T) {
		require.NoError(t, db.Model(&model.Model{}).Where("model_name = ?", name).Update("parameters", strings.Replace(profile, `"1.00"`, `"0"`, 1)).Error)
		c, info, a := zenveoTestRequest(t, name, strings.NewReader(`{"model":"`+name+`","seconds":15,"prompt":"test"}`), "application/json")
		rejected := a.ValidateRequestAndSetAction(c, info)
		require.NotNil(t, rejected)
		assert.Contains(t, rejected.Message, "Zenveo video tariff is unavailable")
		assert.Nil(t, c.Value(model.ZenveoVideoQuoteContextKey))
	})
	t.Run("legacy Gway still requires resolution price", func(t *testing.T) {
		_, err := normalizeGwayVideo(map[string]any{"model": name, "prompt": "test", "seconds": 15},
			gwayVideoProfile{Currency: "USD", BillingUnit: "request", Durations: []int{15}, Resolutions: []string{"720p"}})
		require.ErrorContains(t, err, "Gway video price is not configured")
	})
}

func TestZBCStudioReferences(t *testing.T) {
	const mini = "sd2.0-gw-jm-mini-720p-lj"
	for _, tt := range []struct {
		model, prompt, want string
		studio              bool
	}{
		{mini, "shot", "shot\n\n@image1 @image2", true},
		{mini, "@image2 move", "@image2 move\n\n@image1", true},
		{mini, "@image1走路 @image2", "@image1走路 @image2", true},
		{mini, "shot", "shot\n\n@image1 @image2", false},
		{mini, "@image2 pan", "@image2 pan\n\n@image1", false},
		{mini, "@image1 zoom @image2", "@image1 zoom @image2", false},
		{"other", "shot", "shot", false},
		{"other", "shot", "shot", true},
	} {
		var payload bytes.Buffer
		w := multipart.NewWriter(&payload)
		for k, v := range map[string]string{"model": "alias", "prompt": tt.prompt, "seconds": "15", "aspect_ratio": "9:16"} {
			require.NoError(t, w.WriteField(k, v))
		}
		for _, ref := range []string{"https://example.org/a", "https://example.org/b"} {
			require.NoError(t, w.WriteField("images", ref))
		}
		require.NoError(t, w.Close())
		c, info, a := zenveoTestRequest(t, "alias", &payload, w.FormDataContentType())
		info.ChannelId, info.ChannelBaseUrl, info.UpstreamModelName, info.PublicTaskID = 88, "https://openzbc.top", tt.model, "fixture"
		a.Init(info)
		if tt.studio {
			common.SetContextKey(c, constant.ContextKeyStudioJobID, "fixture")
		}
		sub, err := parseZBCVideoSubmission(c)
		require.NoError(t, err)
		r, err := a.buildZBCVideoBody(c, info, sub)
		require.NoError(t, err)
		var sent zbcVideoBody
		require.NoError(t, common.DecodeJson(r, &sent))
		assert.Equal(t, tt.want, sent.Prompt)
		assert.Equal(t, "9:16", sent.AspectRatio)
		assert.Equal(t, tt.prompt, sub.body.Prompt)
	}
}

func TestZenveoReferenceOrder(t *testing.T) {
	requests := 0
	mockGwayTransport(t, func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "/v1/media", req.URL.Path)
		require.NoError(t, req.ParseMultipartForm(1<<20))
		defer req.MultipartForm.RemoveAll()
		file, _, err := req.FormFile("file")
		require.NoError(t, err)
		defer file.Close()
		data, err := io.ReadAll(file)
		require.NoError(t, err)
		requests++
		if req.URL.Host == "openzbc.top" {
			assert.Equal(t, "fixture-operation", req.Header.Get("Idempotency-Key"))
			return gwayMockResponse(200, `{"url":"https://media.example/zbc"}`), nil
		}
		assert.Equal(t, "zenveo.vip", req.URL.Host)
		assert.Empty(t, req.Header.Get("Idempotency-Key"))
		return gwayMockResponse(200, `{"url":"https://media.example/`+string(data)+`","expires_at":4102444800}`), nil
	})
	var payload bytes.Buffer
	w := multipart.NewWriter(&payload)
	for _, v := range []string{"first", "second"} {
		part, err := w.CreateFormFile("input_reference", v+".png")
		require.NoError(t, err)
		_, err = part.Write([]byte(v))
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	c, info, a := zenveoTestRequest(t, "alias", &payload, w.FormDataContentType())
	info.PublicTaskID = "fixture-operation"
	c.Set(zenveoFieldsKey, map[string]any{"images": []string{"https://media.example/already-hosted"}})
	out, err := a.BuildRequestBody(c, info)
	require.NoError(t, err)
	var sent map[string]any
	require.NoError(t, common.DecodeJson(out, &sent))
	assert.Equal(t, []any{"https://media.example/already-hosted", "https://media.example/first", "https://media.example/second"}, sent["images"])
	require.Equal(t, 2, requests)
	form, err := common.ParseMultipartFormReusable(c)
	require.NoError(t, err)
	info.ChannelId, info.ChannelBaseUrl = 88, "https://openzbc.top"
	a.Init(info)
	link, err := a.uploadVideoReference(c, info, form.File["input_reference"][0])
	require.NoError(t, err)
	assert.Equal(t, "https://media.example/zbc", link)
	require.Equal(t, 3, requests)
}
