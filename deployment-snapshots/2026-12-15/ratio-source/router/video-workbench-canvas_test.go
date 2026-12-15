package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestVideoWorkbenchCanvasRoutesAreBridgeAuthenticatedAndKeepHistory(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("VIDEO_STUDIO_DIST_DIR", t.TempDir())
	router := gin.New()
	SetVideoStudioRouter(router)
	routes := map[string]bool{}
	for _, route := range router.Routes() {
		routes[route.Method+" "+route.Path] = true
	}
	for _, path := range []string{"/workbench/canvas", "/workbench/history", "/workbench/files/:key"} {
		for _, method := range []string{http.MethodGet, http.MethodPut} {
			assert.True(t, routes[method+" /api/video-studio"+path], "%s %s", method, path)
			requestPath := "/api/video-studio" + path
			if path == "/workbench/files/:key" {
				requestPath = "/api/video-studio/workbench/files/test-key"
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(method, requestPath, nil))
			assert.Equal(t, http.StatusUnauthorized, response.Code, "%s %s", method, path)
		}
	}
	// These routes remain registered; this test never calls a generation handler.
	for _, route := range []string{
		"POST /api/video-studio/jobs/images/generations",
		"POST /api/video-studio/jobs/images/edits",
		"POST /api/video-studio/jobs/videos",
		"GET /api/video-studio/jobs",
		"GET /api/video-studio/jobs/:id/result",
	} {
		assert.True(t, routes[route], route)
	}
}
