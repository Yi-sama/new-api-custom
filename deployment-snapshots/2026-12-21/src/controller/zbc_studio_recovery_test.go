package controller

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/dns/dnsmessage"
)

func setupZBCResult(t *testing.T, channelID int) (*gin.Engine, string, *model.Task, *model.StudioJob) {
	t.Helper()
	router, token, userID := setupStudioJobsTest(t)
	base := "https://openzbc.top"
	channel := &model.Channel{
		Id: channelID, Type: constant.ChannelTypeOpenAI, BaseURL: &base,
		Key: "fixture", Status: common.ChannelStatusEnabled, Name: "fixture-sora",
	}
	require.NoError(t, model.DB.Create(channel).Error)
	task := &model.Task{
		TaskID: "task-zbc", UserId: userID, ChannelId: channel.Id, Platform: service.TaskPlatformYisamaSora,
		Status: model.TaskStatusSuccess, PrivateData: model.TaskPrivateData{
			UpstreamTaskID: "upstream-zbc", ResultURL: "/v1/videos/task-zbc/content",
		},
	}
	require.NoError(t, model.DB.Create(task).Error)
	job := &model.StudioJob{
		ID: "studio_" + common.GetUUID(), UserID: userID, RequestID: common.GetUUID(),
		Kind: "video", TaskID: task.TaskID, RunnerTask: "old-run", Status: model.StudioJobSubmitted,
		Error: "video generated; result storage is pending",
	}
	require.NoError(t, model.DB.Create(job).Error)
	require.NoError(t, service.StoreStudioFile(job.ID, "request.bin", strings.NewReader("already submitted"), 0))
	// URL validation resolves both hosts before RoundTrip. Keep IP filtering enabled.
	fetch := system_setting.GetFetchSetting()
	previousFetch := *fetch
	*fetch = system_setting.FetchSetting{EnableSSRFProtection: true, ApplyIPFilterForDomain: true, AllowedPorts: []string{"443"}}
	previousResolver := net.DefaultResolver
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: studioR2FixtureDNS}
	previousWorker := system_setting.WorkerUrl
	system_setting.WorkerUrl = ""
	service.InitHttpClient()
	service.GetHttpClient().Transport = videoFixtureTransport(func(*http.Request) (*http.Response, error) {
		t.Error("unprotected HTTP client used for media download")
		return nil, fmt.Errorf("unexpected unprotected request")
	})
	t.Cleanup(func() {
		net.DefaultResolver = previousResolver
		system_setting.WorkerUrl = previousWorker
		*fetch = previousFetch
		service.InitHttpClient()
	})
	return router, token, task, job
}

type studioR2Route struct {
	name   string
	id     int
	base   string
	plugin bool
}

var (
	studioZBCRoute  = studioR2Route{"Y1-ZBC", 88, "https://openzbc.top", false}
	studioMuyuRoute = studioR2Route{"Y3-Muyu", 123, "https://www.muyu-aigc.cc.cd", true}
	studioR2Routes  = []studioR2Route{
		studioZBCRoute,
		{"Y2-Zenveo", 90, "https://zenveo.vip", false},
		studioMuyuRoute,
		{"Gway", 59, "https://cf.6606.ai", false},
		{"Gway-owner", 91, "https://cf.6606.ai", false},
	}
)

func (route studioR2Route) setup(t *testing.T) (*gin.Engine, string, *model.Task, *model.StudioJob) {
	t.Helper()
	router, token, task, job := setupZBCResult(t, route.id)
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", route.id).Update("base_url", route.base).Error)
	if route.plugin {
		task.Platform = "sora"
		task.PrivateData.Execution = &model.TaskExecutionSnapshot{
			TaskPlugin: &model.TaskPluginSnapshot{Key: "sora", Name: "Sora", Version: "1.1.0", APIVersion: 1},
		}
		require.NoError(t, model.DB.Save(task).Error)
	}
	return router, token, task, job
}

func signedR2Fixture(issued time.Time) string {
	stamp := issued.UTC().Format("20060102T150405Z")
	return "https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com/bucket/asset%20name.mp4" +
		"?X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Credential=fixture%2F" + stamp[:8] + "%2Fauto%2Fs3%2Faws4_request" +
		"&X-Amz-SignedHeaders=host&X-Amz-Signature=" + strings.Repeat("ab", 32) + "&X-Amz-Expires=600&X-Amz-Date=" + stamp
}

