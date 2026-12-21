package common

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/constant"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testReceiptID    = "12345678-1234-4567-89ab-123456789abc"
	testReceiptReply = "verified " + testReceiptID + "\n"
	testResponsesOK  = `{"model":"gpt-6.1-sol","status":"completed","service_tier":"default","error":null}`
	testChatOK       = `{"model":"gpt-6.1-sol","service_tier":"default","choices":[{"finish_reason":"stop"}]}`
)

// An empty expected query means the relay must not consult the ledger, even
// when a permissive verifier would have authorized the surcharge.
func fastReceiptSocket(t *testing.T, reply, wantQuery string) string {
	t.Helper()
	// Keep the address within sockaddr_un even with long Windows temp paths.
	t.Chdir(t.TempDir())
	const socket = "receipt.sock"
	ln, err := net.Listen("unix", socket)
	if errors.Is(err, syscall.EAFNOSUPPORT) || errors.Is(err, syscall.EPROTONOSUPPORT) ||
		(runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(10047))) {
		t.Skipf("Unix sockets unavailable: %v", err)
	}
	require.NoError(t, err)
	var queries []string
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			conn, err := ln.Accept()
			if errors.Is(err, net.ErrClosed) {
				return
			}
			if !assert.NoError(t, err) {
				return
			}
			assert.NoError(t, conn.SetDeadline(time.Now().Add(2*time.Second)))
			line, err := bufio.NewReader(conn).ReadString('\n')
			assert.NoError(t, err)
			queries = append(queries, line)
			_, err = io.WriteString(conn, reply)
			assert.NoError(t, err)
			conn.Close()
		}
	})
	t.Cleanup(func() {
		ln.Close()
		wg.Wait()
		if wantQuery == "" {
			assert.Empty(t, queries)
			return
		}
		require.Len(t, queries, 1, "settlement may consult the ledger only once")
		assert.JSONEq(t, wantQuery, queries[0])
	})
	return socket
}

func newFastReceiptInfo(mode int, stream bool) *RelayInfo {
	info := &RelayInfo{
		TokenFastMode: true, UsingGroup: "gpt-paid", OriginModelName: "gpt-6.1-sol",
		RelayMode: mode, IsStream: stream,
		ChannelMeta: &ChannelMeta{
			ChannelType: constant.ChannelTypeSub2API, ChannelId: 32,
			ChannelBaseUrl: "http://sub2api:8080", UpstreamModelName: "gpt-6.1-sol",
		},
	}
	info.ChannelSetting.TrustSub2APIFastProtocol = true
	if stream {
		info.StreamStatus = NewStreamStatus()
		info.StreamStatus.RequireTerminal()
	}
	return info
}

func fastReceiptRequest(t *testing.T, info *RelayInfo, path, model string) *http.Request {
	t.Helper()
	info.ConfigureFastMode()
	body, closer, err := info.FastModeRequestBody(strings.NewReader(`{"model":"` + model + `"}`))
	require.NoError(t, err)
	if closer != nil {
		t.Cleanup(func() { assert.NoError(t, closer.Close()) })
	}
	req, err := http.NewRequest(http.MethodPost, info.ChannelBaseUrl+path, body)
	require.NoError(t, err)
	if req.Body != nil {
		t.Cleanup(func() { req.Body.Close() })
	}
	return req
}

func captureFastReceiptResponse(info *RelayInfo, req *http.Request, ids ...string) {
	header := make(http.Header)
	for _, id := range ids {
		header.Add("X-Client-Request-ID", id)
	}
	info.ObserveFastModeProtocol(header)
	info.CaptureFastReceipt(&http.Response{Request: req, StatusCode: http.StatusOK, Header: header})
}

