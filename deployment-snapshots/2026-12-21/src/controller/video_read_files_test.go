package controller

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func videoReadTestUpload(t *testing.T, purpose string, fileFirst bool) *http.Request {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if !fileFirst {
		require.NoError(t, form.WriteField("purpose", purpose))
	}
	part, err := form.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="file"; filename="clip.mp4"`},
		"Content-Type":        {"video/mp4"},
		"X-Client-Secret":     {"private"},
	})
	require.NoError(t, err)
	_, err = io.WriteString(part, "clip\x00data")
	require.NoError(t, err)
	if fileFirst {
		require.NoError(t, form.WriteField("purpose", purpose))
	}
	require.NoError(t, form.Close())
	req := httptest.NewRequest(http.MethodPost, "/v1/files?client=private", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	if fileFirst {
		req.ContentLength = -1
		req.TransferEncoding = []string{"chunked"}
	}
	return req
}

func videoReadTestRelay(req *http.Request, baseURL string, token, channelType int) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = req
	if req.Method == http.MethodDelete {
		c.Params = gin.Params{{Key: "id", Value: strings.TrimPrefix(req.URL.Path, "/v1/files/")}}
	}
	req.Header.Set("Authorization", "Bearer private")
	req.Header.Set("Cookie", "session=private")
	req.Header.Set("X-Forwarded-For", "192.0.2.10")
	req.Header.Set("OpenAI-Organization", "private")
	req.Header.Set("X-Api-Key", "private")
	common.SetContextKey(c, constant.ContextKeyUserId, 125)
	common.SetContextKey(c, constant.ContextKeyTokenId, token)
	common.SetContextKey(c, constant.ContextKeyChannelType, channelType)
	common.SetContextKey(c, constant.ContextKeyChannelId, 75)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, baseURL)
	common.SetContextKey(c, constant.ContextKeyChannelKey, "channel-secret")
	RelayVideoReadFile(c)
	return w
}

func TestRelayVideoReadFileOwnershipAndDeletion(t *testing.T) {
	var deletes atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer channel-secret", r.Header.Get("Authorization"))
		assert.Empty(t, r.URL.RawQuery)
		for _, name := range []string{"Cookie", "X-Forwarded-For", "OpenAI-Organization", "X-Api-Key"} {
			assert.Empty(t, r.Header.Get(name), name)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Set-Cookie", "secret=private")
		if r.Method == http.MethodDelete {
			assert.Equal(t, "/proxy/v1/files/file-real-123", r.URL.Path)
			if deletes.Add(1) == 1 {
				_, _ = io.WriteString(w, `{"id":"file-real-123","deleted":false}`)
				return
			}
			_, _ = io.WriteString(w, `{"id":"file-real-123","deleted":true,"debug":"private"}`)
			return
		}
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/proxy/v1/files", r.URL.Path)
		form, err := r.MultipartReader()
		if !assert.NoError(t, err) {
			return
		}
		fields := map[string]string{}
		for {
			part, err := form.NextPart()
			if err == io.EOF {
				break
			}
			if !assert.NoError(t, err) {
				return
			}
			data, err := io.ReadAll(part)
			if !assert.NoError(t, err) {
				return
			}
			assert.Empty(t, part.Header.Get("X-Client-Secret"))
			if part.FormName() == "file" {
				assert.Equal(t, "clip.mp4", part.FileName())
				assert.Equal(t, "video/mp4", part.Header.Get("Content-Type"))
			}
			fields[part.FormName()] = string(data)
		}
		assert.Equal(t, map[string]string{"file": "clip\x00data", "purpose": "user_data"}, fields)
		_, _ = io.WriteString(w, `{"object":"file","id":"file-real-123","created_at":42,"debug":"private"}`)
	}))
	defer upstream.Close()
	base := upstream.URL + "/proxy/"
	w := videoReadTestRelay(videoReadTestUpload(t, "user_data", true), base, 11, constant.ChannelTypeSub2API)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Empty(t, w.Header().Get("Set-Cookie"))
	assert.NotContains(t, w.Body.String(), "file-real-123")
	assert.NotContains(t, w.Body.String(), "private")
	var upload struct {
		ID       string `json:"id"`
		Bytes    int    `json:"bytes"`
		Filename string `json:"filename"`
		Purpose  string `json:"purpose"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &upload))
	require.NotEmpty(t, upload.ID)
	assert.Equal(t, "clip.mp4", upload.Filename)
	assert.Equal(t, len("clip\x00data"), upload.Bytes)
	assert.Equal(t, "user_data", upload.Purpose)
	remove := func(token int, id string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodDelete, "/v1/files/"+id+"?client=private", nil)
		return videoReadTestRelay(req, base, token, constant.ChannelTypeSub2API)
	}
	assert.Equal(t, http.StatusNotFound, remove(12, upload.ID).Code)
	assert.Equal(t, http.StatusNotFound, remove(11, "file-real-123").Code)
	assert.Zero(t, deletes.Load())
	assert.Equal(t, http.StatusBadGateway, remove(11, upload.ID).Code)
	w = remove(11, upload.ID)
	require.Equal(t, http.StatusOK, w.Code)
	var deleted map[string]any
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &deleted))
	assert.Equal(t, map[string]any{"id": upload.ID, "deleted": true, "object": "file"}, deleted)
	assert.Equal(t, http.StatusNotFound, remove(11, upload.ID).Code)
	assert.Equal(t, int32(2), deletes.Load())
}

func TestRelayVideoReadFileSanitizesFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   int
	}{
		{"provider error", http.StatusBadRequest, `{"error":{"message":"private channel-secret"}}`, http.StatusBadRequest},
		{"redirect", http.StatusFound, "private", http.StatusBadGateway},
		{"malformed", http.StatusOK, `private`, http.StatusBadGateway},
		{"oversized", http.StatusOK, `{"id":"file-123","debug":"private` + strings.Repeat("a", 64<<10) + `"}`, http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				_, _ = io.Copy(io.Discard, r.Body)
				if r.URL.Path == "/private" {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				w.Header().Set("Location", "/private")
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer upstream.Close()
			w := videoReadTestRelay(videoReadTestUpload(t, "user_data", false), upstream.URL, 11, constant.ChannelTypeSub2API)
			assert.Equal(t, tc.want, w.Code)
			assert.Equal(t, int32(1), hits.Load())
			assert.Empty(t, w.Header().Get("Location"))
			assert.NotContains(t, w.Body.String(), "private")
			assert.NotContains(t, w.Body.String(), "channel-secret")
			assert.NotContains(t, w.Body.String(), upstream.URL)
		})
	}
}

func TestRelayVideoReadFileInputGuards(t *testing.T) {
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer upstream.Close()
	w := videoReadTestRelay(videoReadTestUpload(t, "user_data", false), upstream.URL, 11, constant.ChannelTypeOpenAI)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	w = videoReadTestRelay(videoReadTestUpload(t, "fine-tune", false), upstream.URL, 11, constant.ChannelTypeSub2API)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	req := videoReadTestUpload(t, "user_data", false)
	req.ContentLength = (32 << 20) + (64 << 10) + 1
	w = videoReadTestRelay(req, upstream.URL, 11, constant.ChannelTypeSub2API)
	assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
	assert.Zero(t, hits.Load())

	// An unknown length and a valid closing boundary must not bypass the total body limit.
	req = videoReadTestUpload(t, "user_data", true)
	req.Body = io.NopCloser(io.MultiReader(req.Body, bytes.NewReader(make([]byte, (32<<20)+(64<<10)))))
	w = videoReadTestRelay(req, upstream.URL, 11, constant.ChannelTypeSub2API)
	assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
}