func TestVideoStudioSoraRecoversSignedR2Redirect(t *testing.T) {
	for _, route := range studioR2Routes {
		t.Run(route.name, func(t *testing.T) {
			router, token, task, job := route.setup(t)
			quota, err := model.GetUserQuota(task.UserId, false)
			require.NoError(t, err)
			signedURL := signedR2Fixture(time.Now())
			const media = "\x00\x00\x00\x18ftypmp42fixture-video"
			var calls atomic.Int32
			service.GetSSRFProtectedHTTPClient().Transport = videoFixtureTransport(func(r *http.Request) (*http.Response, error) {
				assert.Equal(t, http.MethodGet, r.Method)
				switch calls.Add(1) {
				case 1:
					assert.Equal(t, route.base+"/v1/videos/upstream-zbc/content", r.URL.String())
					assert.Equal(t, []string{"Bearer fixture"}, r.Header.Values("Authorization"))
					return &http.Response{Request: r, StatusCode: http.StatusTemporaryRedirect,
						Header: http.Header{"Location": {signedURL}}, Body: http.NoBody}, nil
				case 2:
					assert.Equal(t, signedURL, r.URL.String())
					assert.Empty(t, r.Header, "studio recovery must not send credentials or a referer to R2")
					return &http.Response{Request: r, StatusCode: http.StatusOK,
						Header: http.Header{"Content-Type": {"video/mp4"}}, Body: io.NopCloser(strings.NewReader(media))}, nil
				default:
					return nil, fmt.Errorf("unexpected extra media request: %s", r.URL.Path)
				}
			})
			for _, run := range []string{"recover-storage", "after-recovery"} {
				require.NoError(t, runVideoStudioJobs(t.Context(), run))
				persisted, err := model.FindStudioJob(task.UserId, job.ID)
				require.NoError(t, err)
				require.Equal(t, model.StudioJobSucceeded, persisted.Status, persisted.Error)
				assert.Empty(t, persisted.Error)
				saved, err := os.ReadFile(service.VideoStudioJobPath(job.ID, "video"))
				require.NoError(t, err)
				assert.Equal(t, []byte(media), saved)
				assert.Equal(t, int32(2), calls.Load(), run)
				remaining, err := model.GetUserQuota(task.UserId, false)
				require.NoError(t, err)
				assert.Equal(t, quota, remaining, run)
			}
			req := httptest.NewRequest(http.MethodGet, "/jobs/"+job.ID+"/result", nil)
			req.Header.Set("Authorization", "Bearer "+token)
			resp := httptest.NewRecorder()
			router.ServeHTTP(resp, req)
			require.Equal(t, http.StatusOK, resp.Code)
			assert.Equal(t, media, resp.Body.String())
			assert.Equal(t, "video/mp4", resp.Header().Get("Content-Type"))
			assert.Equal(t, int32(2), calls.Load(), "the result endpoint must serve the stored file")
		})
	}
}

