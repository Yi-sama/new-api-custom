package relay

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Only this transport can reach the synthetic downstream; even requests whose
// URL contains a production hostname are redirected to the loopback fixture.
type studioImageFixtureTransport struct {
	target *url.URL
}

func (s studioImageFixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	request := r.Clone(r.Context())
	request.URL.Scheme, request.URL.Host = s.target.Scheme, s.target.Host
	request.Host = s.target.Host
	return http.DefaultTransport.RoundTrip(request)
}

func TestStudioImageControlsOutbound(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service.InitHttpClient()
	client := service.GetHttpClient()
	transport := client.Transport
	t.Cleanup(func() { client.Transport = transport })
	settings := model_setting.GetGlobalSettings()
	passthrough := settings.PassThroughRequestEnabled
	settings.PassThroughRequestEnabled = false
	t.Cleanup(func() { settings.PassThroughRequestEnabled = passthrough })

	for _, tc := range []struct {
		name, model, base, mapping string
		channel                    int
		channelType                int
		studio, edits, reference   bool
		omitControls               bool
		ratio, resolution          bool
		override                   map[string]any
		invalidControl             string
		reject                     bool
	}{
		{name: "grok", model: "grok-imagine-image", channel: 85, studio: true, ratio: true, resolution: true},
		{name: "grok 2", model: "grok-imagine-image-2.0", channel: 85, studio: true, ratio: true, resolution: true},
		{name: "grok text alias", model: "grok-imagine-image-2.0-\u6587\u751f", channel: 85, studio: true, ratio: true, resolution: true},
		{name: "seedream", model: "seedream-5.0-pro", channel: 64, studio: true, resolution: true},
		{name: "gemini pro", model: "gemini-3-pro-image-preview", channel: 65, studio: true, resolution: true},
		{name: "gemini flash", model: "gemini-3.1-flash-image-preview", channel: 65, studio: true, resolution: true},
		{name: "seedream JSON reference generations", model: "seedream-5.0-pro", channel: 64, studio: true, reference: true, resolution: true},
		{name: "gemini JSON reference generations", model: "gemini-3.1-flash-image-preview", channel: 65, studio: true, reference: true, resolution: true},
		{name: "grok JSON edits", model: "grok-imagine-image", channel: 85, studio: true, edits: true, reference: true, ratio: true, resolution: true},
		{name: "absent controls stay absent", model: "grok-imagine-image", channel: 85, studio: true, omitControls: true},
		{name: "nested resolution rejected", model: "grok-imagine-image", channel: 85, studio: true, invalidControl: "resolution", reject: true},
		{name: "nested ratio rejected", model: "grok-imagine-image", channel: 85, studio: true, invalidControl: "aspect_ratio", reject: true},
		{name: "oversized outbound count rejected", model: "grok-imagine-image", channel: 85, studio: true, reject: true,
			override: map[string]any{"n": dto.MaxImageN + 1}},
		{name: "public grok", model: "grok-imagine-image", channel: 85},
		{name: "public seedream", model: "seedream-5.0-pro", channel: 64, reference: true},
		{name: "public gemini", model: "gemini-3-pro-image-preview", channel: 65, reference: true},
		{name: "wrong channel", model: "grok-imagine-image", channel: 64, studio: true},
		{name: "wrong channel type", model: "grok-imagine-image", channel: 85, channelType: constant.ChannelTypeXai, studio: true},
		{name: "other host", model: "grok-imagine-image", channel: 85, studio: true, base: "https://unrelated.invalid"},
		{name: "host suffix spoof", model: "gemini-3-pro-image-preview", channel: 65, studio: true, base: "https://api.osodm.com.unrelated.invalid"},
		{name: "unknown alias", model: "grok-imagine-image-extra", channel: 85, studio: true},
		{name: "seedream 5.5 excluded", model: "seedream-5.5", channel: 64, studio: true},
		{name: "seedream mapped to excluded version", model: "seedream-5.0-pro", channel: 64, studio: true,
			mapping: `{"seedream-5.0-pro":"seedream-5.5"}`},
		{name: "gpt unchanged", model: "gpt-image-1", channel: 85, studio: true},
		{name: "MDJ unchanged", model: "Midjourney v8.2", channel: 85, studio: true},
		{name: "mapped away", model: "grok-imagine-image", channel: 85, studio: true, mapping: `{"grok-imagine-image":"gpt-image-1"}`},
		{name: "confirmed alias mapping", model: "grok-imagine-image-2.0-\u6587\u751f", channel: 85, studio: true,
			mapping: `{"grok-imagine-image-2.0-\u6587\u751f":"grok-imagine-image-2.0"}`, ratio: true, resolution: true},
		{name: "unconfirmed mapped alias", model: "unknown-alias", channel: 85, studio: true, mapping: `{"unknown-alias":"grok-imagine-image"}`},
		{name: "override still wins", model: "grok-imagine-image", channel: 85, studio: true, ratio: true, resolution: true,
			override: map[string]any{"aspect_ratio": "4:3", "resolution": "1k", "prompt": "admin prompt"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			captured := make(chan []byte, 1)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				assert.Equal(t, "Bearer fixture-only", r.Header.Get("Authorization"))
				assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
				path := "/v1/images/generations"
				if tc.edits {
					path = "/v1/images/edits"
				}
				assert.Equal(t, path, r.URL.Path)
				captured <- body
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":{"message":"fixture capture only","type":"invalid_request_error"}}`)
			}))
			defer upstream.Close()
			target, err := url.Parse(upstream.URL)
			require.NoError(t, err)
			client.Transport = studioImageFixtureTransport{target: target}
			fields := map[string]interface{}{
				"model": tc.model, "prompt": "offline fixture", "n": 1, "size": "1536x864",
				"aspect_ratio": "16:9", "resolution": "2k", "unrelated_native": "never forward",
				"passthrough": true, "studio_job_id": "client-spoof",
				"metadata": map[string]interface{}{"resolution": "4k"},
			}
			if tc.reference {
				fields["image"] = "data:image/png;base64,ZmFrZQ=="
				fields["images"] = []string{"data:image/png;base64,ZmFrZQ=="}
			}
			if tc.omitControls {
				delete(fields, "aspect_ratio")
				delete(fields, "resolution")
			}
			if tc.invalidControl != "" {
				fields[tc.invalidControl] = map[string]any{"private": "never forward"}
			}
			body, err := common.Marshal(fields)
			require.NoError(t, err)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			path, mode := "/v1/images/generations", relayconstant.RelayModeImagesGenerations
			if tc.edits {
				path, mode = "/v1/images/edits", relayconstant.RelayModeImagesEdits
			}
			c.Request = httptest.NewRequest(http.MethodPost, path+"?studio_job_id=client-spoof", bytes.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Request.Header.Set("X-Studio-Job-ID", "client-spoof")
			base := tc.base
			if base == "" {
				base = "https://api.osodm.com"
			}
			channelType := tc.channelType
			if channelType == 0 {
				channelType = constant.ChannelTypeOpenAI
			}
			common.SetContextKey(c, constant.ContextKeyChannelType, channelType)
			common.SetContextKey(c, constant.ContextKeyChannelId, tc.channel)
			common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, base)
			common.SetContextKey(c, constant.ContextKeyChannelKey, "fixture-only")
			common.SetContextKey(c, constant.ContextKeyOriginalModel, tc.model)
			if tc.studio {
				common.SetContextKey(c, constant.ContextKeyStudioJobID, "studio_internal_fixture")
			}
			if tc.override != nil {
				common.SetContextKey(c, constant.ContextKeyChannelParamOverride, tc.override)
			}
			c.Set("model_mapping", tc.mapping)
			t.Cleanup(func() { common.CleanupBodyStorage(c) })
			request, err := helper.GetAndValidOpenAIImageRequest(c, mode)
			require.NoError(t, err)
			info := &relaycommon.RelayInfo{Request: request, OriginModelName: tc.model, RelayMode: mode, RequestURLPath: path}
			apiErr := ImageHelper(c, info)
			require.NotNil(t, apiErr, "downstream intentionally returns 400 to avoid settlement")
			if tc.reject {
				assert.Equal(t, http.StatusBadRequest, apiErr.StatusCode)
				assert.Equal(t, types.ErrorCodeInvalidRequest, apiErr.GetErrorCode())
				assert.True(t, types.IsSkipRetryError(apiErr))
				assert.NotContains(t, apiErr.Error(), "never forward")
				assert.Empty(t, captured, "invalid controls and counts must fail before submission")
				return
			}
			select {
			case outbound := <-captured:
				var got map[string]interface{}
				require.NoError(t, common.Unmarshal(outbound, &got))
				_, ratio := got["aspect_ratio"]
				_, resolution := got["resolution"]
				assert.Equal(t, tc.ratio, ratio, "aspect_ratio must be scoped")
				assert.Equal(t, tc.resolution, resolution, "resolution must be scoped")
				if tc.ratio && tc.override == nil {
					assert.Equal(t, fields["aspect_ratio"], got["aspect_ratio"])
				}
				if tc.resolution && tc.override == nil {
					assert.Equal(t, fields["resolution"], got["resolution"])
				}
				if channelType == constant.ChannelTypeOpenAI {
					assert.Equal(t, "1536x864", got["size"])
				} else {
					assert.NotContains(t, got, "size", "native xAI keeps its existing DTO")
				}
				assert.Equal(t, float64(1), got["n"])
				if tc.name == "confirmed alias mapping" {
					assert.Equal(t, "grok-imagine-image-2.0", got["model"])
				}
				for _, key := range []string{"unrelated_native", "passthrough", "studio_job_id", "metadata"} {
					assert.NotContains(t, got, key)
				}
				if tc.reference {
					assert.Equal(t, fields["image"], got["image"])
					assert.Equal(t, []interface{}{"data:image/png;base64,ZmFrZQ=="}, got["images"])
				}
				if tc.override != nil {
					assert.Equal(t, "4:3", got["aspect_ratio"])
					assert.Equal(t, "1k", got["resolution"])
					assert.Equal(t, "admin prompt", got["prompt"])
				}
				if !tc.omitControls {
					assert.Contains(t, request.Extra, "resolution", "do not mutate the validated request")
				}
			default:
				t.Fatalf("no downstream capture: %v", apiErr)
			}
		})
	}
}

