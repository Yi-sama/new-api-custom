package common

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRelayTransportTracePreservesHTTPSAndConnectionReuse(t *testing.T) {
	const prompt = "synthetic-private-prompt"
	const answer = "synthetic-private-answer"
	received := make(chan string, 2)
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		received <- string(body)
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, answer)
	}))
	defer upstream.Close()
	client := upstream.Client()

	for i := 0; i < 2; i++ {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(prompt))
		trace := NewRelayTrace(c)
		attempt := trace.BeginAttempt(54)
		req, err := http.NewRequest(http.MethodPost, upstream.URL+"/private-path?secret=value", strings.NewReader(prompt))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer synthetic-private-key")
		originalHookCalled := make(chan struct{}, 1)
		req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
			WroteHeaders: func() { originalHookCalled <- struct{}{} },
		}))
		req = req.WithContext(httptrace.WithClientTrace(req.Context(), attempt.HTTPClientTrace()))

		resp, err := client.Do(req)
		require.NoError(t, err)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		assert.Equal(t, http.StatusAccepted, resp.StatusCode)
		assert.Equal(t, answer, string(body))
		assert.Equal(t, prompt, <-received)
		select {
		case <-originalHookCalled:
		default:
			t.Fatal("existing HTTP trace hook was lost")
		}

		snapshot := attempt.Snapshot()
		for _, phase := range []string{
			"connection_wait_start_ms", "connection_ready_ms",
			"request_headers_written_ms", "request_written_ms", "first_response_byte_ms",
		} {
			assert.Contains(t, snapshot, phase)
		}
		assert.Equal(t, int64(1), snapshot["http_write_count"])
		assert.Equal(t, i > 0, snapshot["connection_reused"])
		if i == 0 {
			assert.Equal(t, int64(1), snapshot["tcp_connect_count"])
			for _, phase := range []string{"tcp_connect_start_ms", "tcp_connect_done_ms", "tls_start_ms", "tls_done_ms"} {
				assert.Contains(t, snapshot, phase)
			}
		} else {
			assert.NotContains(t, snapshot, "tcp_connect_start_ms")
			assert.NotContains(t, snapshot, "tls_start_ms")
		}
		data, err := Marshal(trace.Snapshot())
		require.NoError(t, err)
		for _, private := range []string{prompt, answer, "synthetic-private-key", "private-path", "secret=value"} {
			assert.NotContains(t, string(data), private)
		}
		assert.Equal(t, int64(len(prompt)), trace.Snapshot()["ingress_content_length"])
	}
}