func TestZBCResultRedirectBoundaries(t *testing.T) {
	now := time.Now()
	signed := signedR2Fixture(now)
	for _, tc := range []struct {
		name, location string
		wantCalls      int32
	}{
		{"other-channel", signed, 1},
		{"wrong-origin", signed, 1},
		{"wrong-path-prefix", signed, 1},
		{"expired", signedR2Fixture(now.Add(-time.Hour)), 1},
		{"unsigned", strings.SplitN(signed, "?", 2)[0], 1},
		{"duplicate-signature", signed + "&X-Amz-Signature=other", 1},
		{"lookalike", strings.Replace(signed, ".com/", ".com.example.org/", 1), 1},
		{"http", strings.Replace(signed, "https:", "http:", 1), 1},
		{"port", strings.Replace(signed, ".com/", ".com:8443/", 1), 1},
		{"userinfo", strings.Replace(signed, "://", "://fake@", 1), 1},
		{"fragment", signed + "#invalid", 1},
		{"private-address", "https://127.0.0.1/asset.mp4", 1},
		{"blocked-host", signed, 1},
		{"plugin-blocked-source", signed, 0},
		{"wrong-code", signed, 1},
		{"second-redirect", signed, 2},
		{"plugin-second-redirect", signed, 2},
		{"xml-error", signed, 2},
		{"html-error", signed, 2},
		{"empty", signed, 2},
		{"truncated", signed, 2},
		{"read-failure", signed, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			route := studioZBCRoute
			switch tc.name {
			case "other-channel":
				route.id = 89
			case "wrong-origin":
				route.base = "https://zenveo.vip"
			case "wrong-path-prefix":
				route.base += "/other"
			case "plugin-second-redirect", "plugin-blocked-source":
				route = studioMuyuRoute
			}
			_, _, task, job := route.setup(t)
			switch tc.name {
			case "blocked-host":
				system_setting.GetFetchSetting().DomainList = []string{"*.r2.cloudflarestorage.com"}
			case "plugin-blocked-source":
				system_setting.GetFetchSetting().DomainList = []string{"www.muyu-aigc.cc.cd"}
			}
			var calls atomic.Int32
			service.GetSSRFProtectedHTTPClient().Transport = videoFixtureTransport(func(r *http.Request) (*http.Response, error) {
				count := calls.Add(1)
				res := &http.Response{Request: r, StatusCode: http.StatusTemporaryRedirect, Header: http.Header{"Location": {tc.location}}, Body: http.NoBody}
				if count == 1 {
					assert.Equal(t, route.base+"/v1/videos/upstream-zbc/content", r.URL.String())
					assert.Equal(t, "Bearer fixture", r.Header.Get("Authorization"))
					if tc.name == "wrong-code" {
						res.StatusCode = http.StatusFound
					}
					return res, nil
				}
				assert.Empty(t, r.Header)
				if (tc.name == "second-redirect" || tc.name == "plugin-second-redirect") && count == 2 {
					return res, nil
				}
				res.StatusCode = http.StatusOK
				res.Header = http.Header{"Content-Type": {"video/mp4"}}
				res.Body = io.NopCloser(strings.NewReader("partial"))
				switch tc.name {
				case "xml-error":
					res.Header.Set("Content-Type", "application/xml")
					res.Body = io.NopCloser(strings.NewReader("<Error>AccessDenied</Error>"))
				case "html-error":
					res.Header.Set("Content-Type", "text/html; charset=utf-8")
					res.Body = io.NopCloser(strings.NewReader("<html>Access denied</html>"))
				case "empty":
					res.Body = http.NoBody
				case "truncated":
					res.ContentLength = 100
				case "read-failure":
					res.Body = io.NopCloser(io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(io.ErrUnexpectedEOF)))
				}
				return res, nil
			})
			err := syncStudioVideoResult(t.Context(), job, task)
			require.Error(t, err)
			assert.NotContains(t, err.Error(), "X-Amz-")
			assert.Equal(t, tc.wantCalls, calls.Load())
			assert.Equal(t, model.StudioJobSubmitted, job.Status)
			assert.NoFileExists(t, service.VideoStudioJobPath(job.ID, "video"))
		})
	}
}

func TestZBCResultRangeAndHead(t *testing.T) {
	for _, route := range studioR2Routes {
		t.Run(route.name, func(t *testing.T) {
			_, _, task, _ := route.setup(t)
			for _, method := range []string{http.MethodGet, http.MethodHead} {
				t.Run(method, func(t *testing.T) {
					signed := signedR2Fixture(time.Now())
					var calls atomic.Int32
					service.GetSSRFProtectedHTTPClient().Transport = videoFixtureTransport(func(r *http.Request) (*http.Response, error) {
						assert.Equal(t, method, r.Method)
						if calls.Add(1) == 1 {
							assert.Equal(t, route.base+"/v1/videos/upstream-zbc/content", r.URL.String())
							assert.Equal(t, []string{"Bearer fixture"}, r.Header.Values("Authorization"))
							for _, name := range []string{"Cookie", "Referer", "Proxy-Authorization", "X-Api-Key"} {
								assert.Empty(t, r.Header.Values(name), name)
							}
							return &http.Response{Request: r, StatusCode: http.StatusTemporaryRedirect, Header: http.Header{"Location": {signed}}, Body: http.NoBody}, nil
						}
						assert.Equal(t, signed, r.URL.String())
						assert.Equal(t, http.Header{"Range": {"bytes=0-3"}, "If-Range": {`"tag"`}}, r.Header)
						return &http.Response{Request: r, StatusCode: http.StatusPartialContent, Header: http.Header{"Content-Type": {"video/mp4"}, "Content-Range": {"bytes 0-3/20"}}, Body: io.NopCloser(strings.NewReader("data"))}, nil
					})
					rec := httptest.NewRecorder()
					c, _ := gin.CreateTestContext(rec)
					c.Set("id", task.UserId)
					c.Params = gin.Params{{Key: "task_id", Value: task.TaskID}}
					c.Request = httptest.NewRequest(method, "/v1/videos/"+task.TaskID+"/content", nil)
					c.Request.Header = http.Header{
						"Authorization": {"Bearer caller"}, "Cookie": {"session=fake"}, "Referer": {"https://caller.example.org/"},
						"Proxy-Authorization": {"Basic fake"}, "X-Api-Key": {"caller-key"}, "If-Range": {`"tag"`}, "Range": {"bytes=0-3"},
					}
					VideoProxy(c)
					assert.Equal(t, int32(2), calls.Load())
					assert.Equal(t, http.StatusPartialContent, rec.Code)
					assert.Equal(t, "bytes 0-3/20", rec.Header().Get("Content-Range"))
					if method == http.MethodHead {
						assert.Empty(t, rec.Body.String())
					} else {
						assert.Equal(t, "data", rec.Body.String())
					}
				})
			}
		})
	}
}

