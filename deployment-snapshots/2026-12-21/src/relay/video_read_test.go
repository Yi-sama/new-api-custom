package relay

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestStagedVideoRead(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	c.Request.Header.Set("Content-Type", "application/json")
	common.SetContextKey(c, constant.ContextKeyUserId, 18)
	common.SetContextKey(c, constant.ContextKeyTokenId, 3)
	common.SetContextKey(c, constant.ContextKeyChannelId, 9)
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeSub2API)
	common.SetContextKey(c, constant.ContextKeyChannelKey, "test")
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, "http://sub2api.invalid")
	common.SetContextKey(c, constant.ContextKeyOriginalModel, service.VideoReadModel)
	id, err := service.BindVideoReadFile(c, "file-upstream")
	require.NoError(t, err)
	defer service.ForgetVideoReadFile(c, id)
	payload := `{"model":"gpt-6.3-astra","stream":false,"tools":[{"type":"video_read","execution":"server"}],"input":[{"role":"user","content":[{"type":"input_text","text":"describe it"},{"type":"input_video_reference","execution":"server","file_id":"` + id + `"}]}]}`
	var req dto.OpenAIResponsesRequest
	require.NoError(t, common.Unmarshal([]byte(payload), &req))
	require.NoError(t, common.ReplaceRequestBody(c, []byte(payload)))
	defer common.CleanupBodyStorage(c)
	channel, found := service.GetPreferredChannelByAffinity(c, req.Model, "standard")
	require.True(t, found)
	require.Equal(t, 9, channel)
	for _, pass := range []bool{false, true} {
		common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{PassThroughBodyEnabled: pass})
		info := relaycommon.GenRelayInfoResponses(c, &req)
		_, body, closer, apiErr := PrepareResponsesRequest(c, info, &req)
		require.Nil(t, apiErr)
		wire, readErr := io.ReadAll(body)
		require.NoError(t, closer.Close())
		require.NoError(t, readErr)
		require.JSONEq(t, strings.Replace(payload, id, "file-upstream", 1), string(wire))
		require.Contains(t, string(req.Input), id)
	}
	for _, tc := range []struct {
		from, to string
		status   int
	}{
		{`"stream":false`, `"stream":true`, 400},
		{`"server"`, `"client"`, 400},
		{`"execution":"server","file_id"`, `"file_id"`, 400},
		{id, "file-upstream", 404},
		{`"input_text"`, `"input_image"`, 400},
	} {
		var bad dto.OpenAIResponsesRequest
		require.NoError(t, common.Unmarshal([]byte(strings.Replace(payload, tc.from, tc.to, 1)), &bad))
		_, apiErr := resolveStagedVideo(c, &bad)
		require.NotNil(t, apiErr, tc.from)
		require.Equal(t, tc.status, apiErr.StatusCode)
	}
	for _, name := range []constant.ContextKey{constant.ContextKeyUserId, constant.ContextKeyTokenId, constant.ContextKeyChannelId} {
		prev := common.GetContextKeyInt(c, name)
		common.SetContextKey(c, name, prev+1)
		_, apiErr := resolveStagedVideo(c, &req)
		require.NotNil(t, apiErr)
		require.Equal(t, 404, apiErr.StatusCode)
		common.SetContextKey(c, name, prev)
	}
	common.SetContextKey(c, constant.ContextKeyChannelKey, "rotated")
	_, apiErr := resolveStagedVideo(c, &req)
	require.NotNil(t, apiErr)
	require.Equal(t, 404, apiErr.StatusCode)
	common.SetContextKey(c, constant.ContextKeyChannelKey, "test")
	service.ForgetVideoReadFile(c, id)
	_, apiErr = resolveStagedVideo(c, &req)
	require.NotNil(t, apiErr)
	require.Equal(t, 404, apiErr.StatusCode)
}

func TestStagedVideoReadLeavesOrdinaryChatAlone(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeSub2API)
	var req dto.OpenAIResponsesRequest
	require.NoError(t, common.Unmarshal([]byte(`{"model":"gpt-6.3-astra","stream":true,"input":[{"role":"user","content":"explain input_video_reference"}],"tools":[{"type":"function","name":"video_read"}]}`), &req))
	video, err := resolveStagedVideo(c, &req)
	require.Nil(t, err)
	require.False(t, video)
}
