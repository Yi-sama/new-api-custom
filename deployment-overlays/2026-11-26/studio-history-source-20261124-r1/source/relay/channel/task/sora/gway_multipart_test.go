package sora

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type gwayTestTransport func(*http.Request) (*http.Response, error)

func (f gwayTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func mockGwayTransport(t *testing.T, handler gwayTestTransport) {
	t.Helper()
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	client := service.GetHttpClient()
	before := client.Transport
	client.Transport = handler
	t.Cleanup(func() { client.Transport = before })
}

func gwayMockResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func TestGwayMultipartJSONTransport(t *testing.T) {
	for _, tc := range []struct {
		name  string
		count int
		size  int
	}{{"text_only", 0, 0}, {"one_reference", 1, 32}, {"two_references", 2, 32}, {"original_upload_size", 1, 7623053}} {
		t.Run(tc.name, func(t *testing.T) {
			count := tc.count
			var payload bytes.Buffer
			writer := multipart.NewWriter(&payload)
			for key, value := range map[string]string{
				"model": "demo", "prompt": "test", "seconds": "10", "aspect_ratio": "16:9", "resolution": "720p",
			} {
				require.NoError(t, writer.WriteField(key, value))
			}
			for i := 0; i < count; i++ {
				part, err := writer.CreateFormFile("input_reference", fmt.Sprintf("%d.png", i))
				require.NoError(t, err)
				data := bytes.Repeat([]byte{byte('a' + i)}, tc.size)
				copy(data, []byte("\x89PNG\r\n\x1a\n"))
				_, err = part.Write(data)
				require.NoError(t, err)
			}
			require.NoError(t, writer.Close())
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/api/video-studio/jobs/videos", &payload)
			c.Request.Header.Set("Content-Type", writer.FormDataContentType())
			t.Cleanup(func() { common.CleanupBodyStorage(c) })
			c.Set(gwayBillingKey, gwayVideoBilling{Fields: map[string]any{
				"model": "demo", "prompt": "test", "duration": 10, "aspect_ratio": "16:9", "resolution": "720p", "watermark": false,
			}})
			uploads, videos := 0, 0
			mockGwayTransport(t, func(req *http.Request) (*http.Response, error) {
				assert.Equal(t, "www.gway.dev", req.URL.Host)
				assert.Equal(t, "Bearer test-key", req.Header.Get("Authorization"))
				switch req.URL.Path {
				case "/v1/media/upload":
					require.NoError(t, req.ParseMultipartForm(1<<20))
					defer req.MultipartForm.RemoveAll()
					assert.Equal(t, "image", req.FormValue("kind"))
					file, header, err := req.FormFile("file")
					require.NoError(t, err)
					data, err := io.ReadAll(file)
					require.NoError(t, err)
					require.NoError(t, file.Close())
					assert.Equal(t, fmt.Sprintf("%d.png", uploads), header.Filename)
					expected := bytes.Repeat([]byte{byte('a' + uploads)}, tc.size)
					copy(expected, []byte("\x89PNG\r\n\x1a\n"))
					assert.Equal(t, expected, data)
					assert.Equal(t, "image/png", header.Header.Get("Content-Type"))
					response := fmt.Sprintf(`{"success":true,"data":{"items":[{"url":"https://media.example/%d.png"}]}}`, uploads)
					uploads++
					return gwayMockResponse(http.StatusOK, response), nil
				case "/v1/videos":
					videos++
					assert.Equal(t, "application/json", req.Header.Get("Content-Type"))
					var sent map[string]any
					require.NoError(t, common.DecodeJson(req.Body, &sent))
					assert.Equal(t, "upstream-demo", sent["model"])
					assert.Equal(t, float64(10), sent["duration"])
					assert.Equal(t, "16:9", sent["aspect_ratio"])
					assert.Equal(t, "720p", sent["resolution"])
					assert.Equal(t, false, sent["watermark"])
					assert.NotContains(t, sent, "seconds")
					assert.NotContains(t, sent, "input_reference")
					if count == 0 {
						assert.NotContains(t, sent, "images")
					} else {
						var expected []any
						for i := 0; i < count; i++ {
							expected = append(expected, fmt.Sprintf("https://media.example/%d.png", i))
						}
						assert.Equal(t, expected, sent["images"])
					}
					return gwayMockResponse(http.StatusOK, `{"id":"mock-task"}`), nil
				default:
					t.Fatalf("Unexpected upstream request: %s", req.URL.Path)
					return nil, fmt.Errorf("unexpected request")
				}
			})
			info := &relaycommon.RelayInfo{
				ChannelMeta:   &relaycommon.ChannelMeta{ChannelBaseUrl: "https://www.gway.dev", UpstreamModelName: "upstream-demo", ApiKey: "test-key"},
				TaskRelayInfo: &relaycommon.TaskRelayInfo{},
			}
			a := &TaskAdaptor{}
			a.Init(info)
			body, err := a.BuildRequestBody(c, info)
			require.NoError(t, err)
			response, err := a.DoRequest(c, info, body)
			require.NoError(t, err)
			require.NoError(t, response.Body.Close())
			assert.Equal(t, count, uploads)
			assert.Equal(t, 1, videos)
			assert.Equal(t, writer.FormDataContentType(), c.GetHeader("Content-Type"))
		})
	}
}

func TestGwayJSONFrameReferencesPreserved(t *testing.T) {
	images := []any{
		map[string]any{"url": "https://media.example/first.png", "type": "first_frame", "name": "first"},
		map[string]any{"url": "https://media.example/end.png", "type": "end_frame", "name": "end"},
	}
	for _, multipartInput := range []bool{false, true} {
		t.Run(fmt.Sprintf("multipart_%t", multipartInput), func(t *testing.T) {
			fields := map[string]any{"model": "demo", "prompt": "test", "duration": 10, "ratio": "adaptive", "images": images, "watermark": false}
			payload, err := common.Marshal(fields)
			require.NoError(t, err)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", bytes.NewReader(payload))
			c.Request.Header.Set("Content-Type", "application/json")
			if multipartInput {
				var body bytes.Buffer
				writer := multipart.NewWriter(&body)
				imageJSON, err := common.Marshal(images)
				require.NoError(t, err)
				require.NoError(t, writer.WriteField("images", string(imageJSON)))
				require.NoError(t, writer.Close())
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", &body)
				c.Request.Header.Set("Content-Type", writer.FormDataContentType())
				fields["images"] = string(imageJSON)
			}
			c.Set(gwayBillingKey, gwayVideoBilling{Fields: fields})
			t.Cleanup(func() { common.CleanupBodyStorage(c) })
			mockGwayTransport(t, func(req *http.Request) (*http.Response, error) {
				t.Fatalf("URL references must not be uploaded again: %s", req.URL.Path)
				return nil, fmt.Errorf("unexpected upload")
			})
			a := &TaskAdaptor{}
			body, err := a.BuildRequestBody(c, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "upstream-demo"}})
			require.NoError(t, err)
			var sent map[string]any
			require.NoError(t, common.DecodeJson(body, &sent))
			assert.Equal(t, images, sent["images"])
			assert.Equal(t, "adaptive", sent["ratio"])
			assert.Equal(t, false, sent["watermark"])
		})
	}
}

