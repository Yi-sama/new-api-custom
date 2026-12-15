package service

import (
	"encoding/base64"
	"io"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudioResponseEncodedMediaBudget(t *testing.T) {
	previous := constant.MaxFileDownloadMB
	constant.MaxFileDownloadMB = 1
	t.Cleanup(func() { constant.MaxFileDownloadMB = previous })
	image := strings.Repeat("a", 1024*1024)
	payload := `{"data":[{"b64_json":"` + base64.StdEncoding.EncodeToString([]byte(image)) + `"}]}`
	body := LimitStudioResponse(io.NopCloser(strings.NewReader(payload)), true)
	defer body.Close()
	actual, err := io.ReadAll(body)
	require.NoError(t, err)
	assert.Equal(t, payload, string(actual), "A valid media file must fit after Base64 encoding")
	for _, image := range []bool{false, true} {
		body := LimitStudioResponse(io.NopCloser(strings.NewReader(strings.Repeat("x", int(StudioRelayResponseLimit(image))+1))), image)
		_, err := io.Copy(io.Discard, body)
		require.ErrorContains(t, err, "upstream response body exceeds studio limit")
		assert.NotContains(t, err.Error(), "request body")
		require.NoError(t, body.Close())
	}
}
