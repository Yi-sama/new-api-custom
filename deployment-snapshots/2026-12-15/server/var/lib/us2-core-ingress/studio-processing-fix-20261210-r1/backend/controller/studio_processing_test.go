package controller

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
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

func TestStudioProcessingEncodedImageDelivered(t *testing.T) {
	router, token, userID := setupStudioJobsTest(t)
	previous := constant.MaxFileDownloadMB
	constant.MaxFileDownloadMB = 1
	t.Cleanup(func() { constant.MaxFileDownloadMB = previous })
	// A valid JPEG signature plus fixture bytes: encoded reply exceeds 1 MiB.
	image := append([]byte{0xff, 0xd8, 0xff, 0xe0}, []byte(strings.Repeat("a", 900*1024))...)
	payload := `{"data":[{"b64_json":"` + base64.StdEncoding.EncodeToString(image) + `"}]}`
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(payload))
	}))
	defer upstream.Close()
	createStudioJobChannel(t, upstream.URL, "gpt-image-1", constant.ChannelTypeOpenAI)
	job, response := submitStudioJobTest(t, router, token, common.GetUUID(), "/jobs/images/generations", `{"model":"gpt-image-1","prompt":"encoded fixture"}`)
	require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
	require.NoError(t, runVideoStudioJobs(context.Background(), "encoded"))
	actual, err := model.FindStudioJob(userID, job.ID)
	require.NoError(t, err)
	require.Equal(t, model.StudioJobSucceeded, actual.Status, actual.Error)
	stored, err := os.ReadFile(service.VideoStudioJobPath(job.ID, "image-0"))
	require.NoError(t, err)
	assert.Equal(t, image, stored)
	assert.Equal(t, int32(1), calls.Load())
}

func TestStudioProcessingCauseSurvivesReconciliation(t *testing.T) {
	_, _, userID := setupStudioJobsTest(t)
	job := &model.StudioJob{ID: "studio-size-evidence", UserID: userID, RequestID: common.GetUUID(),
		Kind: "image", Status: model.StudioJobUncertain, RunnerTask: "old",
		Error:     "upstream submission could not be confirmed; do not automatically resubmit",
		UpdatedAt: common.GetTimestamp() - 600}
	require.NoError(t, model.DB.Create(job).Error)
	body := `{"error":{"code":"read_response_body_failed","message":"http: request body too large"}}`
	require.NoError(t, service.StoreStudioFile(job.ID, "response.bin", strings.NewReader(body), 0))
	require.NoError(t, service.StoreStudioFile(job.ID, "relay-status", strings.NewReader("500"), 0))
	require.NoError(t, runVideoStudioJobs(context.Background(), "reconcile"))
	actual, err := model.FindStudioJob(userID, job.ID)
	require.NoError(t, err)
	assert.Equal(t, model.StudioJobUncertain, actual.Status)
	assert.Contains(t, actual.Error, "upstream response exceeded the studio response limit")
	assert.Equal(t, 0, actual.RetryCount)
	// Unknown body data must never become a public message or a rejection.
	require.NoError(t, service.StoreStudioFile(job.ID, "response.bin",
		strings.NewReader(`{"error":{"code":"something_private","message":"secret-token"}}`), 0))
	assert.Empty(t, studioCapturedProcessingError(job))
}

func TestStudioReviewCauseNotDiscarded(t *testing.T) {
	input := studioErrorReviewInput{Status: "uncertain",
		Error: "upstream response exceeded the studio response limit; generation outcome is unconfirmed; do not automatically resubmit"}
	fallback := studioErrorReviewCause(input)
	assert.Contains(t, fallback.MessageZH, "超过站点处理上限")
	choice := studioTranslationChoice{FinishReason: "stop"}
	payload, err := common.Marshal(studioErrorReviewResult{Category: "site",
		MessageZH: "站点读取图片返回内容时超过处理上限，请联系站长处理。",
		MessageEN: "The site exceeded its image response processing limit. Please contact the administrator."})
	require.NoError(t, err)
	choice.Message.Content = string(payload)
	result := studioParseErrorReview(input, choice)
	assert.Equal(t, "model", result.Source)
	assert.Contains(t, result.MessageZH, "读取图片")
	choice.Message.Content = `{"category":"temporary","message_zh":"请重试","message_en":"Please retry."}`
	assert.Equal(t, fallback, studioParseErrorReview(input, choice))
}
