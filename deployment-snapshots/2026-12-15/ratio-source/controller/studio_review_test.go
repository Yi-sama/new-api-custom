package controller

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudioVideoReferenceReceipt(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VIDEO_STUDIO_DATA_DIR", root)
	job := &model.StudioJob{ID: "test", Kind: "video"}
	dir := filepath.Join(root, job.ID)
	require.NoError(t, os.Mkdir(dir, 0700))
	const receipt = `{"code":"fail_to_fetch_task","message":"{\"error\":{\"code\":\"\",\"message\":\"This model requires referencing uploaded images in prompt using @image1 (request id: redacted)\",\"type\":\"new_api_error\"}}","data":null}`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "response.bin"), []byte(receipt), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "relay-status"), []byte("400"), 0600))
	for _, status := range []int{0, 400, 503, 200} {
		reason, _ := studioCapturedResponseError(job, status)
		if status == 0 || status == 400 {
			assert.Contains(t, reason, "@image1")
			assert.NotContains(t, reason, "redacted")
		} else {
			assert.Empty(t, reason)
		}
	}
	const flat = `{"code":"fail_to_fetch_task","message":"{\"code\":\"\",\"message\":\"unsupported resolution \\\"720p\\\"\",\"data\":null}","data":null}`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "response.bin"), []byte(flat), 0600))
	reason, _ := studioCapturedResponseError(job, 0)
	assert.Contains(t, reason, "720p")
	reason, _ = studioCapturedResponseError(job, 503)
	assert.Empty(t, reason)
}

func TestStudioReviewPreservesCause(t *testing.T) {
	var choice studioTranslationChoice
	choice.FinishReason = "stop"
	choice.Message.Content = `{"category":"content_policy","message_zh":"内容未通过审核。","message_en":"Content moderation declined this request."}`
	input := studioErrorReviewInput{Error: "HTTP 403: content_policy_violation", Status: "failed"}
	assert.Equal(t, "content_policy", studioParseErrorReview(input, choice).Category)
	input = studioErrorReviewInput{Error: "upstream submission could not be confirmed; do not automatically resubmit", Status: "uncertain"}
	for _, content := range []string{"bad", `{"category":"site","message_zh":"生成失败，请联系站长后重试。","message_en":"Please contact the administrator and retry."}`} {
		choice.Message.Content = content
		result := studioParseErrorReview(input, choice)
		assert.Equal(t, "fallback", result.Source)
		assert.Contains(t, result.MessageZH, "请勿重复提交")
		assert.NotContains(t, result.MessageZH, "联系站长")
	}
}