func TestVideoStudioImageResultRecovery(t *testing.T) {
	const png64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jfZkAAAAASUVORK5CYII="
	png, err := base64.StdEncoding.DecodeString(png64)
	require.NoError(t, err)
	for _, tc := range []struct {
		name             string
		assets, requests int
	}{
		{"url-307", 1, 2},
		{"oc-mj-307", 4, 8},
		{"base64-and-data-url", 2, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, task, job := setupZBCResult(t, 66)
			job.Kind = "image"
			var calls atomic.Int32
			service.GetSSRFProtectedHTTPClient().Transport = videoFixtureTransport(func(r *http.Request) (*http.Response, error) {
				n := int(calls.Add(1)) - 1
				assert.Equal(t, http.MethodGet, r.Method)
				assert.Empty(t, r.Header.Values("Authorization"))
				assert.Empty(t, r.Header.Values("Cookie"))
				target := fmt.Sprintf("https://cdn.example.org/%d.png", n/2)
				if n%2 == 0 {
					assert.Equal(t, fmt.Sprintf("https://images.example.org/content/%d", n/2), r.URL.String())
					return &http.Response{Request: r, StatusCode: http.StatusTemporaryRedirect,
						Header: http.Header{"Location": {target}}, Body: http.NoBody}, nil
				}
				assert.Equal(t, target, r.URL.String())
				return &http.Response{Request: r, StatusCode: http.StatusOK,
					Header: http.Header{"Content-Type": {"image/png"}}, Body: io.NopCloser(bytes.NewReader(png))}, nil
			})
			switch tc.name {
			case "oc-mj-307":
				task.Platform = constant.TaskPlatformOCMJ
				task.PrivateData = model.TaskPrivateData{UpstreamBaseURL: "https://images.example.org", UpstreamTaskID: "receipt", Key: "fixture"}
				images := make([]map[string]string, tc.assets)
				for i := range images {
					images[i] = map[string]string{"url": fmt.Sprintf("https://images.example.org/content/%d", i)}
				}
				task.SetData(map[string]any{"status": "SUCCESS", "task_id": "receipt", "result": map[string]any{"data": images}})
				require.NoError(t, model.DB.Save(task).Error)
				require.NoError(t, syncStudioMJResult(t.Context(), job))
				assert.Equal(t, model.StudioJobSucceeded, job.Status)
			case "base64-and-data-url":
				body := fmt.Sprintf(`{"data":[{"b64_json":"%s"},{"url":"data:image/png;base64,%s"}]}`, png64, png64)
				require.NoError(t, storeStudioImageResult(job, strings.NewReader(body)))
			case "url-307":
				require.NoError(t, storeStudioImageResult(job, strings.NewReader(`{"data":[{"url":"https://images.example.org/content/0"}]}`)))
			}
			assert.Equal(t, tc.requests, int(calls.Load()))
			result, err := os.ReadFile(service.VideoStudioJobPath(job.ID, "result.json"))
			require.NoError(t, err)
			var manifest struct {
				Data []struct {
					URL    string `json:"url"`
					Base64 string `json:"b64_json"`
				} `json:"data"`
			}
			require.NoError(t, common.Unmarshal(result, &manifest))
			require.Len(t, manifest.Data, tc.assets)
			for i, item := range manifest.Data {
				assert.Equal(t, fmt.Sprintf("%s/jobs/%s/assets/%d", videoStudioPrefix, job.ID, i), item.URL)
				assert.Empty(t, item.Base64)
				saved, err := os.ReadFile(service.VideoStudioJobPath(job.ID, fmt.Sprintf("image-%d", i)))
				require.NoError(t, err)
				assert.Equal(t, png, saved)
			}
		})
	}
}

