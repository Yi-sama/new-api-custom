package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type smsRoundTripper func(*http.Request) (*http.Response, error)

func (f smsRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAliyunSMSSendRequestsProviderGeneratedCode(t *testing.T) {
	client, err := NewAliyunSMS("test-id", "test-secret", "test-sign", "test-template")
	require.NoError(t, err)
	client.httpClient.Transport = smsRoundTripper(func(r *http.Request) (*http.Response, error) {
		require.NoError(t, r.ParseForm())
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Empty(t, r.URL.RawQuery)
		assert.Equal(t, "SendSmsVerifyCode", r.Form.Get("Action"))
		assert.Equal(t, "86", r.Form.Get("CountryCode"))
		assert.Equal(t, "challenge-1", r.Form.Get("OutId"))
		assert.Equal(t, "6", r.Form.Get("CodeLength"))
		assert.Equal(t, "false", r.Form.Get("ReturnVerifyCode"))
		assert.JSONEq(t, `{"code":"##code##","min":"5"}`, r.Form.Get("TemplateParam"))
		assert.NotEmpty(t, r.Form.Get("Signature"))
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"Success":true,"Code":"OK"}`))}, nil
	})
	require.NoError(t, client.Send(context.Background(), "13800000000", "challenge-1"))
}

func TestAliyunSMSVerifyRequiresPassForMatchingChallenge(t *testing.T) {
	for _, tc := range []struct {
		name, result, outID string
		ok                  bool
	}{
		{"pass", "PASS", "challenge-1", true},
		{"wrong code", "UNKNOWN", "challenge-1", false},
		{"different challenge", "PASS", "challenge-2", false},
		{"missing challenge", "PASS", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, err := NewAliyunSMS("test-id", "test-secret", "test-sign", "test-template")
			require.NoError(t, err)
			client.httpClient.Transport = smsRoundTripper(func(r *http.Request) (*http.Response, error) {
				require.NoError(t, r.ParseForm())
				assert.Equal(t, "CheckSmsVerifyCode", r.Form.Get("Action"))
				assert.Equal(t, "challenge-1", r.Form.Get("OutId"))
				assert.Empty(t, r.URL.RawQuery)
				body := `{"Success":true,"Code":"OK","Model":{"VerifyResult":"` + tc.result + `","OutId":"` + tc.outID + `"}}`
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			ok, err := client.Verify(context.Background(), "13800000000", "challenge-1", "123456")
			require.NoError(t, err)
			assert.Equal(t, tc.ok, ok)
		})
	}
}
