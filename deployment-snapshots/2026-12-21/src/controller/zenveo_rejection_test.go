package controller

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudioZenveoReferenceRejection(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VIDEO_STUDIO_DATA_DIR", root)
	job := &model.StudioJob{ID: "fixture", Kind: "video"}
	dir := filepath.Join(root, job.ID)
	require.NoError(t, os.Mkdir(dir, 0700))
	const rejected = `{"code":"fail_to_fetch_task","message":"{\"error\":{\"code\":\"invalid_request\",\"message\":\"本站已不再接收请求内携带的参考文件（base64 或 multipart）。请先调用 POST /v1/videos/uploads 直传文件后用 file_id 提交，或改用公网 url，详见接口文档。 (request id: example)\"}}","data":null}`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "response.bin"), []byte(rejected), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "relay-status"), []byte("400"), 0600))
	for _, status := range []int{0, 400} {
		reason, found := studioCapturedResponseError(job, status)
		require.True(t, found)
		assert.Contains(t, reason, "参考文件")
		assert.NotContains(t, reason, "example")
	}
	reason, _ := studioCapturedResponseError(job, 503)
	assert.Empty(t, reason)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "response.bin"), []byte(`{"code":"fail_to_fetch_task","message":"{\"error\":{\"code\":\"invalid_request\",\"message\":\"unknown\"}}"}`), 0600))
	reason, _ = studioCapturedResponseError(job, 400)
	assert.Empty(t, reason)
}