func TestFastReceiptSettlement(t *testing.T) {
	configurePaidGroupFastMode(t)
	for _, tc := range []struct {
		name, path, data string
		mode, channel    int
		end              StreamEndReason
	}{
		{"responses", "/v1/responses", testResponsesOK, relayconstant.RelayModeResponses, 32, StreamEndReasonNone},
		{"stream responses", "/v1/responses", `{"type":"response.completed","response":` + testResponsesOK + `}`, relayconstant.RelayModeResponses, 34, StreamEndReasonEOF},
		{"chat", "/v1/chat/completions", testChatOK, relayconstant.RelayModeChatCompletions, 34, StreamEndReasonNone},
		{"stream chat", "/v1/chat/completions", testChatOK, relayconstant.RelayModeChatCompletions, 32, StreamEndReasonDone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info := newFastReceiptInfo(tc.mode, tc.end != StreamEndReasonNone)
			info.ChannelId = tc.channel
			want := fmt.Sprintf(`{"id":%q,"model":"gpt-6.1-sol","channel":%d,"output":17,"path":%q,"stream":%t}`, testReceiptID, tc.channel, tc.path, info.IsStream)
			socket := fastReceiptSocket(t, testReceiptReply, want)
			req := fastReceiptRequest(t, info, tc.path, info.OriginModelName)
			req.Header = http.Header{
				"x-client-request-id": {testReceiptID}, "X-REQUEST-ID": {"spoof"},
				"X-Sub2API-Fast-Protocol": {"codex-oauth-priority-v1"}, "X-Oneapi-Request-Id": {"spoof"},
				"Accept": {"application/json"},
			}
			info.PrepareFastReceipt(req)
			assert.Equal(t, http.Header{"Accept": {"application/json"}}, req.Header)
			captureFastReceiptResponse(info, req, testReceiptID)
			info.ObserveFastModeTier([]byte(tc.data))
			info.ObserveResponseModel(info.OriginModelName)
			if info.IsStream {
				info.StreamStatus.MarkCompleted()
				info.StreamStatus.SetEndReason(tc.end, nil)
			}
			assert.False(t, info.VerifiedOAuthFast())
			assert.Equal(t, 100.0, info.PriceData.ApplyOtherRatiosToFloat(100))
			for range 2 {
				info.resolveFastReceipt(17, socket)
				assert.True(t, info.VerifiedOAuthFast())
				assert.Equal(t, "sub2api-oauth-ledger-v1", info.FastModeProtocol)
				assert.Equal(t, 2.0, info.FastModeBillingRatio())
				assert.Equal(t, 200.0, info.PriceData.ApplyOtherRatiosToFloat(100))
			}
		})
	}
}

func TestFastReceiptExactReply(t *testing.T) {
	configurePaidGroupFastMode(t)
	const want = `{"id":"` + testReceiptID + `","model":"gpt-6.1-sol","channel":32,"output":17,"path":"/v1/responses","stream":false}`
	for _, tc := range []struct{ name, reply string }{
		{"different id", "verified 12345678-1234-4567-89ab-123456789abd\n"},
		{"ledger rejects account", "denied\n"},
		{"missing newline", strings.TrimSuffix(testReceiptReply, "\n")},
		{"extra byte", testReceiptReply + "x"},
		{"closed without reply", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			socket := fastReceiptSocket(t, tc.reply, want)
			info := newFastReceiptInfo(relayconstant.RelayModeResponses, false)
			req := fastReceiptRequest(t, info, "/v1/responses", info.OriginModelName)
			info.PrepareFastReceipt(req)
			captureFastReceiptResponse(info, req, testReceiptID)
			info.ObserveFastModeTier([]byte(testResponsesOK))
			info.resolveFastReceipt(17, socket)
			info.resolveFastReceipt(17, socket)
			assert.False(t, info.VerifiedOAuthFast())
			assert.Equal(t, 1.0, info.FastModeBillingRatio())
			assert.Equal(t, 100.0, info.PriceData.ApplyOtherRatiosToFloat(100))
		})
	}
}