func TestVideoStudioImageResultRejectsInvalidDownload(t *testing.T) {
	for _, tc := range []struct {
		name, contentType string
		body              io.Reader
		length            int64
	}{
		{"xml-error", "application/xml", strings.NewReader("<Error>AccessDenied</Error>"), -1},
		{"html-error", "text/html; charset=utf-8", strings.NewReader("<html>Access denied</html>"), -1},
		{"empty", "image/png", http.NoBody, -1},
		{"truncated", "image/png", strings.NewReader("\x89PNG\r\n\x1a\n"), 128},
		{"read-failure", "image/png", io.MultiReader(strings.NewReader("\x89PNG\r\n\x1a\n"), iotest.ErrReader(io.ErrUnexpectedEOF)), -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, _, job := setupZBCResult(t, 66)
			job.Kind = "image"
			var calls atomic.Int32
			service.GetSSRFProtectedHTTPClient().Transport = videoFixtureTransport(func(r *http.Request) (*http.Response, error) {
				calls.Add(1)
				return &http.Response{Request: r, StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {tc.contentType}},
					ContentLength: tc.length, Body: io.NopCloser(tc.body)}, nil
			})
			err := storeStudioImageResult(job, strings.NewReader(`{"data":[{"url":"https://images.example.org/content/0"}]}`))
			require.Error(t, err)
			assert.Equal(t, int32(1), calls.Load())
			assert.NoFileExists(t, service.VideoStudioJobPath(job.ID, "result.json"))
			assert.NoFileExists(t, service.VideoStudioJobPath(job.ID, "image-0"))
		})
	}
}

func TestStudioEmberMJResultOnlyRedirect(t *testing.T) {
	_, _, task, job := setupZBCResult(t, 63)
	const receipt = "8d837c16-8310-4cdd-831f-7b0d6794fb8b"
	const provider = "https://api.uuyue.top"
	job.Kind = "image"
	task.Platform = constant.TaskPlatformEmberMJ
	task.PrivateData = model.TaskPrivateData{Key: "fixture", UpstreamBaseURL: provider, UpstreamTaskID: receipt}
	var images []map[string]int
	for index := 1; index <= 4; index++ {
		images = append(images, map[string]int{"index": index})
	}
	task.SetData(map[string]any{"id": receipt, "status": "completed", "result": map[string]any{"data": images}})
	require.NoError(t, model.DB.Save(task).Error)
	signed := signedR2Fixture(time.Now())
	var calls atomic.Int32
	service.GetSSRFProtectedHTTPClient().Transport = videoFixtureTransport(func(req *http.Request) (*http.Response, error) {
		count := calls.Add(1)
		assert.Equal(t, http.MethodGet, req.Method)
		if count%2 == 1 {
			assert.Equal(t, "Bearer fixture", req.Header.Get("Authorization"))
			assert.Equal(t, fmt.Sprintf("%s/v1/mj/tasks/%s/images/%d", provider, receipt, (count+1)/2), req.URL.String())
			return &http.Response{Request: req, StatusCode: 307, Header: http.Header{"Location": {signed}}, Body: http.NoBody}, nil
		}
		assert.Empty(t, req.Header)
		assert.Equal(t, signed, req.URL.String())
		return &http.Response{Request: req, StatusCode: 200, Header: http.Header{"Content-Type": {"image/png"}},
			Body: io.NopCloser(strings.NewReader("\x89PNG\r\n\x1a\nfixture"))}, nil
	})
	require.NoError(t, syncStudioMJResult(t.Context(), job))
	require.Equal(t, model.StudioJobSucceeded, job.Status)
	require.NoError(t, syncStudioMJResult(t.Context(), job))
	require.Equal(t, int32(8), calls.Load())
	for i := range 4 {
		assert.FileExists(t, service.VideoStudioJobPath(job.ID, fmt.Sprintf("image-%d", i)))
	}
}

// net.Pipe uses DNS stream framing. Return one public A record and no AAAA records.
func studioR2FixtureDNS(context.Context, string, string) (net.Conn, error) {
	client, server := net.Pipe()
	go func() {
		defer server.Close()
		var size uint16
		if binary.Read(server, binary.BigEndian, &size) != nil {
			return
		}
		query := make([]byte, size)
		if _, err := io.ReadFull(server, query); err != nil {
			return
		}
		var msg dnsmessage.Message
		if msg.Unpack(query) != nil || len(msg.Questions) != 1 {
			return
		}
		msg.Response, msg.RecursionAvailable, msg.Additionals = true, true, nil
		if q := msg.Questions[0]; q.Type == dnsmessage.TypeA {
			msg.Answers = []dnsmessage.Resource{{
				Header: dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class, Type: q.Type},
				Body:   &dnsmessage.AResource{A: [4]byte{93, 184, 216, 34}},
			}}
		}
		reply, err := msg.Pack()
		if err == nil {
			_, _ = server.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(reply))), reply...))
		}
	}()
	return client, nil
}
