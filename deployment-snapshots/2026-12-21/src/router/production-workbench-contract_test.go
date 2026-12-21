package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProductionWorkbenchContractsKeepBridgeAuthentication(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("VIDEO_STUDIO_DIST_DIR", t.TempDir())
	engine := gin.New()
	SetVideoStudioRouter(engine)
	registered := map[string]bool{}
	for _, route := range engine.Routes() {
		registered[route.Method+" "+route.Path] = true
	}
	for _, contract := range []string{
		"GET /context",
		"GET /catalog",
		"GET /v1/models",
		"GET /workbench/history",
		"PUT /workbench/history",
		"GET /workbench/canvas",
		"PUT /workbench/canvas",
		"GET /workbench/files/:key",
		"PUT /workbench/files/:key",
		"GET /jobs",
		"GET /jobs/:id",
		"GET /jobs/:id/result",
		"GET /jobs/:id/assets/:asset",
		"POST /jobs/images/generations",
		"POST /jobs/images/edits",
		"POST /jobs/videos",
		"POST /v1/chat/completions",
		"POST /v1/responses",
		"POST /v1/images/generations",
		"POST /v1/images/edits",
		"POST /v1/audio/speech",
		"POST /v1/videos",
		"GET /v1/videos/:task_id",
		"GET /v1/videos/:task_id/content",
		"GET /storage/workspace",
		"PUT /storage/workspace",
		"GET /storage/files/:key",
		"PUT /storage/files/:key",
	} {
		t.Run(contract, func(t *testing.T) {
			method, path, found := strings.Cut(contract, " ")
			require.True(t, found)
			path = "/api/video-studio" + path
			require.True(t, registered[method+" "+path], contract)
			path = strings.NewReplacer(":key", "test-key", ":id", "test-job",
				":asset", "0", ":task_id", "test-task").Replace(path)
			for _, token := range []string{"", "Bearer invalid-fixture"} {
				request := httptest.NewRequest(method, path, nil)
				request.Header.Set("Authorization", token)
				response := httptest.NewRecorder()
				engine.ServeHTTP(response, request)
				assert.Equal(t, http.StatusUnauthorized, response.Code, contract)
			}
		})
	}
}