func TestGwayUploadFailureStopsVideoSubmission(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"http_error", 503, `{"error":{"message":"unavailable"}}`},
		{"business_error", 200, `{"success":false,"data":{"items":[{"url":"https://media.example/x.png"}]}}`},
		{"missing_item", 200, `{"success":true,"data":{"items":[]}}`},
		{"invalid_url", 200, `{"success":true,"data":{"items":[{"url":"file:///tmp/reference.png"}]}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var payload bytes.Buffer
			writer := multipart.NewWriter(&payload)
			part, err := writer.CreateFormFile("input_reference", "reference.png")
			require.NoError(t, err)
			_, err = part.Write([]byte("\x89PNG\r\n\x1a\nreference"))
			require.NoError(t, err)
			require.NoError(t, writer.Close())
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", &payload)
			c.Request.Header.Set("Content-Type", writer.FormDataContentType())
			c.Set(gwayBillingKey, gwayVideoBilling{Fields: map[string]any{"model": "demo", "prompt": "test", "duration": 10}})
			t.Cleanup(func() { common.CleanupBodyStorage(c) })
			uploads := 0
			mockGwayTransport(t, func(req *http.Request) (*http.Response, error) {
				require.Equal(t, "/v1/media/upload", req.URL.Path)
				uploads++
				return gwayMockResponse(tc.status, tc.body), nil
			})
			a := &TaskAdaptor{baseURL: "https://www.gway.dev", apiKey: "test-key"}
			body, err := a.BuildRequestBody(c, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "demo"}})
			require.Error(t, err)
			assert.Nil(t, body)
			assert.Equal(t, 1, uploads)
		})
	}
}
