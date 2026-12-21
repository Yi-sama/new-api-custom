package controller

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupStudioJobsTest(t *testing.T) (*gin.Engine, string, int) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	t.Setenv("VIDEO_STUDIO_DIST_DIR", t.TempDir())
	t.Setenv("VIDEO_STUDIO_DATA_DIR", t.TempDir())
	initModelListColumnNames(t)
	identity, session := setupImageStudioSession(t, common.RoleCommonUser)
	configureVideoStudioRelayGroups(t)
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"sora-2":1,"gpt-image-1":1}`))
	previousCache, previousRetry := common.MemoryCacheEnabled, common.RetryTimes
	common.MemoryCacheEnabled, common.RetryTimes = false, 3
	t.Cleanup(func() { common.MemoryCacheEnabled, common.RetryTimes = previousCache, previousRetry })
	require.NoError(t, model.DB.AutoMigrate(&model.Channel{}, &model.Ability{}, &model.Task{}, &model.Model{}, &model.StudioJob{}, &model.SystemTask{}, &model.SystemTaskLock{}, &model.ChannelStatusCheck{}, &model.SubscriptionPreConsumeRecord{}))
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", identity.UserID).Updates(map[string]any{
		"quota": 10_000_000, "setting": `{"billing_preference":"wallet_only"}`,
	}).Error)
	token, _, err := service.IssueVideoStudioToken(identity, time.Unix(session.ExpiresAt, 0))
	require.NoError(t, err)
	router := gin.New()
	router.Use(VideoStudioBridgeAuth())
	router.POST("/jobs/images/generations", VideoStudioGroupAuthorization(), CreateVideoStudioJob("image", "images/generations"))
	router.POST("/jobs/images/edits", VideoStudioGroupAuthorization(), CreateVideoStudioJob("image", "images/edits"))
	router.POST("/jobs/videos", VideoStudioGroupAuthorization(), CreateVideoStudioJob("video", "videos"))
	router.GET("/jobs", ListVideoStudioJobs)
	router.GET("/jobs/:id", GetVideoStudioJob)
	router.GET("/jobs/:id/result", GetVideoStudioJobResult)
	router.GET("/jobs/:id/assets/:asset", GetVideoStudioJobResult)
	return router, token, identity.UserID
}

func createStudioJobChannel(t *testing.T, url, modelName string, channelType int) {
	t.Helper()
	channel := &model.Channel{Type: channelType, Key: "local-dummy-key", Status: common.ChannelStatusEnabled, Name: "job-test", Group: "default", Models: modelName, BaseURL: &url}
	require.NoError(t, model.DB.Create(channel).Error)
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: modelName, ChannelId: channel.Id, Enabled: true}).Error)
}

func submitStudioJobTest(t *testing.T, router *gin.Engine, token, key, path, body string) (model.StudioJob, *httptest.ResponseRecorder) {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Idempotency-Key", key)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	var envelope struct {
		Data model.StudioJob `json:"data"`
	}
	if response.Code < 300 {
		require.NoError(t, common.Unmarshal(response.Body.Bytes(), &envelope))
	}
	return envelope.Data, response
}

func TestVideoStudioJobSurvivesDisconnectAndBillsOnce(t *testing.T) {
	router, token, userID := setupStudioJobsTest(t)
	var calls atomic.Int32
	png := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jfZkAAAAASUVORK5CYII="
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, "/v1/images/generations", r.URL.Path)
		assert.Equal(t, "Bearer local-dummy-key", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"created":1,"data":[{"b64_json":%q}]}`, png)
	}))
	defer upstream.Close()
	createStudioJobChannel(t, upstream.URL, "gpt-image-1", constant.ChannelTypeOpenAI)
	requestContext, disconnect := context.WithCancel(context.Background())
	key := common.GetUUID()
	body := `{"model":"gpt-image-1","prompt":"synthetic offline test","n":1,"size":"1024x1024"}`
	request := httptest.NewRequest(http.MethodPost, "/jobs/images/generations", strings.NewReader(body)).WithContext(requestContext)
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Idempotency-Key", key)
	request.Header.Set("Content-Type", "application/json")
	receipt := httptest.NewRecorder()
	router.ServeHTTP(receipt, request)
	require.Equal(t, http.StatusAccepted, receipt.Code, receipt.Body.String())
	assert.Zero(t, calls.Load(), "acceptance must not wait for or execute upstream")
	disconnect()
	var envelope struct{ Data model.StudioJob }
	require.NoError(t, common.Unmarshal(receipt.Body.Bytes(), &envelope))
	job := envelope.Data
	require.NoError(t, runVideoStudioJobs(context.Background(), "test-run"))
	persisted, err := model.FindStudioJob(userID, job.ID)
	require.NoError(t, err)
	require.Equal(t, model.StudioJobSucceeded, persisted.Status, persisted.Error)
	quota, err := model.GetUserQuota(userID, false)
	require.NoError(t, err)
	assert.Less(t, quota, 10_000_000)

	duplicate, response := submitStudioJobTest(t, router, token, key, "/jobs/images/generations", body)
	require.Equal(t, http.StatusOK, response.Code)
	assert.Equal(t, job.ID, duplicate.ID)
	require.NoError(t, runVideoStudioJobs(context.Background(), "after-restart"))
	assert.Equal(t, int32(1), calls.Load())
	quotaAgain, err := model.GetUserQuota(userID, false)
	require.NoError(t, err)
	assert.Equal(t, quota, quotaAgain)

	result := httptest.NewRecorder()
	get := httptest.NewRequest(http.MethodGet, "/jobs/"+job.ID+"/result", nil)
	get.Header.Set("Authorization", "Bearer "+token)
	router.ServeHTTP(result, get)
	require.Equal(t, http.StatusOK, result.Code, result.Body.String())
	assert.Contains(t, result.Body.String(), "/api/video-studio/jobs/"+job.ID+"/assets/0")
	assert.NotContains(t, result.Body.String(), "local-dummy-key")
	get = httptest.NewRequest(http.MethodGet, "/jobs/"+job.ID+"/assets/0", nil)
	get.Header.Set("Authorization", "Bearer "+token)
	result = httptest.NewRecorder()
	router.ServeHTTP(result, get)
	require.Equal(t, http.StatusOK, result.Code)
	expected, err := base64.StdEncoding.DecodeString(png)
	require.NoError(t, err)
	assert.Equal(t, expected, result.Body.Bytes())
	assert.Equal(t, "private, no-store", result.Header().Get("Cache-Control"))

	otherToken, _ := createVideoStudioRelayUser(t, "job-other-user")
	for _, path := range []string{"/jobs/" + job.ID, "/jobs/" + job.ID + "/result", "/jobs/" + job.ID + "/assets/0"} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Header.Set("Authorization", "Bearer "+otherToken)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		assert.Equal(t, http.StatusNotFound, response.Code)
	}
	_, response = submitStudioJobTest(t, router, token, key, "/jobs/images/generations", strings.Replace(body, "offline", "changed", 1))
	assert.Equal(t, http.StatusConflict, response.Code)
}

