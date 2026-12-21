package sora

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSoraParseResponseDefersPresentation(t *testing.T) {
	const raw = `{"id":"upstream","task_id":"legacy","model":"demo","status":"queued","seconds":5,"progress":0,"seed":9007199254740993}`
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	info := &relaycommon.RelayInfo{TaskRelayInfo: &relaycommon.TaskRelayInfo{PublicTaskID: "task_public"}}
	a := &TaskAdaptor{}
	resp := gwayMockResponse(http.StatusAccepted, raw)
	defer resp.Body.Close()
	parsed, taskErr := a.ParseResponse(c, resp, info)
	require.Nil(t, taskErr)
	require.NotNil(t, parsed)
	assert.False(t, c.Writer.Written())
	assert.Equal(t, "upstream", parsed.UpstreamTaskID)
	assert.Equal(t, raw, string(parsed.TaskData))
	assert.Nil(t, parsed.Immediate)
	client, err := common.Marshal(parsed.ClientResponse)
	require.NoError(t, err)
	assert.JSONEq(t, `{"id":"task_public","task_id":"task_public","object":"","model":"demo","status":"queued","seconds":5,"progress":0,"created_at":0}`, string(client))

	task := &model.Task{TaskID: info.PublicTaskID, Data: parsed.TaskData}
	view, err := a.ConvertToOpenAIVideo(task)
	require.NoError(t, err)
	assert.Contains(t, string(view), `"seed":9007199254740993`)
	assert.Contains(t, string(view), `"id":"task_public"`)
	assert.Contains(t, string(view), `"task_id":"task_public"`)
	assert.NotContains(t, string(view), "upstream")
	assert.NotContains(t, string(view), "legacy")
	assert.Equal(t, raw, string(task.Data))
}

func TestSoraTerminalSubmissions(t *testing.T) {
	for _, tc := range []struct{ raw, status, url, reason string }{
		{`{"task_id":"provider","status":"completed","result_urls":["https://example.invalid/video.mp4"]}`, model.TaskStatusSuccess, "https://example.invalid/video.mp4", ""},
		{`{"task_id":"provider","status":"failed","error":{"message":"rejected"}}`, model.TaskStatusFailure, "", "rejected"},
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		info := &relaycommon.RelayInfo{TaskRelayInfo: &relaycommon.TaskRelayInfo{PublicTaskID: "task_public"}}
		resp := gwayMockResponse(http.StatusCreated, tc.raw)
		parsed, taskErr := (&TaskAdaptor{}).ParseResponse(c, resp, info)
		require.NoError(t, resp.Body.Close())
		require.Nil(t, taskErr)
		require.NotNil(t, parsed)
		assert.False(t, c.Writer.Written())
		assert.Equal(t, "provider", parsed.UpstreamTaskID)
		require.NotNil(t, parsed.Immediate)
		assert.Equal(t, tc.status, parsed.Immediate.Status)
		assert.Equal(t, "100%", parsed.Immediate.Progress)
		assert.Equal(t, tc.url, parsed.Immediate.Url)
		assert.Equal(t, tc.reason, parsed.Immediate.Reason)
	}
}

func TestSoraInvalidAcceptedResponseDoesNotRetry(t *testing.T) {
	for _, raw := range []string{`{"id":"private-id",`, `{"id":" ","task_id":""}`} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		info := &relaycommon.RelayInfo{TaskRelayInfo: &relaycommon.TaskRelayInfo{PublicTaskID: "task_public"}}
		resp := gwayMockResponse(http.StatusOK, raw)
		parsed, taskErr := (&TaskAdaptor{}).ParseResponse(c, resp, info)
		require.NoError(t, resp.Body.Close())
		require.NotNil(t, taskErr)
		assert.Nil(t, parsed)
		assert.True(t, taskErr.NoRetry)
		assert.NotContains(t, taskErr.Message, "private-id")
		assert.False(t, c.Writer.Written())
	}
}

