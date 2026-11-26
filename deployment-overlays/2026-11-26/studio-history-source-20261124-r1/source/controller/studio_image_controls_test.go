package controller

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type studioImageJobFixtureTransport struct {
	target *url.URL
}

func (s studioImageJobFixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	request := r.Clone(r.Context())
	request.URL.Scheme, request.URL.Host = s.target.Scheme, s.target.Host
	request.Host = s.target.Host
	return http.DefaultTransport.RoundTrip(request)
}

func TestStudioImageControlsCatalog(t *testing.T) {
	for _, modelName := range []string{"gemini-3-pro-image-preview", "gemini-3.1-flash-image-preview"} {
		for _, scenario := range []string{"authorized", "other host", "other channel", "other type", "near model",
			"disabled channel", "disabled key", "disabled ability", "no ability", "disabled metadata", "denied group"} {
			t.Run(modelName+"/"+scenario, func(t *testing.T) {
				setupStudioJobsTest(t)
				require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Default","images":"Images"}`))
				require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"images":1,"denied":1}`))
				base, name, group := "https://api.osodm.com", modelName, "images"
				channel := &model.Channel{Id: 65, Type: constant.ChannelTypeOpenAI, Key: "fixture", Status: common.ChannelStatusEnabled}
				switch scenario {
				case "other host":
					base = "https://api.osodm.com.unrelated.invalid"
				case "other channel":
					channel.Id = 66
				case "other type":
					channel.Type = constant.ChannelTypeXai
				case "near model":
					name += "-unconfirmed"
				case "disabled channel":
					channel.Status = common.ChannelStatusManuallyDisabled
				case "disabled key":
					channel.ChannelInfo.MultiKeyStatusList = map[int]int{0: common.ChannelStatusManuallyDisabled}
				case "denied group":
					group = "denied"
				}
				channel.BaseURL, channel.Models, channel.Group = &base, name, group
				require.NoError(t, model.DB.Create(channel).Error)
				if scenario != "no ability" {
					require.NoError(t, model.DB.Create(&model.Ability{
						ChannelId: channel.Id, Group: group, Model: name, Enabled: scenario != "disabled ability",
					}).Error)
				}
				metadata := &model.Model{ModelName: name, Status: 1, Endpoints: `{"openai":"/v1/chat/completions"}`}
				require.NoError(t, model.DB.Create(metadata).Error)
				if scenario == "disabled metadata" {
					require.NoError(t, model.DB.Model(metadata).Update("status", 0).Error)
				}
				before := common.GetEndpointTypesByChannelType(channel.Type, name)
				assert.NotContains(t, before, constant.EndpointTypeImageGeneration)
				catalog, err := service.GetVideoStudioCatalog("default")
				require.NoError(t, err)
				found, image := false, false
				for _, entry := range catalog {
					assert.NotEqual(t, "denied", entry.ID)
					for _, item := range entry.Models {
						if item.ID == name {
							found = true
							assert.Contains(t, item.Capabilities, "text")
							for _, capability := range item.Capabilities {
								image = image || capability == "image"
							}
						}
					}
				}
				assert.Equal(t, scenario == "authorized", image)
				if scenario == "authorized" {
					assert.True(t, found)
					require.NoError(t, validateStudioJobModel("default", "images", name, "image"))
				} else {
					assert.Error(t, validateStudioJobModel("default", "images", name, "image"))
				}
				assert.Equal(t, before, common.GetEndpointTypesByChannelType(channel.Type, name), "public endpoint classification unchanged")
				var after model.Model
				require.NoError(t, model.DB.First(&after, metadata.Id).Error)
				assert.Equal(t, metadata.Endpoints, after.Endpoints, "public pricing metadata unchanged")
			})
		}
	}
}

func TestStudioImageControlsTaskValidation(t *testing.T) {
	router, token, _ := setupStudioJobsTest(t)
	base := "https://api.osodm.com"
	require.NoError(t, model.DB.Create(&model.Channel{
		Id: 85, Type: constant.ChannelTypeOpenAI, BaseURL: &base, Key: "fixture",
		Status: common.ChannelStatusEnabled, Group: "default", Models: "grok-imagine-image",
	}).Error)
	require.NoError(t, model.DB.Create(&model.Ability{
		ChannelId: 85, Group: "default", Model: "grok-imagine-image", Enabled: true,
	}).Error)
	require.NoError(t, model.DB.Create(&model.Model{
		ModelName: "grok-imagine-image", Status: 1,
		Endpoints:  `{"image-generation":"/v1/images/generations"}`,
		Parameters: `{"image":{"aspect_ratios":["16:9"],"resolutions":["2k"],"counts":[1]}}`,
	}).Error)
	for _, parameters := range []string{
		`"aspect_ratio":"7:1","resolution":"2k"`,
		`"aspect_ratio":"16:9","resolution":"8k"`,
		`"aspect_ratio":123,"resolution":"2k"`,
		`"aspect_ratio":"16:9","resolution":{"value":"2k"}`,
		`"aspect_ratio":"16:9","resolution":"2k","metadata":{"resolution":"4k"}`,
		`"aspect_ratio":"16:9","resolution":"2k","parameters":{"n":129}`,
		`"aspect_ratio":"16:9","resolution":"2k","n":2`,
		`"aspect_ratio":"16:9","resolution":"2k","n":-1`,
		`"aspect_ratio":"16:9","resolution":"2k","stream":true`,
	} {
		_, response := submitStudioJobTest(t, router, token, common.GetUUID(), "/jobs/images/generations",
			`{"model":"grok-imagine-image","prompt":"fixture",`+parameters+`}`)
		assert.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	}
	var count int64
	require.NoError(t, model.DB.Model(&model.StudioJob{}).Count(&count).Error)
	assert.Zero(t, count, "invalid tasks must never be queued")
	_, response := submitStudioJobTest(t, router, token, common.GetUUID(), "/jobs/images/generations",
		`{"model":"grok-imagine-image","prompt":"fixture","aspect_ratio":"16:9","resolution":"2k","n":1}`)
	assert.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
}

func TestStudioImageControlsQueuedJobOutbound(t *testing.T) {
	for _, tc := range []struct {
		model   string
		channel int
		ratio   bool
	}{
		{"grok-imagine-image", 85, true},
		{"grok-imagine-image-2.0", 85, true},
		{"grok-imagine-image-2.0-\u6587\u751f", 85, true},
		{"seedream-5.0-pro", 64, false},
		{"gemini-3-pro-image-preview", 65, false},
		{"gemini-3.1-flash-image-preview", 65, false},
	} {
		t.Run(tc.model, func(t *testing.T) {
			router, token, userID := setupStudioJobsTest(t)
			require.NoError(t, model.DB.AutoMigrate(&model.ChannelStatusCheck{}))
			require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"`+tc.model+`":1}`))
			base := "https://api.osodm.com"
			require.NoError(t, model.DB.Create(&model.Channel{Id: tc.channel, Type: constant.ChannelTypeOpenAI,
				BaseURL: &base, Key: "fixture-only", Status: common.ChannelStatusEnabled, Group: "default", Models: tc.model}).Error)
			require.NoError(t, model.DB.Create(&model.Ability{ChannelId: tc.channel, Group: "default", Model: tc.model, Enabled: true}).Error)
			metadata := &model.Model{ModelName: tc.model, Status: 1,
				Parameters: `{"image":{"aspect_ratios":["16:9"],"resolutions":["2k"]}}`}
			if tc.channel != 65 {
				metadata.Endpoints = `{"image-generation":"/v1/images/generations"}`
			}
			require.NoError(t, model.DB.Create(metadata).Error)
			captured := make(chan []byte, 1)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/v1/images/generations", r.URL.Path)
				assert.Equal(t, "Bearer fixture-only", r.Header.Get("Authorization"))
				body, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				captured <- body
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":{"message":"fixture capture only","type":"invalid_request_error"}}`)
			}))
			defer upstream.Close()
			target, err := url.Parse(upstream.URL)
			require.NoError(t, err)
			service.InitHttpClient()
			client := service.GetHttpClient()
			transport := client.Transport
			client.Transport = studioImageJobFixtureTransport{target: target}
			t.Cleanup(func() { client.Transport = transport })
			body := `{"model":"` + tc.model + `","prompt":"fixture","n":1,"size":"1536x864","aspect_ratio":"16:9","resolution":"2k",` +
				`"image":"data:image/png;base64,ZmFrZQ==","images":["data:image/png;base64,ZmFrZQ=="],"unrelated_native":"never forward"}`
			job, response := submitStudioJobTest(t, router, token, common.GetUUID(), "/jobs/images/generations", body)
			require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
			require.NoError(t, runVideoStudioJobs(context.Background(), "image-controls-fixture"))
			select {
			case outbound := <-captured:
				t.Logf("actual queued job downstream %s: %s", tc.model, outbound)
				var got map[string]interface{}
				require.NoError(t, common.Unmarshal(outbound, &got))
				assert.Equal(t, "2k", got["resolution"])
				_, ratio := got["aspect_ratio"]
				assert.Equal(t, tc.ratio, ratio)
				if tc.ratio {
					assert.Equal(t, "16:9", got["aspect_ratio"])
				}
				assert.Equal(t, "1536x864", got["size"])
				assert.Equal(t, "data:image/png;base64,ZmFrZQ==", got["image"])
				assert.Len(t, got["images"], 1)
				assert.NotContains(t, got, "unrelated_native")
			default:
				persisted, findErr := model.FindStudioJob(userID, job.ID)
				require.NoError(t, findErr)
				t.Fatalf("no downstream request: status=%s error=%s", persisted.Status, persisted.Error)
			}
			persisted, err := model.FindStudioJob(userID, job.ID)
			require.NoError(t, err)
			assert.Equal(t, model.StudioJobUncertain, persisted.Status, "an unclassified upstream 400 remains uncertain")
			quota, err := model.GetUserQuota(userID, false)
			require.NoError(t, err)
			assert.Equal(t, 10_000_000, quota, "synthetic downstream rejection refunds the precharge")
		})
	}
}

func TestStudioImageControlsTaskRevalidatesBeforeDispatch(t *testing.T) {
	router, token, userID := setupStudioJobsTest(t)
	createStudioJobChannel(t, "http://127.0.0.1:1", "gpt-image-1", constant.ChannelTypeOpenAI)
	job, response := submitStudioJobTest(t, router, token, common.GetUUID(), "/jobs/images/generations",
		`{"model":"gpt-image-1","prompt":"fixture","resolution":"2k"}`)
	require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
	require.NoError(t, model.DB.Create(&model.Model{ModelName: "gpt-image-1", Status: 1,
		Parameters: `{"image":{"resolutions":["1k"]}}`}).Error)
	require.NoError(t, runVideoStudioJobs(context.Background(), "revalidate-fixture"))
	persisted, err := model.FindStudioJob(userID, job.ID)
	require.NoError(t, err)
	assert.Equal(t, model.StudioJobFailed, persisted.Status)
	responseBody, err := os.ReadFile(service.VideoStudioJobPath(job.ID, "response.bin"))
	require.NoError(t, err)
	assert.Contains(t, string(responseBody), "resolution")
}