func TestFastReceiptBinding(t *testing.T) {
	configurePaidGroupFastMode(t)
	socket := fastReceiptSocket(t, testReceiptReply, "")
	for _, name := range []string{
		"ordinary", "untrusted", "wrong account channel", "changed channel", "multi key",
		"wrong host", "host override", "redirect", "wrong outbound model", "mapped model",
		"wrong returned model", "missing marker", "spoofed protocol", "invalid id", "duplicate id",
		"no output", "business rejection",
	} {
		t.Run(name, func(t *testing.T) {
			info := newFastReceiptInfo(relayconstant.RelayModeResponses, false)
			model := info.OriginModelName
			switch name {
			case "ordinary":
				info.TokenFastMode = false
			case "untrusted":
				info.ChannelSetting.TrustSub2APIFastProtocol = false
			case "wrong account channel":
				info.ChannelId = 33
			case "multi key":
				info.ChannelIsMultiKey = true
			case "wrong host":
				info.ChannelBaseUrl = "http://other.invalid:8080"
			case "wrong outbound model":
				model = "gpt-6.2-sol"
			case "mapped model":
				info.IsModelMapped = true
			}
			req := fastReceiptRequest(t, info, "/v1/responses", model)
			if name == "host override" {
				req.Host = "other.invalid"
			}
			info.PrepareFastReceipt(req)
			if name == "redirect" {
				req.URL.Host = "other.invalid"
			}
			switch name {
			case "missing marker":
				captureFastReceiptResponse(info, req)
			case "spoofed protocol":
				h := make(http.Header)
				h.Set("X-Sub2API-Fast-Protocol", "codex-oauth-priority-v1")
				info.ObserveFastModeProtocol(h)
				info.CaptureFastReceipt(&http.Response{Request: req, StatusCode: http.StatusOK, Header: h})
			case "invalid id":
				captureFastReceiptResponse(info, req, "not-a-receipt")
			case "duplicate id":
				captureFastReceiptResponse(info, req, testReceiptID, testReceiptID)
			default:
				captureFastReceiptResponse(info, req, testReceiptID)
			}
			info.ObserveFastModeTier([]byte(testResponsesOK))
			output := 17
			switch name {
			case "changed channel":
				info.ChannelId = 34
			case "wrong returned model":
				info.ObserveResponseModel("gpt-6.2-sol")
			case "no output":
				output = 0
			case "business rejection":
				info.PerformanceBusinessRejection = true
			}
			info.resolveFastReceipt(output, socket)
			assert.False(t, info.VerifiedOAuthFast())
			assert.Equal(t, 1.0, info.FastModeBillingRatio())
			assert.Equal(t, 100.0, info.PriceData.ApplyOtherRatiosToFloat(100))
		})
	}
}

func TestFastReceiptRequiresCompletedDefault(t *testing.T) {
	configurePaidGroupFastMode(t)
	socket := fastReceiptSocket(t, testReceiptReply, "")
	const completed = `{"type":"response.completed","response":` + testResponsesOK + `}`
	for _, tc := range []struct {
		name, data   string
		chat, stream bool
	}{
		{"missing tier", `{"model":"gpt-6.1-sol","status":"completed"}`, false, false},
		{"explicit flex", `{"model":"gpt-6.1-sol","status":"completed","service_tier":"flex"}`, false, false},
		{"incomplete", `{"model":"gpt-6.1-sol","status":"incomplete","service_tier":"default"}`, false, false},
		{"failed", `{"model":"gpt-6.1-sol","status":"failed","service_tier":"default"}`, false, false},
		{"embedded error", `{"model":"gpt-6.1-sol","status":"completed","service_tier":"default","error":{"code":"failure"}}`, false, false},
		{"wrong response model", `{"model":"gpt-6.2-sol","status":"completed","service_tier":"default"}`, false, false},
		{"missing nested tier", `{"type":"response.completed","service_tier":"default","response":{"model":"gpt-6.1-sol","status":"completed"}}`, false, true},
		{"incomplete event", `{"type":"response.incomplete","response":` + testResponsesOK + `}`, false, true},
		{"failed event", `{"type":"response.failed","response":` + testResponsesOK + `}`, false, true},
		{"stream errors", completed, false, true},
		{"client gone", completed, false, true},
		{"unfinished chat", `{"model":"gpt-6.1-sol","service_tier":"default","choices":[]}`, true, false},
		{"filtered chat", `{"model":"gpt-6.1-sol","service_tier":"default","choices":[{"finish_reason":"content_filter"}]}`, true, false},
		{"chat missing terminal", testChatOK, true, true},
		{"chat failed", testChatOK, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mode, path := relayconstant.RelayModeResponses, "/v1/responses"
			if tc.chat {
				mode, path = relayconstant.RelayModeChatCompletions, "/v1/chat/completions"
			}
			info := newFastReceiptInfo(mode, tc.stream)
			req := fastReceiptRequest(t, info, path, info.OriginModelName)
			info.PrepareFastReceipt(req)
			captureFastReceiptResponse(info, req, testReceiptID)
			info.ObserveFastModeTier([]byte(tc.data))
			if tc.stream {
				end := StreamEndReasonDone
				if tc.name != "chat missing terminal" {
					info.StreamStatus.MarkCompleted()
				}
				switch tc.name {
				case "chat failed":
					info.StreamStatus.MarkFailed("failed", "", 500)
				case "stream errors":
					info.StreamStatus.RecordError("synthetic stream error")
				case "client gone":
					end = StreamEndReasonClientGone
				}
				info.StreamStatus.SetEndReason(end, nil)
			}
			info.resolveFastReceipt(17, socket)
			assert.False(t, info.VerifiedOAuthFast())
			assert.Equal(t, 100.0, info.PriceData.ApplyOtherRatiosToFloat(100))
		})
	}
}