func TestSoraPollsStoredUpstreamID(t *testing.T) {
	const raw = `{"status":"processing","progress":41.5,"seconds":"5"}`
	mockGwayTransport(t, func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, http.MethodGet, req.Method)
		assert.Equal(t, "/v1/videos/vendor%2Fjob%3F1", req.URL.EscapedPath())
		assert.Empty(t, req.URL.RawQuery)
		return gwayMockResponse(http.StatusOK, raw), nil
	})
	a := &TaskAdaptor{}
	task := &model.Task{TaskID: "task_public", PrivateData: model.TaskPrivateData{UpstreamTaskID: "vendor/job?1"}}
	resp, err := a.FetchTask("https://example.invalid/", "fixture", task, "")
	require.NoError(t, err)
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	state, err := a.ParseTaskResult(task, resp, data)
	require.NoError(t, err)
	assert.Equal(t, model.TaskStatusInProgress, state.Status)
	assert.Equal(t, "41.5%", state.Progress)
	state, err = a.ParseTaskResult(task, resp, []byte(`{"status":"pending","progress":"waiting","seconds":5}`))
	require.NoError(t, err)
	assert.Equal(t, model.TaskStatusQueued, state.Status)
	assert.Empty(t, state.Progress)
}

func TestSoraMappedReferenceAndRetryIsolation(t *testing.T) {
	const body = `{"model":"alias","prompt":"pan","seconds":"5","input_reference":"https://example.invalid/a.png"}`
	c, info, a := zenveoTestRequest(t, "alias", strings.NewReader(body), "application/json")
	info.UpstreamModelName, info.PublicTaskID = "sd2.5-gw-jm-480p-lj", "task_public"
	sub, err := parseZBCVideoSubmission(c)
	require.NoError(t, err)
	c.Set(zbcSubmissionKey, sub)
	for range 2 {
		require.Nil(t, a.ValidateMappedTask(c, info))
	}
	assert.Equal(t, constant.TaskActionImageToVideo, info.Action)
	out, err := a.BuildRequestBody(c, info)
	require.NoError(t, err)
	var sent map[string]any
	require.NoError(t, common.DecodeJson(out, &sent))
	assert.Equal(t, "pan\n\n@image1", sent["prompt"])
	assert.Equal(t, []any{"https://example.invalid/a.png"}, sent["images"])
	assert.NotContains(t, sent, "input_reference")
	assert.Empty(t, sub.body.Images)
	assert.Contains(t, sub.jsonFields, "input_reference")

	c.Set(heyRouteBillingKey, heyRouteBilling{Seconds: 9})
	info.ChannelBaseUrl = "https://example.invalid"
	a.Init(info)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))
	out, err = a.BuildRequestBody(c, info)
	require.NoError(t, err)
	sent = nil
	require.NoError(t, common.DecodeJson(out, &sent))
	assert.Equal(t, "5", sent["seconds"])
	assert.Equal(t, "pan", sent["prompt"])
	assert.Equal(t, "https://example.invalid/a.png", sent["input_reference"])
}

func TestSoraDurationCannotMaskInvalidSeconds(t *testing.T) {
	for _, seconds := range []string{"-1", "5", "18446744073709551615"} {
		payload := `{"model":"sora-2","prompt":"pan","duration":4,"seconds":"` + seconds + `"}`
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", strings.NewReader(payload))
		c.Request.Header.Set("Content-Type", "application/json")
		t.Cleanup(func() { common.CleanupBodyStorage(c) })
		info := &relaycommon.RelayInfo{TaskRelayInfo: &relaycommon.TaskRelayInfo{}}
		taskErr := (&TaskAdaptor{}).ValidateRequestAndSetAction(c, info)
		require.NotNil(t, taskErr)
		assert.Equal(t, http.StatusBadRequest, taskErr.StatusCode)
		assert.Equal(t, "invalid_seconds", taskErr.Code)
	}
}

func TestSoraBuildRequestBodyReturnsReplayablePassThroughBody(t *testing.T) {
	payload := []byte("opaque-sora-request-body")
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", bytes.NewReader(payload))
	c.Request.Header.Set("Content-Type", "application/octet-stream")
	defer common.CleanupBodyStorage(c)

	info := &relaycommon.RelayInfo{}
	body, err := (&TaskAdaptor{}).BuildRequestBody(c, info)
	require.NoError(t, err)
	replayable, ok := body.(common.ReplayableBody)
	require.True(t, ok)

	sent, err := io.ReadAll(body)
	require.NoError(t, err)
	assert.Equal(t, payload, sent)
	assert.EqualValues(t, len(payload), replayable.Size())

	replayBody, err := replayable.NewReader()
	require.NoError(t, err)
	replay, err := io.ReadAll(replayBody)
	require.NoError(t, err)
	require.NoError(t, replayBody.Close())
	assert.Equal(t, payload, replay)
}