func TestStudioImageControlsMultipartExistingBehavior(t *testing.T) {
	service.InitHttpClient()
	for _, tc := range []struct {
		name, fileField string
		studio          bool
	}{
		{"public", "image", false},
		{"studio", "image", true},
		{"canvas", "input_reference", true},
		{"public canvas field rejected", "input_reference", false},
	} {
		for _, modelName := range []string{"grok-imagine-image", "gpt-image-1"} {
			t.Run(modelName+"/"+tc.name, func(t *testing.T) {
				var body bytes.Buffer
				writer := multipart.NewWriter(&body)
				for key, value := range map[string]string{
					"model": modelName, "prompt": "edit reference", "size": "1536x864",
					"aspect_ratio": "16:9", "resolution": "2k", "unrelated_native": "legacy form value",
				} {
					require.NoError(t, writer.WriteField(key, value))
				}
				part, err := writer.CreateFormFile(tc.fileField, "reference.png")
				require.NoError(t, err)
				_, err = io.WriteString(part, "synthetic reference bytes")
				require.NoError(t, err)
				require.NoError(t, writer.Close())
				captured := make(chan string, 1)
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					data, err := io.ReadAll(r.Body)
					assert.NoError(t, err)
					captured <- string(data)
					r.Body = io.NopCloser(bytes.NewReader(data))
					assert.NoError(t, r.ParseMultipartForm(1024*1024))
					assert.Equal(t, "16:9", r.FormValue("aspect_ratio"))
					assert.Equal(t, "2k", r.FormValue("resolution"))
					assert.Equal(t, "legacy form value", r.FormValue("unrelated_native"))
					assert.Equal(t, modelName, r.FormValue("model"))
					image, header, err := r.FormFile("image")
					if assert.NoError(t, err) {
						assert.Equal(t, "reference.png", header.Filename)
						data, err := io.ReadAll(image)
						assert.NoError(t, err)
						assert.Equal(t, "synthetic reference bytes", string(data))
						_ = image.Close()
					}
					if r.MultipartForm != nil {
						_ = r.MultipartForm.RemoveAll()
					}
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusBadRequest)
					_, _ = io.WriteString(w, `{"error":{"message":"fixture capture only"}}`)
				}))
				defer upstream.Close()
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				path := "/v1/images/edits"
				c.Request = httptest.NewRequest(http.MethodPost, path, &body)
				c.Request.Header.Set("Content-Type", writer.FormDataContentType())
				common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
				common.SetContextKey(c, constant.ContextKeyChannelId, 85)
				common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
				common.SetContextKey(c, constant.ContextKeyOriginalModel, modelName)
				if tc.studio {
					common.SetContextKey(c, constant.ContextKeyStudioJobID, "studio_internal_fixture")
				}
				t.Cleanup(func() {
					common.CleanupBodyStorage(c)
					if c.Request.MultipartForm != nil {
						_ = c.Request.MultipartForm.RemoveAll()
					}
				})
				request, err := helper.GetAndValidOpenAIImageRequest(c, relayconstant.RelayModeImagesEdits)
				require.NoError(t, err)
				info := &relaycommon.RelayInfo{Request: request, OriginModelName: modelName,
					RelayMode: relayconstant.RelayModeImagesEdits, RequestURLPath: path}
				apiErr := ImageHelper(c, info)
				require.NotNil(t, apiErr)
				if !tc.studio && tc.fileField == "input_reference" {
					assert.ErrorContains(t, apiErr, "image is required")
					assert.Empty(t, captured)
					return
				}
				select {
				case outbound := <-captured:
					assert.NotEmpty(t, outbound)
				default:
					t.Fatal("no multipart downstream capture")
				}
			})
		}
	}
}