func TestStudioEmptyAndUndeliverableImageRefund(t *testing.T) {
	for _, tc := range []struct {
		name, body   string
		blockStorage bool
	}{
		{"empty", `{"data":[]}`, false},
		{"only text", `{"data":[{"revised_prompt":"no image"}]}`, false},
		{"provider error and asset", `{"error":{"message":"unable to complete","code":"provider_rejected"},"data":[{"b64_json":"aW1hZ2U="}]}`, false},
		{"bad base64", `{"data":[{"b64_json":"*invalid*"}]}`, false},
		{"invalid download URL", `{"data":[{"url":"file:///no-such-result"}]}`, false},
		{"storage error", `{"data":[{"b64_json":"aW1hZ2U="}]}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			router, token, userID := setupStudioJobsTest(t)
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			createStudioJobChannel(t, srv.URL, "gpt-image-1", constant.ChannelTypeOpenAI)
			key := common.GetUUID()
			const request = `{"model":"gpt-image-1","prompt":"fixture","n":1,"size":"1024x1024"}`
			job, res := submitStudioJobTest(t, router, token, key, "/jobs/images/generations", request)
			require.Equal(t, 202, res.Code)
			if tc.blockStorage {
				require.NoError(t, os.Mkdir(service.VideoStudioJobPath(job.ID, "image-0"), 0700))
			}
			require.NoError(t, runVideoStudioJobs(t.Context(), "delivery"))
			got, err := model.FindStudioJob(userID, job.ID)
			require.NoError(t, err)
			require.Equal(t, model.StudioJobFailed, got.Status, got.Error)
			if tc.name == "provider error and asset" {
				assert.Equal(t, `{"error":{"message":"unable to complete","code":"provider_rejected"}}`, studioJobResponse(got).UpstreamError)
			}
			require.Eventually(t, func() bool {
				balance, err := model.GetUserQuota(userID, false)
				return err == nil && balance == 10_000_000
			}, 2*time.Second, 10*time.Millisecond)
			repeat, reply := submitStudioJobTest(t, router, token, key, "/jobs/images/generations", request)
			require.Equal(t, 200, reply.Code)
			assert.Equal(t, job.ID, repeat.ID)
			require.NoError(t, runVideoStudioJobs(t.Context(), "second"))
			assert.Equal(t, int32(1), calls.Load())
			assert.NoFileExists(t, service.VideoStudioJobPath(job.ID, "result.json"))
			var charged int64
			require.NoError(t, model.DB.Model(&model.Log{}).Where("request_id=? AND type=?", job.ID, model.LogTypeConsume).Count(&charged).Error)
			assert.Zero(t, charged)
		})
	}
}

func TestVideoStudioImageEditJobPreservesReferenceAndBillsOnce(t *testing.T) {
	router, token, userID := setupStudioJobsTest(t)
	const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jfZkAAAAASUVORK5CYII="
	reference, err := base64.StdEncoding.DecodeString(png)
	require.NoError(t, err)
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, "/v1/images/edits", r.URL.Path)
		require.NoError(t, r.ParseMultipartForm(1<<20))
		defer r.MultipartForm.RemoveAll()
		assert.Equal(t, "1", r.FormValue("n"))
		assert.Equal(t, "1024x1024", r.FormValue("size"))
		image, _, err := r.FormFile("image")
		require.NoError(t, err)
		got, err := io.ReadAll(image)
		require.NoError(t, err)
		require.NoError(t, image.Close())
		assert.Equal(t, reference, got)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"created":1,"data":[{"b64_json":%q}]}`, png)
	}))
	defer upstream.Close()
	createStudioJobChannel(t, upstream.URL, "gpt-image-1", constant.ChannelTypeOpenAI)
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for key, value := range map[string]string{
		"model": "gpt-image-1", "prompt": "edit the reference", "n": "1", "size": "1024x1024",
	} {
		require.NoError(t, form.WriteField(key, value))
	}
	image, err := form.CreateFormFile("image", "reference.png")
	require.NoError(t, err)
	_, err = image.Write(reference)
	require.NoError(t, err)
	require.NoError(t, form.Close())
	request := httptest.NewRequest(http.MethodPost, "/jobs/images/edits", &body)
	request.Header.Set("Content-Type", form.FormDataContentType())
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Idempotency-Key", common.GetUUID())
	receipt := httptest.NewRecorder()
	router.ServeHTTP(receipt, request)
	require.Equal(t, http.StatusAccepted, receipt.Code, receipt.Body.String())
	var envelope struct{ Data model.StudioJob }
	require.NoError(t, common.Unmarshal(receipt.Body.Bytes(), &envelope))
	require.NoError(t, runVideoStudioJobs(context.Background(), "edit-regression"))
	job, err := model.FindStudioJob(userID, envelope.Data.ID)
	require.NoError(t, err)
	require.Equal(t, model.StudioJobSucceeded, job.Status, job.Error)
	result, err := os.ReadFile(service.VideoStudioJobPath(job.ID, "image-0"))
	require.NoError(t, err)
	assert.Equal(t, reference, result)
	quota, err := model.GetUserQuota(userID, false)
	require.NoError(t, err)
	assert.Less(t, quota, 10_000_000)
	require.NoError(t, runVideoStudioJobs(context.Background(), "edit-after-restart"))
	assert.Equal(t, int32(1), calls.Load())
	quotaAgain, err := model.GetUserQuota(userID, false)
	require.NoError(t, err)
	assert.Equal(t, quota, quotaAgain)
}

