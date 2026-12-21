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

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudioP1NanoReferenceJob(t *testing.T) {
	for _, format := range []string{"json", "multipart"} {
		t.Run(format, func(t *testing.T) {
			router, token, userID := setupStudioJobsTest(t)
			previousLimit := constant.MaxFileDownloadMB
			constant.MaxFileDownloadMB = 20
			t.Cleanup(func() { constant.MaxFileDownloadMB = previousLimit })
			require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"sora-2":1,"gpt-image-1":1,"nano-banana-pro":1}`))
			const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jfZkAAAAASUVORK5CYII="
			reference, err := base64.StdEncoding.DecodeString(png)
			require.NoError(t, err)
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				assert.Equal(t, "/v1beta/models/nano-banana-pro:generateContent", r.URL.Path)
				assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
				assert.Equal(t, "local-dummy-key", r.Header.Get("x-goog-api-key"))
				var request dto.GeminiChatRequest
				require.NoError(t, common.DecodeJson(r.Body, &request))
				require.Len(t, request.Contents, 1)
				require.Len(t, request.Contents[0].Parts, 3)
				assert.Equal(t, "edit both references", request.Contents[0].Parts[0].Text)
				for _, part := range request.Contents[0].Parts[1:] {
					require.NotNil(t, part.InlineData)
					assert.Equal(t, "image/png", part.InlineData.MimeType)
					assert.Equal(t, png, part.InlineData.Data)
				}
				assert.JSONEq(t, `{"aspectRatio":"4:3","imageSize":"2K"}`, string(request.GenerationConfig.ImageConfig))
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprintf(w, `{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":%q}}]}}],"usageMetadata":{"promptTokenCount":20,"candidatesTokenCount":1400,"totalTokenCount":1420}}`, png)
			}))
			defer upstream.Close()
			createStudioJobChannel(t, upstream.URL, "nano-banana-pro", constant.ChannelTypeGemini)
			require.NoError(t, model.DB.Create(&model.Model{
				ModelName: "nano-banana-pro", Status: 1,
				Endpoints: `{"image-generation":"/v1/images/generations"}`,
			}).Error)
			var body bytes.Buffer
			contentType := "application/json"
			if format == "json" {
				_, err = fmt.Fprintf(&body, `{"model":"nano-banana-pro","prompt":"edit both references","images":["data:image/png;base64,%s","data:image/png;base64,%s"],"n":1,"size":"4:3","quality":"high"}`, png, png)
				require.NoError(t, err)
			} else {
				form := multipart.NewWriter(&body)
				for key, value := range map[string]string{
					"model": "nano-banana-pro", "prompt": "edit both references", "n": "1", "size": "4:3", "quality": "high",
				} {
					require.NoError(t, form.WriteField(key, value))
				}
				for _, name := range []string{"first.png", "second.png"} {
					file, err := form.CreateFormFile("image[]", name)
					require.NoError(t, err)
					_, err = file.Write(reference)
					require.NoError(t, err)
				}
				require.NoError(t, form.Close())
				contentType = form.FormDataContentType()
			}
			request := httptest.NewRequest(http.MethodPost, "/jobs/images/edits", &body)
			request.Header.Set("Content-Type", contentType)
			request.Header.Set("Authorization", "Bearer "+token)
			request.Header.Set("Idempotency-Key", common.GetUUID())
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
			var envelope struct{ Data model.StudioJob }
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &envelope))
			require.NoError(t, runVideoStudioJobs(context.Background(), "nano-reference"))
			job, err := model.FindStudioJob(userID, envelope.Data.ID)
			require.NoError(t, err)
			require.Equal(t, model.StudioJobSucceeded, job.Status, job.Error)
			data, err := os.ReadFile(service.VideoStudioJobPath(job.ID, "image-0"))
			require.NoError(t, err)
			assert.Equal(t, reference, data)
			quota, err := model.GetUserQuota(userID, false)
			require.NoError(t, err)
			assert.Less(t, quota, 10_000_000)
			require.NoError(t, runVideoStudioJobs(context.Background(), "nano-reference-recovery"))
			assert.Equal(t, int32(1), calls.Load())
			quotaAgain, err := model.GetUserQuota(userID, false)
			require.NoError(t, err)
			assert.Equal(t, quota, quotaAgain)
		})
	}
}

