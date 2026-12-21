package sora

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestZenveoMappedVideoBodyOnRetry(t *testing.T) {
	const name = "Y2-kling-v4.5-fast-multi-v1"
	const profile = `{"provider":"zenveo","fixed_resolution":true,
		"video":{"currency":"USD","billing_unit":"second","durations":[5],"resolutions":["720p"],"require_duration":true},
		"zenveo_tariff":{"unit":"second","generation":{"720p":"0.22"},"reference":{"720p":"0"}}}`
	db := zenveoTestCatalog(t, `{"`+name+`":1}`)
	require.NoError(t, db.Create(&model.Model{ModelName: name, Status: 1, Parameters: profile}).Error)

	const raw = `{"model":"` + name + `","prompt":"测试","seconds":5,"mode":"text"}`
	c, info, a := zenveoTestRequest(t, name, strings.NewReader(raw), "application/json")
	common.SetContextKey(c, constant.ContextKeyOriginalModel, name)
	common.SetContextKey(c, constant.ContextKeyChannelId, info.ChannelId)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, info.ChannelBaseUrl)
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
	common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{PassThroughBodyEnabled: true})
	c.Set("model_mapping", `{"`+name+`":"kling-4.5-\u5feb\u901f"}`)

	calls := 0
	mockGwayTransport(t, func(req *http.Request) (*http.Response, error) {
		calls++
		assert.Equal(t, http.MethodPost, req.Method)
		assert.Equal(t, "/v1/videos", req.URL.Path)
		assert.Equal(t, "application/json", req.Header.Get("Content-Type"))
		wire, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		assert.True(t, utf8.Valid(wire))
		assert.NotContains(t, string(wire), name)
		var sent map[string]any
		require.NoError(t, common.Unmarshal(wire, &sent))
		assert.Equal(t, map[string]any{"model": "kling-4.5-快速", "prompt": "测试", "seconds": "5"}, sent)
		require.NotNil(t, req.GetBody)
		replay, err := req.GetBody()
		require.NoError(t, err)
		defer replay.Close()
		replayed, err := io.ReadAll(replay)
		require.NoError(t, err)
		assert.Equal(t, wire, replayed)
		return gwayMockResponse(http.StatusForbidden, `{"error":{"code":"permission_denied"}}`), nil
	})

	// The controller owns retries. Rebuild the attempt from the same client body.
	for range 2 {
		info.InitChannelMeta(c)
		a.Init(info)
		require.NoError(t, helper.ModelMappedHelper(c, info, nil))
		require.Nil(t, a.ValidateRequestAndSetAction(c, info))
		body, err := a.BuildRequestBody(c, info)
		require.NoError(t, err)
		resp, err := a.DoRequest(c, info, body)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	}
	assert.Equal(t, 2, calls)
	storage, err := common.GetBodyStorage(c)
	require.NoError(t, err)
	original, err := storage.Bytes()
	require.NoError(t, err)
	assert.Equal(t, raw, string(original))
}