func TestVideoStudioJobMultipartIdempotencyAndNativeRecovery(t *testing.T) {
	router, token, userID := setupStudioJobsTest(t)
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"upstream-native","object":"video","model":"sora-2","status":"queued"}`))
	}))
	defer upstream.Close()
	createStudioJobChannel(t, upstream.URL, "sora-2", constant.ChannelTypeSora)
	key := common.GetUUID()
	var job model.StudioJob
	for index := 0; index < 2; index++ {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		require.NoError(t, form.WriteField("model", "sora-2"))
		require.NoError(t, form.WriteField("prompt", "multipart boundary test"))
		require.NoError(t, form.WriteField("seconds", "4"))
		file, err := form.CreateFormFile("input_reference", "frame.png")
		require.NoError(t, err)
		_, err = file.Write([]byte("synthetic-image"))
		require.NoError(t, err)
		require.NoError(t, form.Close())
		request := httptest.NewRequest(http.MethodPost, "/jobs/videos", &body)
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("Idempotency-Key", key)
		request.Header.Set("Content-Type", form.FormDataContentType())
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		require.Less(t, response.Code, 300, response.Body.String())
		var envelope struct{ Data model.StudioJob }
		require.NoError(t, common.Unmarshal(response.Body.Bytes(), &envelope))
		if index == 0 {
			job = envelope.Data
		} else {
			assert.Equal(t, job.ID, envelope.Data.ID)
		}
	}
	require.NoError(t, runVideoStudioJobs(context.Background(), "first"))
	persisted, err := model.FindStudioJob(userID, job.ID)
	require.NoError(t, err)
	require.Equal(t, model.StudioJobSubmitted, persisted.Status, persisted.Error)
	task, exists, err := model.GetByTaskId(userID, persisted.TaskID)
	require.NoError(t, err)
	require.True(t, exists)
	assert.Equal(t, "upstream-native", task.PrivateData.UpstreamTaskID)
	require.NoError(t, runVideoStudioJobs(context.Background(), "recovery"))
	assert.Equal(t, int32(1), calls.Load())
}

func TestVideoStudioJobAmbiguousSubmissionNeverRetries(t *testing.T) {
	router, token, userID := setupStudioJobsTest(t)
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "ambiguous upstream error", http.StatusBadGateway)
	}))
	defer upstream.Close()
	createStudioJobChannel(t, upstream.URL, "sora-2", constant.ChannelTypeSora)
	job, response := submitStudioJobTest(t, router, token, common.GetUUID(), "/jobs/videos", `{"model":"sora-2","prompt":"test","seconds":"4"}`)
	require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
	require.NoError(t, runVideoStudioJobs(context.Background(), "first"))
	persisted, err := model.FindStudioJob(userID, job.ID)
	require.NoError(t, err)
	assert.Equal(t, model.StudioJobUncertain, persisted.Status)
	require.NoError(t, runVideoStudioJobs(context.Background(), "second"))
	assert.Equal(t, int32(1), calls.Load(), "configured relay retries must not replay an uncertain studio submission")
}

func TestVideoStudioImagePolicyRejectionFailsWithoutReplayOrCharge(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		code       string
		wantStatus string
		wantError  string
	}{
		{"policy rejection", http.StatusBadRequest, "content_policy_violation", model.StudioJobFailed,
			"image generation was rejected by upstream content policy"},
		{"moderation rejection", http.StatusBadRequest, "moderation_blocked", model.StudioJobFailed,
			"image generation was rejected by upstream content policy"},
		{"Gemini safety", http.StatusUnavailableForLegalReasons, "IMAGE_SAFETY", model.StudioJobFailed, "HTTP 451"},
		{"Gemini no output", http.StatusUnavailableForLegalReasons, "IMAGE_OTHER", model.StudioJobFailed, "HTTP 451"},
		{"image format", 400, "request_body_format", model.StudioJobFailed, studioImageRejected},
		{"provider error in HTTP 200", 200, "provider_declined", model.StudioJobFailed, studioImageRejected},
		{"denied", 403, "permission_denied", model.StudioJobFailed, studioImageRejected},
		{"missing model", 404, "model_not_found", model.StudioJobFailed, studioImageRejected},
		{"image method", 405, "web_image_405", model.StudioJobFailed, studioImageRejected},
		{"image size", 413, "request_body_too_large", model.StudioJobFailed, studioImageRejected},
		{"unconfirmed", 502, "model_not_found", model.StudioJobUncertain,
			"upstream submission could not be confirmed; do not automatically resubmit"},
		{"other bad request", http.StatusBadRequest, "unknown_upstream_error", model.StudioJobUncertain,
			"upstream submission could not be confirmed; do not automatically resubmit"},
		{"policy code with server error", http.StatusServiceUnavailable, "content_policy_violation", model.StudioJobUncertain,
			"upstream submission could not be confirmed; do not automatically resubmit"},
		{"moderation code with server error", http.StatusServiceUnavailable, "moderation_blocked", model.StudioJobUncertain,
			"upstream submission could not be confirmed; do not automatically resubmit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router, token, userID := setupStudioJobsTest(t)
			modelName := "gpt-image-1"
			if tt.statusCode == http.StatusUnavailableForLegalReasons {
				modelName = "gemini-3.1-flash-image-preview"
				require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"gemini-3.1-flash-image-preview":1}`))
				require.NoError(t, model.DB.Create(&model.Model{ModelName: modelName, Status: 1, Endpoints: `{"image-generation":"/v1/images/generations"}`}).Error)
			}
			raw := fmt.Sprintf(" {\n \"error\":{\"message\":\"private upstream policy details\\n第二行 <img> & text\",\"type\":\"invalid_request_error\",\"code\":%q}, \"extra\":[42,\"trace\"]}\n", tt.code)
			if tt.code == "IMAGE_OTHER" {
				raw = "No usable image was produced (IMAGE_OTHER).\r\n" + strings.Repeat("没有返回图片 ", 3200) + "\n"
			} else if tt.code == "web_image_405" {
				raw = `{"error":{"type":"upstream_error","message":"Web image generation failed"}}`
			}
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.statusCode)
				_, _ = io.WriteString(w, raw)
			}))
			defer upstream.Close()
			createStudioJobChannel(t, upstream.URL, modelName, constant.ChannelTypeOpenAI)
			job, response := submitStudioJobTest(t, router, token, common.GetUUID(), "/jobs/images/generations",
				fmt.Sprintf(`{"model":%q,"prompt":"policy fixture","n":1,"size":"1024x1024"}`, modelName))
			require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())

			require.NoError(t, runVideoStudioJobs(context.Background(), "policy-first"))
			persisted, err := model.FindStudioJob(userID, job.ID)
			require.NoError(t, err)
			assert.Equal(t, tt.wantStatus, persisted.Status)
			assert.Equal(t, tt.wantError, persisted.Error)
			require.Eventually(t, func() bool {
				quota, err := model.GetUserQuota(userID, false)
				return err == nil && quota == 10_000_000
			}, time.Second, 10*time.Millisecond, "an unsuccessful relay must refund its reservation")
			captured, err := os.ReadFile(service.VideoStudioJobPath(job.ID, "response.bin"))
			require.NoError(t, err)
			read := httptest.NewRequest(http.MethodGet, "/jobs/"+job.ID, nil)
			read.Header.Set("Authorization", "Bearer "+token)
			reply := httptest.NewRecorder()
			router.ServeHTTP(reply, read)
			require.Equal(t, http.StatusOK, reply.Code)
			var responseFields struct {
				Data map[string]any `json:"data"`
			}
			require.NoError(t, common.Unmarshal(reply.Body.Bytes(), &responseFields))
			if tt.wantStatus == model.StudioJobFailed {
				if tt.wantError == studioImagePolicyFailure {
					assert.Contains(t, string(captured), `"code":"content_policy_violation"`)
				}
				assert.NotContains(t, string(captured), "private upstream")
				for _, field := range []string{"error", "failure_reason", "upstream_error"} {
					require.Equal(t, raw, responseFields.Data[field], field)
				}
				for _, path := range []string{"/jobs?kind=image&source=legacy", "/jobs?request_id=" + job.RequestID} {
					history := httptest.NewRequest(http.MethodGet, path, nil)
					history.Header.Set("Authorization", "Bearer "+token)
					page := httptest.NewRecorder()
					router.ServeHTTP(page, history)
					require.Equal(t, http.StatusOK, page.Code)
					var list struct {
						Data struct {
							Items []map[string]any `json:"items"`
						} `json:"data"`
					}
					require.NoError(t, common.Unmarshal(page.Body.Bytes(), &list))
					require.Len(t, list.Data.Items, 1)
					require.Equal(t, raw, list.Data.Items[0]["upstream_error"])
				}
				recovered, rejected := studioCapturedResponseError(persisted, 0)
				require.True(t, rejected)
				require.Equal(t, tt.wantError, recovered)
				other, _ := createVideoStudioRelayUser(t, "job-other-user")
				read.Header.Set("Authorization", "Bearer "+other)
				foreign := httptest.NewRecorder()
				router.ServeHTTP(foreign, read)
				assert.Equal(t, http.StatusNotFound, foreign.Code)
				assert.NotContains(t, foreign.Body.String(), "upstream_error")
			} else {
				assert.NotContains(t, responseFields.Data, "upstream_error")
			}

			require.NoError(t, runVideoStudioJobs(context.Background(), "policy-second"))
			assert.Equal(t, int32(1), calls.Load())
			quota, err := model.GetUserQuota(userID, false)
			require.NoError(t, err)
			assert.Equal(t, 10_000_000, quota)
			_, err = os.Stat(service.VideoStudioJobPath(job.ID, "result.json"))
			assert.True(t, os.IsNotExist(err))
		})
	}
}