func TestFastReceiptRetryReset(t *testing.T) {
	configurePaidGroupFastMode(t)
	const want = `{"id":"` + testReceiptID + `","model":"gpt-6.1-sol","channel":32,"output":17,"path":"/v1/responses","stream":false}`
	socket := fastReceiptSocket(t, testReceiptReply, want)
	info := newFastReceiptInfo(relayconstant.RelayModeResponses, false)
	req := fastReceiptRequest(t, info, "/v1/responses", info.OriginModelName)
	info.PrepareFastReceipt(req)
	captureFastReceiptResponse(info, req, testReceiptID)
	info.ObserveFastModeTier([]byte(testResponsesOK))
	info.resolveFastReceipt(17, socket)
	require.True(t, info.VerifiedOAuthFast())

	req = fastReceiptRequest(t, info, "/v1/responses", info.OriginModelName)
	assert.Empty(t, info.FastModeProtocol)
	assert.Empty(t, info.FastModeTier)
	assert.False(t, info.VerifiedOAuthFast())
	assert.Equal(t, 100.0, info.PriceData.ApplyOtherRatiosToFloat(100))
	info.PrepareFastReceipt(req)
	captureFastReceiptResponse(info, req)
	info.ObserveFastModeTier([]byte(testResponsesOK))
	info.resolveFastReceipt(17, socket)
	assert.False(t, info.VerifiedOAuthFast())
	assert.Equal(t, 100.0, info.PriceData.ApplyOtherRatiosToFloat(100))
}

func TestFastReceiptStreamChatAutoPrelude(t *testing.T) {
	configurePaidGroupFastMode(t)
	const intro = `{"object":"chat.completion.chunk","model":"gpt-6.1-sol","service_tier":"auto","choices":[{"index":0,"delta":{"role":"assistant"},"finish_reason":null}]}`
	const finish = `{"object":"chat.completion.chunk","model":"gpt-6.1-sol","service_tier":"default","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`
	const usage = `{"object":"chat.completion.chunk","model":"gpt-6.1-sol","service_tier":"default","choices":[],"usage":{"completion_tokens":17}}`
	for _, tc := range []struct {
		name    string
		prelude string
		accept  bool
	}{
		{"observed Sub2API stream", intro, true},
		{"explicit flex", strings.Replace(intro, `"auto"`, `"flex"`, 1), false},
		{"explicit standard", strings.Replace(intro, `"auto"`, `"standard"`, 1), false},
		{"wrong model", strings.Replace(intro, "gpt-6.1-sol", "gpt-6.3-astra", 1), false},
		{"auto terminal", strings.Replace(intro, `"finish_reason":null`, `"finish_reason":"stop"`, 1), false},
		{"auto error", strings.Replace(intro, `"choices"`, `"error":{"code":"failed"},"choices"`, 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const path = "/v1/chat/completions"
			want := ""
			if tc.accept {
				want = `{"id":"` + testReceiptID + `","model":"gpt-6.1-sol","channel":32,"output":17,"path":"/v1/chat/completions","stream":true}`
			}
			socket := fastReceiptSocket(t, testReceiptReply, want)
			info := newFastReceiptInfo(relayconstant.RelayModeChatCompletions, true)
			req := fastReceiptRequest(t, info, path, info.OriginModelName)
			info.PrepareFastReceipt(req)
			captureFastReceiptResponse(info, req, testReceiptID)
			for _, event := range []string{tc.prelude, intro, finish, usage} {
				info.ObserveFastModeTier([]byte(event))
			}
			info.StreamStatus.MarkCompleted()
			info.StreamStatus.SetEndReason(StreamEndReasonDone, nil)
			info.resolveFastReceipt(17, socket)
			require.Equal(t, "default", info.FastModeTier)
			require.Equal(t, tc.accept, info.VerifiedOAuthFast())
			require.Equal(t, map[bool]float64{true: 2, false: 1}[tc.accept], info.FastModeBillingRatio())
		})
	}
}
