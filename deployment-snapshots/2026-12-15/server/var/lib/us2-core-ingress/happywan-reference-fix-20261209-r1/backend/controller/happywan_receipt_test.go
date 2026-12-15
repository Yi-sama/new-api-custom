package controller

import (
	"context"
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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHappywanReferenceRejectionReceipt(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VIDEO_STUDIO_DATA_DIR", root)
	require.NoError(t, os.Mkdir(filepath.Join(root, "receipt"), 0700))
	rejection := `{"error":{"code":"invalid_request","message":"input_reference \u53ea\u80fd\u63d0\u4f9b\u4e00\u4e2a\u9996\u5e27\uff1b\u591a\u56fe\u8bf7\u4f7f\u7528 images (request id: private-fixture)"}}`
	wrapped, err := common.Marshal(map[string]any{"code": "fail_to_fetch_task", "message": rejection})
	require.NoError(t, err)
	for _, tc := range []struct {
		name, body, status string
		terminal           bool
	}{
		{"wrapped rejection after restart", string(wrapped), "400", true},
		{"direct rejection", rejection, "400", true},
		{"ambiguous server error stays uncertain", string(wrapped), "503", false},
		{"unknown 400 stays uncertain", `{"error":{"code":"unknown","message":"private-fixture"}}`, "400", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, os.WriteFile(filepath.Join(root, "receipt", "response.bin"), []byte(tc.body), 0600))
			require.NoError(t, os.WriteFile(filepath.Join(root, "receipt", "relay-status"), []byte(tc.status), 0600))
			job := &model.StudioJob{ID: "receipt", Kind: "video", Status: model.StudioJobUncertain}
			reason, rejected := studioCapturedResponseError(job, 0)
			assert.True(t, rejected)
			assert.Equal(t, tc.terminal, reason != "")
			assert.NotContains(t, reason, "private-fixture")
			if tc.terminal {
				assert.Equal(t, "\u53c2\u8003\u56fe\u53c2\u6570\u683c\u5f0f\u4e0d\u5339\u914d\uff1a\u9996\u5e27\u53ea\u80fd\u4e00\u5f20\uff0c\u591a\u56fe\u8bf7\u4f7f\u7528\u591a\u56fe\u53c2\u8003\u3002\u4efb\u52a1\u672a\u88ab\u63a5\u53d7\u3002", reason)
			}
		})
	}
}

func TestHappywanRejectedJobReconcilesWithoutSubmission(t *testing.T) {
	_, _, userID := setupStudioJobsTest(t)
	t.Setenv("VIDEO_STUDIO_PAUSE_FILE", "")
	t.Setenv("VIDEO_STUDIO_IMAGE_CONCURRENCY", "1")
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "must not replay", http.StatusInternalServerError)
	}))
	defer upstream.Close()
	createStudioJobChannel(t, upstream.URL, "happywan", constant.ChannelTypeSora)
	body, err := common.Marshal(map[string]any{
		"code":    "fail_to_fetch_task",
		"message": `{"error":{"code":"invalid_request","message":"input_reference \u53ea\u80fd\u63d0\u4f9b\u4e00\u4e2a\u9996\u5e27\uff1b\u591a\u56fe\u8bf7\u4f7f\u7528 images"}}`,
	})
	require.NoError(t, err)
	job := &model.StudioJob{
		ID: "studio_" + common.GetUUID(), UserID: userID, RequestID: common.GetUUID(),
		Kind: "video", Operation: "videos", Group: "default", Model: "happywan",
		TaskID: model.GenerateTaskID(), Status: model.StudioJobUncertain,
		Error:      "upstream submission could not be confirmed; do not automatically resubmit",
		RunnerTask: "old-run", UpdatedAt: common.GetTimestamp() - 301,
	}
	require.NoError(t, model.DB.Create(job).Error)
	require.NoError(t, service.StoreStudioFile(job.ID, "response.bin", strings.NewReader(string(body)), 0))
	require.NoError(t, service.StoreStudioFile(job.ID, "relay-status", strings.NewReader("400"), 0))
	for _, run := range []string{"reconcile", "reconcile-again"} {
		require.NoError(t, runVideoStudioJobs(context.Background(), run))
		got, err := model.FindStudioJob(userID, job.ID)
		require.NoError(t, err)
		assert.Equal(t, model.StudioJobFailed, got.Status)
		assert.NotEmpty(t, got.Error)
		assert.Equal(t, job.TaskID, got.TaskID)
	}
	assert.Zero(t, calls.Load())
	quota, err := model.GetUserQuota(userID, false)
	require.NoError(t, err)
	assert.Equal(t, 10_000_000, quota)
}