func TestStudioImageRejectionCanvasEdit(t *testing.T) {
	router, token, _ := setupStudioJobsTest(t)
	const raw = "{\n  \"error\":{\"code\":\"moderation_blocked\",\"message\":\"原文\\nline 2\"},\"extra\":true\n}\n"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/images/edits", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, raw)
	}))
	defer upstream.Close()
	createStudioJobChannel(t, upstream.URL, "gpt-image-1", constant.ChannelTypeOpenAI)
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for k, v := range map[string]string{"model": "gpt-image-1", "prompt": "edit", "size": "1024x1024", "n": "1"} {
		require.NoError(t, form.WriteField(k, v))
	}
	part, err := form.CreateFormFile("image", "fixture.png")
	require.NoError(t, err)
	img, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jfZkAAAAASUVORK5CYII=")
	require.NoError(t, err)
	_, err = part.Write(img)
	require.NoError(t, err)
	require.NoError(t, form.Close())
	req := httptest.NewRequest(http.MethodPost, "/jobs/images/edits", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Studio-Source", "canvas")
	req.Header.Set("Idempotency-Key", common.GetUUID())
	reply := httptest.NewRecorder()
	router.ServeHTTP(reply, req)
	require.Equal(t, http.StatusAccepted, reply.Code, reply.Body.String())
	require.NoError(t, runVideoStudioJobs(context.Background(), "edit-rejection"))
	history := httptest.NewRequest(http.MethodGet, "/jobs?kind=image&source=canvas", nil)
	history.Header.Set("Authorization", "Bearer "+token)
	page := httptest.NewRecorder()
	router.ServeHTTP(page, history)
	require.Equal(t, http.StatusOK, page.Code)
	var view struct {
		Data struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(page.Body.Bytes(), &view))
	require.Len(t, view.Data.Items, 1)
	assert.Equal(t, "failed", view.Data.Items[0]["status"])
	assert.Equal(t, raw, view.Data.Items[0]["upstream_error"])
}

