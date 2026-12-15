package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudioJobDetailReportsPublicFailureReason(t *testing.T) {
	router, token, userID := setupStudioJobsTest(t)
	const moderation = "视频内容可能不符合平台规范，请修改后重试。"
	const balance = "生成所用账户的余额或可用额度不足。"
	for _, tc := range []struct {
		name, kind, jobStatus, jobError, taskError, want string
		foreignTask                                      bool
	}{
		{name: "moderation", kind: "video", taskError: moderation + " private-response", want: moderation},
		{name: "async-image-quota", kind: "image", taskError: "账户余额不足: private-response", want: balance},
		{name: "request-quota", kind: "image", jobError: "account has insufficient quota", want: balance},
		{name: "upstream-quota", kind: "video", jobError: "upstream account has insufficient quota for this video request", want: "上游账户余额或可用额度不足，无法生成。"},
		{name: "unknown", kind: "video", taskError: "private-response"},
		{name: "moderation-service-error", kind: "video", taskError: "内容审核服务不可用"},
		{name: "other-account", kind: "video", taskError: moderation, foreignTask: true},
		{name: "uncertain", kind: "video", jobStatus: model.StudioJobUncertain, taskError: moderation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner := userID
			if tc.foreignTask {
				owner++
			}
			task := &model.Task{TaskID: "task-failure-" + tc.name, UserId: owner, Status: model.TaskStatusFailure, FailReason: tc.taskError, Data: []byte(`{"internal":"private-response"}`)}
			require.NoError(t, model.DB.Create(task).Error)
			job := &model.StudioJob{ID: "studio_failure_" + tc.name, UserID: userID, RequestID: common.GetUUID(), TaskID: task.TaskID, Kind: tc.kind, Status: tc.jobStatus, Error: tc.jobError}
			if job.Status == "" {
				job.Status = model.StudioJobFailed
			}
			require.NoError(t, model.DB.Create(job).Error)

			req := httptest.NewRequest(http.MethodGet, "/jobs/"+job.ID, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			require.Equal(t, http.StatusOK, res.Code, res.Body.String())
			var reply struct {
				Data map[string]any `json:"data"`
			}
			require.NoError(t, common.Unmarshal(res.Body.Bytes(), &reply))
			assert.Equal(t, job.Status, reply.Data["status"])
			if tc.want == "" {
				assert.NotContains(t, reply.Data, "failure_reason")
			} else {
				assert.Equal(t, tc.want, reply.Data["failure_reason"])
			}
			assert.NotContains(t, res.Body.String(), "private-response")
		})
	}
}

func TestStudioJobWalletRejectionKeepsReasonWithoutCallingProvider(t *testing.T) {
	router, token, userID := setupStudioJobsTest(t)
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer upstream.Close()
	createStudioJobChannel(t, upstream.URL, "gpt-image-1", constant.ChannelTypeOpenAI)
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", userID).Update("quota", 0).Error)
	job, submit := submitStudioJobTest(t, router, token, common.GetUUID(), "/jobs/images/generations", `{"model":"gpt-image-1","prompt":"fixture","n":1,"size":"1024x1024"}`)
	require.Equal(t, http.StatusAccepted, submit.Code, submit.Body.String())
	require.NoError(t, runVideoStudioJobs(context.Background(), "wallet-rejection"))

	req := httptest.NewRequest(http.MethodGet, "/jobs/"+job.ID, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	var reply struct {
		Data struct {
			Status        string `json:"status"`
			FailureReason string `json:"failure_reason"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(res.Body.Bytes(), &reply))
	assert.Equal(t, model.StudioJobFailed, reply.Data.Status)
	assert.Equal(t, "生成所用账户的余额或可用额度不足。", reply.Data.FailureReason)
	assert.Zero(t, calls.Load())
}