func TestStudioP1VideoSubmissionRejections(t *testing.T) {
	for _, test := range []struct {
		name, body, status, reason string
		httpStatus                 int
	}{
		{"quota", `{"code":"insufficient_user_quota","message":"private balance and provider account"}`, model.StudioJobFailed, "upstream account has insufficient quota for this video request", 402},
		{"model", `{"error":{"code":"model_not_found","message":"private group and request id"}}`, model.StudioJobFailed, "selected video model is unavailable upstream", 404},
		{"duration", `{"code":"fail_to_fetch_task","message":"{\"detail\":\"duration/seconds=\\\"10s\\\"; \\u4e0d\\u652f\\u6301\\u65f6\\u957f; \\u53ef\\u7528\\u503c:6\"}"}`, model.StudioJobFailed, "selected video model does not support the requested duration", 400},
		{"unknown client error", `{"error":{"code":"unknown_upstream_error","message":"private details"}}`, model.StudioJobUncertain, "", 400},
		{"server error is ambiguous", `{"code":"insufficient_user_quota","message":"private details"}`, model.StudioJobUncertain, "", 503},
		{"gateway body is ambiguous", `gateway timeout`, model.StudioJobUncertain, "", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			router, token, userID := setupStudioJobsTest(t)
			require.NoError(t, model.DB.AutoMigrate(&model.ChannelStatusCheck{}))
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(test.httpStatus)
				_, _ = io.WriteString(w, test.body)
			}))
			defer upstream.Close()
			createStudioJobChannel(t, upstream.URL, "sora-2", constant.ChannelTypeSora)
			job, response := submitStudioJobTest(t, router, token, common.GetUUID(), "/jobs/videos", `{"model":"sora-2","prompt":"offline fixture","seconds":"4"}`)
			require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
			require.NoError(t, runVideoStudioJobs(context.Background(), "reject-first"))
			got, err := model.FindStudioJob(userID, job.ID)
			require.NoError(t, err)
			assert.Equal(t, test.status, got.Status)
			if test.reason != "" {
				assert.Equal(t, test.reason, got.Error)
			}
			assert.NotContains(t, got.Error, "private")
			require.NoError(t, model.DB.Model(&model.StudioJob{}).Where("id = ?", job.ID).Update("updated_at", common.GetTimestamp()-301).Error)
			require.NoError(t, runVideoStudioJobs(context.Background(), "reject-reconcile"))
			got, err = model.FindStudioJob(userID, job.ID)
			require.NoError(t, err)
			assert.Equal(t, test.status, got.Status, "a saved server error must remain ambiguous on reconciliation")
			assert.Equal(t, int32(1), calls.Load())
			quota, err := model.GetUserQuota(userID, false)
			require.NoError(t, err)
			assert.Equal(t, 10_000_000, quota)
		})
	}
}

func TestStudioUncertainRecoveryStopsAfterFinalCheck(t *testing.T) {
	_, _, userID := setupStudioJobsTest(t)
	previousTimeout := constant.TaskTimeoutMinutes
	t.Cleanup(func() { constant.TaskTimeoutMinutes = previousTimeout })
	constant.TaskTimeoutMinutes = 24 * 60
	now := common.GetTimestamp()
	created := now - 8*24*60*60
	deadline := created + 24*60*60
	job := &model.StudioJob{
		ID: "studio_" + common.GetUUID(), UserID: userID, RequestID: common.GetUUID(), Kind: "video",
		TaskID: "orphaned-video", Status: model.StudioJobUncertain, Error: "original reason",
		RunnerTask: "original-run", RetryCount: 1, CreatedAt: created, UpdatedAt: deadline - 1,
	}
	require.NoError(t, model.DB.Create(job).Error)
	require.False(t, model.StudioRecoveryPaused(job))
	require.True(t, model.HasPendingStudioJobs())
	require.NoError(t, runVideoStudioJobs(context.Background(), "final-check"))
	checked, err := model.FindStudioJob(userID, job.ID)
	require.NoError(t, err)
	require.GreaterOrEqual(t, checked.UpdatedAt, now)
	require.True(t, model.StudioRecoveryPaused(checked))

	// Model the same job after the cooldown has elapsed, with no new evidence.
	require.NoError(t, model.DB.Model(job).UpdateColumn("updated_at", deadline).Error)
	require.False(t, model.HasPendingStudioJobs())
	require.NoError(t, runVideoStudioJobs(context.Background(), "unrelated-run"))
	unchanged, err := model.FindStudioJob(userID, job.ID)
	require.NoError(t, err)
	job.UpdatedAt = deadline
	assert.Equal(t, job, unchanged, "preserve the receipt, uncertainty, runner and timestamp")

	require.NoError(t, model.DB.Create(&model.Task{UserId: userID + 1, TaskID: job.TaskID, Status: model.TaskStatusSuccess}).Error)
	require.NoError(t, model.DB.Create(&model.Task{UserId: userID, TaskID: job.TaskID, Status: model.TaskStatusInProgress}).Error)
	assert.False(t, model.HasPendingStudioJobs())
	pending, err := model.UnfinishedStudioJobs()
	require.NoError(t, err)
	assert.Empty(t, pending, "other users' results and in-progress tasks cannot restart a paused job")

	for _, disabled := range []int{0, -1} {
		constant.TaskTimeoutMinutes = disabled
		assert.False(t, model.StudioRecoveryPaused(unchanged))
		assert.True(t, model.HasPendingStudioJobs())
		pending, err = model.UnfinishedStudioJobs()
		require.NoError(t, err)
		assert.Len(t, pending, 1)
	}
	constant.TaskTimeoutMinutes = 24 * 60
	for _, unknown := range []any{0, nil} {
		require.NoError(t, model.DB.Model(job).UpdateColumn("created_at", unknown).Error)
		assert.True(t, model.HasPendingStudioJobs())
		pending, err = model.UnfinishedStudioJobs()
		require.NoError(t, err)
		require.Len(t, pending, 1)
		assert.False(t, model.StudioRecoveryPaused(&pending[0]))
	}
}