func TestVideoStudioJobCrashRecoveryDoesNotResubmit(t *testing.T) {
	router, token, userID := setupStudioJobsTest(t)
	createStudioJobChannel(t, "http://127.0.0.1:1", "sora-2", constant.ChannelTypeSora)
	job, response := submitStudioJobTest(t, router, token, common.GetUUID(), "/jobs/videos", `{"model":"sora-2","prompt":"test"}`)
	require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
	claimed, err := model.ClaimStudioJob("crashed-run")
	require.NoError(t, err)
	require.Equal(t, job.ID, claimed.ID)
	require.NoError(t, runVideoStudioJobs(context.Background(), "new-run"))
	persisted, err := model.FindStudioJob(userID, job.ID)
	require.NoError(t, err)
	assert.Equal(t, model.StudioJobUncertain, persisted.Status)
	_, err = os.Stat(service.VideoStudioJobPath(job.ID, "response.bin"))
	assert.True(t, os.IsNotExist(err), "recovery must not start an upstream request")
}

func TestVideoStudioJobValidatesParametersBeforeQueueing(t *testing.T) {
	router, token, _ := setupStudioJobsTest(t)
	createStudioJobChannel(t, "http://127.0.0.1:1", "sora-2", constant.ChannelTypeSora)
	require.NoError(t, model.DB.Create(&model.Model{
		ModelName: "sora-2", Status: 1, Parameters: `{"video":{"durations":[4],"resolutions":["720p"]}}`,
	}).Error)
	for _, body := range []string{
		`{"model":"sora-2","prompt":"test","seconds":"8"}`,
		`{"model":"sora-2","prompt":"test","metadata":{"duration":8}}`,
		`{"model":"sora-2","prompt":"test","resolution_name":"1080p"}`,
		`{"model":"sora-2","prompt":"test","seconds":"4","duration":8}`,
		`{"model":"sora-2","prompt":"test","parameters":{"n":1000000000}}`,
	} {
		_, response := submitStudioJobTest(t, router, token, common.GetUUID(), "/jobs/videos", body)
		assert.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	}
	var count int64
	require.NoError(t, model.DB.Model(&model.StudioJob{}).Count(&count).Error)
	assert.Zero(t, count)
	job, response := submitStudioJobTest(t, router, token, common.GetUUID(), "/jobs/videos", `{"model":"sora-2","prompt":"test","seconds":"4","resolution_name":"720p"}`)
	require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
	assert.Equal(t, model.StudioJobQueued, job.Status)
}

