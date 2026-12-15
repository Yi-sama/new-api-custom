package controller

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/stretchr/testify/require"
)

type studioContractTransport func(*http.Request) (*http.Response, error)

func (f studioContractTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestStudioContract(t *testing.T) {
	root := os.Getenv("CONTRACT_ROOT")
	if root == "" {
		t.Skip("local browser integration")
	}
	router, token, uid := setupStudioJobsTest(t)
	const name = "Y2-dola2.5-720-69d17e23-v1"
	const params = `{"provider":"zenveo","video":{"modes":["text","reference"],"currency":"USD","durations":[5,6,7,8,9,10,11,12,13,14,15],"resolutions":["720p"],"billing_unit":"request","require_duration":true},"fixed_resolution":true,"reference_limits":{"images":9,"videos":0,"audios":0},"zenveo_tariff":{"unit":"request","generation":{"720p":"1.00"},"reference":{"720p":"0"}}}`
	saved := ratio_setting.ModelPrice2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(saved)) })
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"`+name+`":1.50}`))
	url, mapping := "https://zenveo.vip", `{"`+name+`":"dola2.5"}`
	ch := &model.Channel{Id: 90, Type: constant.ChannelTypeOpenAI, Key: "local-fixture-only", Status: common.ChannelStatusEnabled, Name: "fixture", Group: "default", Models: name, BaseURL: &url, ModelMapping: &mapping}
	require.NoError(t, model.DB.Create(ch).Error)
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: name, ChannelId: 90, Enabled: true}).Error)
	require.NoError(t, model.DB.Create(&model.Model{ModelName: name, Status: 1, Parameters: params, Endpoints: `{"openai-video":"/v1/videos"}`}).Error)
	router.GET("/catalog", GetVideoStudioCatalog)
	req := httptest.NewRequest("GET", "/catalog", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	out := httptest.NewRecorder()
	router.ServeHTTP(out, req)
	require.Equal(t, 200, out.Code)
	var catalog struct {
		Data struct {
			Groups []service.VideoStudioCatalogGroup `json:"groups"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(out.Body.Bytes(), &catalog))
	require.Len(t, catalog.Data.Groups, 1)
	group := catalog.Data.Groups[0]
	require.Len(t, group.Models, 1)
	require.Contains(t, group.Models[0].Capabilities, "video")
	require.Contains(t, group.Models[0].Parameters.Video.AspectRatios, "9:16")
	t.Log("catalog", group.Models[0].Parameters.Video.AspectRatios)
	if os.Getenv("CONTRACT_STEP") == "catalog" {
		require.NoError(t, os.WriteFile(filepath.Join(root, "catalog.json"), out.Body.Bytes(), 0600))
		return
	}
	read := func(name string) []byte {
		b, e := os.ReadFile(filepath.Join(root, name))
		require.NoError(t, e)
		return b
	}
	require.JSONEq(t, string(read("catalog.json")), out.Body.String())
	body := read("submission.bin")
	contentType := string(read("content-type.txt"))
	require.True(t, strings.HasPrefix(contentType, "multipart/form-data;"))
	var nUpload, nSubmit atomic.Int32
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	client := service.GetHttpClient()
	orig, def := client.Transport, http.DefaultTransport
	t.Cleanup(func() { client.Transport = orig; http.DefaultTransport = def })
	var sent map[string]any
	onlyFixture := studioContractTransport(func(request *http.Request) (*http.Response, error) {
		if request.Method != "POST" || request.URL.Host != "zenveo.vip" {
			return nil, fmt.Errorf("unexpected transport")
		}
		var reply string
		switch request.URL.Path {
		case "/v1/media":
			nUpload.Add(1)
			part, _, e := request.FormFile("file")
			if e != nil {
				return nil, e
			}
			defer part.Close()
			b, e := io.ReadAll(part)
			if e != nil || len(b) == 0 {
				return nil, fmt.Errorf("missing upload")
			}
			reply = `{"url":"https://fixture.invalid/reference","expires_at":4102444800}`
		case "/v1/videos":
			nSubmit.Add(1)
			if e := common.DecodeJson(request.Body, &sent); e != nil {
				return nil, e
			}
			reply = `{"id":"test-only-123","model":"dola2.5","object":"video","status":"queued"}`
		default:
			return nil, fmt.Errorf("unknown fixture path")
		}
		return &http.Response{Header: http.Header{"Content-Type": []string{"application/json"}}, StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})
	client.Transport = onlyFixture
	http.DefaultTransport = onlyFixture
	key := string(read("request-id.txt"))
	var jid string
	for i := 0; i < 2; i++ {
		req = httptest.NewRequest("POST", "/jobs/videos", bytes.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Idempotency-Key", key)
		req.Header.Set("X-Studio-Source", "canvas")
		out = httptest.NewRecorder()
		router.ServeHTTP(out, req)
		require.Less(t, out.Code, 300, out.Body.String())
		var env struct{ Data model.StudioJob }
		require.NoError(t, common.Unmarshal(out.Body.Bytes(), &env))
		if i == 0 {
			jid = env.Data.ID
			require.NotEmpty(t, jid)
		}
		require.Equal(t, jid, env.Data.ID)
	}
	lookup := httptest.NewRequest("GET", "/jobs?kind=video&source=canvas&request_id="+key, nil)
	lookup.Header.Set("Authorization", "Bearer "+token)
	found := httptest.NewRecorder()
	router.ServeHTTP(found, lookup)
	require.Equal(t, 200, found.Code, found.Body.String())
	var history struct {
		Data struct {
			Items []model.StudioJob `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(found.Body.Bytes(), &history))
	require.Len(t, history.Data.Items, 1)
	require.Equal(t, jid, history.Data.Items[0].ID)
	require.Equal(t, key, history.Data.Items[0].RequestID)
	require.NoError(t, runVideoStudioJobs(context.Background(), "contract"))
	persisted, e := model.FindStudioJob(uid, jid)
	require.NoError(t, e)
	t.Log("status", persisted.Status, "uploads", nUpload.Load(), "submissions", nSubmit.Load(), "forwarded", sent)
	require.Equal(t, model.StudioJobSubmitted, persisted.Status, persisted.Error)
	task, exists, e := model.GetByTaskId(uid, persisted.TaskID)
	require.NoError(t, e)
	require.True(t, exists)
	require.Equal(t, "test-only-123", task.PrivateData.UpstreamTaskID)
	require.Equal(t, 750000, task.Quota)
	require.NoError(t, runVideoStudioJobs(context.Background(), "recovery"))
	require.EqualValues(t, 1, nUpload.Load())
	require.EqualValues(t, 1, nSubmit.Load())
	require.Equal(t, map[string]any{"model": "dola2.5", "seconds": "15", "ratio": "9:16", "prompt": "test framing", "images": []any{"https://fixture.invalid/reference"}}, sent)
}