func TestStudioP1ReconcilesUncertainEvidenceWithoutGenerationOrBilling(t *testing.T) {
	_, _, userID := setupStudioJobsTest(t)
	previousTimeout := constant.TaskTimeoutMinutes
	constant.TaskTimeoutMinutes = 24 * 60
	t.Cleanup(func() { constant.TaskTimeoutMinutes = previousTimeout })
	previousLimit := constant.MaxFileDownloadMB
	constant.MaxFileDownloadMB = 20
	t.Cleanup(func() { constant.MaxFileDownloadMB = previousLimit })
	nativeVideo := &model.Task{
		TaskID: "task-uncertain-video", UserId: userID, Status: model.TaskStatusFailure,
		FailReason: "generation timed out after 1440 minutes",
	}
	nativeMJ := &model.Task{
		TaskID: "task-uncertain-mj", UserId: userID, Platform: constant.TaskPlatformOCMJ,
		Status: model.TaskStatusFailure, FailReason: "task timed out", Quota: 0,
	}
	channel := &model.Channel{Type: constant.ChannelTypeVidu, Key: "dummy", Status: common.ChannelStatusEnabled, Name: "saved-video"}
	require.NoError(t, model.DB.Create(channel).Error)
	nativeSuccess := &model.Task{
		TaskID: "task-uncertain-success", UserId: userID, ChannelId: channel.Id, Status: model.TaskStatusSuccess,
		PrivateData: model.TaskPrivateData{ResultURL: "data:video/mp4;base64,c2F2ZWQtdmlkZW8="},
	}
	require.NoError(t, model.DB.Create(nativeVideo).Error)
	require.NoError(t, model.DB.Create(nativeMJ).Error)
	require.NoError(t, model.DB.Create(nativeSuccess).Error)
	nestedModel, err := common.Marshal(map[string]any{
		"code":    "fail_to_fetch_task",
		"message": `{"error":{"code":"model_not_found","message":"private provider group"}}`,
	})
	require.NoError(t, err)
	legacyQuota, err := common.Marshal(map[string]any{
		"code": "fail_to_fetch_task", "message": `{"code":"insufficient_user_quota","message":"private balance"}`,
	})
	require.NoError(t, err)
	for _, test := range []struct {
		name, kind, taskID, response, wantStatus, wantError string
	}{
		{"legacy model rejection", "video", "preallocated-only", string(nestedModel), model.StudioJobFailed, "selected video model is unavailable upstream"},
		{"legacy quota rejection", "video", "preallocated-only-2", string(legacyQuota), model.StudioJobFailed, "upstream account has insufficient quota for this video request"},
		{"native video failure", "video", nativeVideo.TaskID, "", model.StudioJobFailed, "video generation timed out"},
		{"native video success", "video", nativeSuccess.TaskID, "", model.StudioJobSucceeded, ""},
		{"native MJ failure", "image", nativeMJ.TaskID, "", model.StudioJobFailed, nativeMJ.FailReason},
		{"saved image", "image", "preallocated-image", `{"data":[{"b64_json":"c2F2ZWQtaW1hZ2U="}]}`, model.StudioJobSucceeded, ""},
		{"saved image with null error", "image", "preallocated-image-null", `{"error":null,"data":[{"b64_json":"c2F2ZWQtaW1hZ2U="}]}`, model.StudioJobSucceeded, ""},
		{"ambiguous image", "image", "preallocated-unknown", `{"error":{"code":"unknown_upstream_error","message":"private details"}}`, model.StudioJobUncertain, "original uncertain reason"},
		{"missing receipt", "video", "preallocated-missing", "", model.StudioJobUncertain, "original uncertain reason"},
	} {
		t.Run(test.name, func(t *testing.T) {
			job := &model.StudioJob{
				ID: "studio_" + common.GetUUID(), UserID: userID, RequestID: common.GetUUID(), Kind: test.kind,
				TaskID: test.taskID, Status: model.StudioJobUncertain, Error: "original uncertain reason",
				RunnerTask: "old-run", UpdatedAt: common.GetTimestamp() - 301,
			}
			if test.taskID == nativeVideo.TaskID || test.taskID == nativeMJ.TaskID || test.taskID == nativeSuccess.TaskID {
				// A late native result must wake even an already checked, expired job.
				job.CreatedAt = common.GetTimestamp() - 8*24*60*60
			}
			require.NoError(t, model.DB.Create(job).Error)
			require.NoError(t, service.StoreStudioFile(job.ID, "request.bin", strings.NewReader("already submitted"), 0))
			if test.response != "" {
				require.NoError(t, service.StoreStudioFile(job.ID, "response.bin", strings.NewReader(test.response), 0))
			}
			require.True(t, model.HasPendingStudioJobs(), "old uncertain jobs must wake the evidence-only recovery")
			require.NoError(t, runVideoStudioJobs(context.Background(), "evidence-recovery"))
			got, err := model.FindStudioJob(userID, job.ID)
			require.NoError(t, err)
			assert.Equal(t, test.wantStatus, got.Status)
			assert.Equal(t, test.wantError, got.Error)
			assert.NotContains(t, got.Error, "private")
			if test.taskID == nativeSuccess.TaskID {
				data, err := os.ReadFile(service.VideoStudioJobPath(job.ID, "video"))
				require.NoError(t, err)
				assert.Equal(t, []byte("saved-video"), data)
			}
			if test.wantStatus != model.StudioJobSucceeded {
				_, err = os.Stat(service.VideoStudioJobPath(job.ID, "result.json"))
				assert.True(t, os.IsNotExist(err))
			}
			before := got.UpdatedAt
			require.NoError(t, runVideoStudioJobs(context.Background(), "no-replay"))
			got, err = model.FindStudioJob(userID, job.ID)
			require.NoError(t, err)
			assert.Equal(t, before, got.UpdatedAt, "unchanged uncertain jobs must be throttled")
		})
	}
	quota, err := model.GetUserQuota(userID, false)
	require.NoError(t, err)
	assert.Equal(t, 10_000_000, quota, "reconciliation does not settle, refund or generate")
	var nativeCount int64
	require.NoError(t, model.DB.Model(&model.Task{}).Count(&nativeCount).Error)
	assert.Equal(t, int64(3), nativeCount)
	var holds int64
	require.NoError(t, model.DB.Model(&model.WalletPreConsumeRecord{}).Count(&holds).Error)
	assert.Zero(t, holds, "recovery must not reserve and then refund a second charge")
	require.False(t, model.HasPendingStudioJobs(), "recent unchanged uncertain jobs should not continuously wake the runner")
}

func TestStudioP1NativeVideoFailureKeepsProviderDetailsPrivate(t *testing.T) {
	for _, test := range []struct{ reason, want string }{
		{"Task timed out", "video generation timed out"},
		{"上游任务超时，private request ID", "video generation timed out"},
		{`{"message":"private provider account and request ID"}`, "video generation failed"},
		{"", "video generation failed"},
	} {
		job := &model.StudioJob{Kind: "video", Status: model.StudioJobSubmitted}
		task := &model.Task{Status: model.TaskStatusFailure, FailReason: test.reason}
		require.NoError(t, syncStudioVideoResult(context.Background(), job, task))
		assert.Equal(t, model.StudioJobFailed, job.Status)
		assert.Equal(t, test.want, job.Error, test.reason)
		assert.Equal(t, test.reason, task.FailReason, "native evidence must stay intact")
	}
}