func TestVideoStudioJobRecoversNativeVideoResultWithoutResubmission(t *testing.T) {
	_, _, userID := setupStudioJobsTest(t)
	channel := &model.Channel{Type: constant.ChannelTypeVidu, Key: "dummy", Status: common.ChannelStatusEnabled, Name: "saved-video"}
	require.NoError(t, model.DB.Create(channel).Error)
	media := []byte("synthetic-video-bytes")
	native := &model.Task{
		TaskID: "task-completed", UserId: userID, ChannelId: channel.Id, Status: model.TaskStatusSuccess,
		PrivateData: model.TaskPrivateData{ResultURL: "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(media)},
	}
	require.NoError(t, model.DB.Create(native).Error)
	job := &model.StudioJob{
		ID: "studio_" + common.GetUUID(), UserID: userID, RequestID: common.GetUUID(), Kind: "video",
		TaskID: native.TaskID, Status: model.StudioJobRunning, RunnerTask: "old-run",
	}
	require.NoError(t, model.DB.Create(job).Error)
	require.NoError(t, service.StoreStudioFile(job.ID, "request.bin", strings.NewReader("already submitted"), 0))
	require.NoError(t, runVideoStudioJobs(context.Background(), "new-run"))
	persisted, err := model.FindStudioJob(userID, job.ID)
	require.NoError(t, err)
	assert.Equal(t, model.StudioJobSucceeded, persisted.Status)
	result, err := os.ReadFile(service.VideoStudioJobPath(job.ID, "video"))
	require.NoError(t, err)
	assert.Equal(t, media, result)
}

func TestStudioImageInterruptedDeliveryUsesLocalAssetsOrRefunds(t *testing.T) {
	for _, scenario := range []string{"settled", "failed", "missing file", "foreign path"} {
		t.Run(scenario, func(t *testing.T) {
			_, _, userID := setupStudioJobsTest(t)
			job := &model.StudioJob{ID: "studio_" + common.GetUUID(), UserID: userID,
				RequestID: common.GetUUID(), Kind: "image", Status: model.StudioJobRunning, RunnerTask: "interrupted"}
			require.NoError(t, model.DB.Create(job).Error)
			require.NoError(t, service.StoreStudioFile(job.ID, "response.bin", strings.NewReader(`{"data":[{"url":"file:///expired"}]}`), 0))
			require.NoError(t, storeStudioImageResult(job, strings.NewReader(`{"data":[{"b64_json":"aW1hZ2U="}]}`)))
			require.True(t, studioImageAssetsReady(job.ID))
			switch scenario {
			case "missing file":
				require.NoError(t, os.Remove(service.VideoStudioJobPath(job.ID, "image-0")))
				require.False(t, studioImageAssetsReady(job.ID))
				return
			case "foreign path":
				require.NoError(t, service.StoreStudioFile(job.ID, "result.json", strings.NewReader(`{"data":[{"url":"/another-job/assets/0"}]}`), 0))
				require.False(t, studioImageAssetsReady(job.ID))
				return
			}
			ok, err := model.PreConsumeWalletQuota(job.ID, userID, 100)
			require.NoError(t, err)
			require.True(t, ok)
			want, balance := model.StudioJobSucceeded, 9_999_900
			if scenario == "failed" {
				want, balance = model.StudioJobFailed, 10_000_000
				require.NoError(t, service.StoreStudioFile(job.ID, "delivery-failed", strings.NewReader(job.ID), 0))
			} else {
				require.NoError(t, model.SettleWalletPreConsume(job.ID, userID, 100))
			}
			for range 2 {
				require.NoError(t, runVideoStudioJobs(t.Context(), "recovery"))
				got, err := model.FindStudioJob(userID, job.ID)
				require.NoError(t, err)
				require.Equal(t, want, got.Status)
				money, err := model.GetUserQuota(userID, false)
				require.NoError(t, err)
				require.Equal(t, balance, money)
				assert.Equal(t, scenario == "failed", model.StudioJobAttemptRefunded(job.ID, userID))
			}
		})
	}
}

func TestVideoStudioJobResumesCapturedImageWithoutCallingUpstream(t *testing.T) {
	_, _, userID := setupStudioJobsTest(t)
	job := &model.StudioJob{
		ID: "studio_" + common.GetUUID(), UserID: userID, RequestID: common.GetUUID(), Kind: "image",
		Status: model.StudioJobRunning, RunnerTask: "interrupted-after-response",
	}
	require.NoError(t, model.DB.Create(job).Error)
	data := []byte("persisted-image-bytes")
	response := fmt.Sprintf(`{"data":[{"b64_json":%q}]}`, base64.StdEncoding.EncodeToString(data))
	require.NoError(t, service.StoreStudioFile(job.ID, "response.bin", strings.NewReader(response), 0))
	require.NoError(t, runVideoStudioJobs(context.Background(), "new-run"))
	persisted, err := model.FindStudioJob(userID, job.ID)
	require.NoError(t, err)
	assert.Equal(t, model.StudioJobSucceeded, persisted.Status)
	result, err := os.ReadFile(service.VideoStudioJobPath(job.ID, "image-0"))
	require.NoError(t, err)
	assert.Equal(t, data, result)
}

func TestVideoStudioJobUsesExistingDownloadLimitForCapturedResponse(t *testing.T) {
	router, token, userID := setupStudioJobsTest(t)
	previousLimit := constant.MaxFileDownloadMB
	constant.MaxFileDownloadMB = 1
	t.Cleanup(func() { constant.MaxFileDownloadMB = previousLimit })
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"data":[{"b64_json":%q}]}`, strings.Repeat("A", 2*1024*1024))
	}))
	defer upstream.Close()
	createStudioJobChannel(t, upstream.URL, "gpt-image-1", constant.ChannelTypeOpenAI)
	job, response := submitStudioJobTest(t, router, token, common.GetUUID(), "/jobs/images/generations", `{"model":"gpt-image-1","prompt":"oversized fixture"}`)
	require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
	require.NoError(t, runVideoStudioJobs(context.Background(), "first"))
	persisted, err := model.FindStudioJob(userID, job.ID)
	require.NoError(t, err)
	assert.Equal(t, model.StudioJobUncertain, persisted.Status)
	require.NoError(t, runVideoStudioJobs(context.Background(), "second"))
	assert.Equal(t, int32(1), calls.Load())
	file, err := os.Stat(service.VideoStudioJobPath(job.ID, "response.bin"))
	require.NoError(t, err)
	assert.LessOrEqual(t, file.Size(), int64(1024*1024))
}
