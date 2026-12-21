package router

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
)

const videoStudioUnavailable = "video studio is not configured"

func SetVideoStudioRouter(router *gin.Engine) {
	router.GET("/video-canvas", func(c *gin.Context) {
		c.Redirect(http.StatusTemporaryRedirect, "/video-canvas/")
	})
	router.GET("/video-canvas/*path", serveVideoStudioStatic)

	studio := router.Group("/api/video-studio")
	studio.Use(middleware.RouteTag("api"))
	studio.POST("/session", middleware.UserAuth(), middleware.DisableCache(), controller.CreateVideoStudioSession)
	studio.Use(controller.VideoStudioBridgeAuth())
	studio.GET("/context", middleware.DisableCache(), controller.GetVideoStudioContext)
	studio.GET("/catalog", middleware.DisableCache(), controller.GetVideoStudioCatalog)
	studio.POST("/prompt-translation", middleware.DisableCache(), middleware.SystemPerformanceCheck(),
		controller.VideoStudioPromptTranslationRateGroup(), middleware.ModelRequestRateLimit(), controller.VideoStudioPromptTranslation)
	studio.POST("/error-review", middleware.DisableCache(), middleware.SystemPerformanceCheck(),
		controller.VideoStudioPromptTranslationRateGroup(), middleware.ModelRequestRateLimit(), controller.VideoStudioErrorReview)
	studio.GET("/workbench/history", middleware.DisableCache(), controller.GetVideoWorkbenchHistory)
	studio.PUT("/workbench/history", middleware.DisableCache(), controller.PutVideoWorkbenchHistory)
	studio.GET("/workbench/canvas", middleware.DisableCache(), controller.GetVideoWorkbenchCanvas)
	studio.PUT("/workbench/canvas", middleware.DisableCache(), controller.PutVideoWorkbenchCanvas)
	studio.GET("/workbench/files/:key", middleware.DisableCache(), controller.GetVideoStudioWorkspaceFile)
	studio.PUT("/workbench/files/:key", middleware.DisableCache(), controller.PutVideoStudioWorkspaceFile)
	studio.GET("/v1/models", middleware.DisableCache(), controller.VideoStudioGroupAuthorization(), controller.GetVideoStudioModels)
	studio.GET("/jobs", middleware.DisableCache(), controller.ListVideoStudioJobs)
	studio.GET("/jobs/:id", middleware.DisableCache(), controller.GetVideoStudioJob)
	studio.GET("/jobs/:id/result", middleware.DisableCache(), controller.GetVideoStudioJobResult)
	studio.GET("/jobs/:id/assets/:asset", middleware.DisableCache(), controller.GetVideoStudioJobResult)
	storage := studio.Group("/storage")
	storage.Use(middleware.DisableCache())
	storage.GET("/workspace", controller.GetVideoStudioWorkspace)
	storage.PUT("/workspace", controller.PutVideoStudioWorkspace)
	storage.GET("/files/:key", controller.GetVideoStudioWorkspaceFile)
	storage.PUT("/files/:key", controller.PutVideoStudioWorkspaceFile)

	jobs := studio.Group("/jobs")
	jobs.Use(middleware.RouteTag("relay"), middleware.SystemPerformanceCheck(), controller.VideoStudioGroupAuthorization(), middleware.ModelRequestRateLimit())
	jobs.POST("/images/generations", controller.CreateVideoStudioJob("image", "images/generations"))
	jobs.POST("/images/edits", controller.CreateVideoStudioJob("image", "images/edits"))
	jobs.POST("/videos", controller.CreateVideoStudioJob("video", "videos"))

	// Keep account metadata and completed-task retrieval available while relay
	// admission is suspended; only submissions enter the billable relay policy.
	billable := studio.Group("/v1")
	billable.Use(middleware.RouteTag("relay"), middleware.SystemPerformanceCheck(), controller.VideoStudioGroupAuthorization(), middleware.ModelRequestRateLimit())
	billable.POST("/chat/completions", controller.VideoStudioNormalizeRelayPath(), middleware.Distribute(), func(c *gin.Context) {
		if c.GetHeader("X-Studio-Free-Translation") == "1" {
			common.SetContextKey(c, constant.ContextKeyStudioFreeTranslation, true)
			c.Request.Header.Del("X-Studio-Free-Translation")
		}
		controller.VideoStudioRelay(c, types.RelayFormatOpenAI)
	})
	billable.POST("/responses", controller.VideoStudioNormalizeRelayPath(), middleware.Distribute(), func(c *gin.Context) {
		controller.VideoStudioRelay(c, types.RelayFormatOpenAIResponses)
	})
	billable.POST("/images/generations", controller.VideoStudioNormalizeRelayPath(), controller.VideoStudioParameterAuthorization("image"), middleware.Distribute(), func(c *gin.Context) {
		controller.VideoStudioRelay(c, types.RelayFormatOpenAIImage)
	})
	billable.POST("/images/edits", controller.VideoStudioNormalizeRelayPath(), controller.VideoStudioParameterAuthorization("image"), middleware.Distribute(), func(c *gin.Context) {
		controller.VideoStudioRelay(c, types.RelayFormatOpenAIImage)
	})
	billable.POST("/audio/speech", controller.VideoStudioNormalizeRelayPath(), middleware.Distribute(), func(c *gin.Context) {
		controller.VideoStudioRelay(c, types.RelayFormatOpenAIAudio)
	})
	billable.POST("/videos", controller.VideoStudioNormalizeRelayPath(), controller.VideoStudioParameterAuthorization("video"), middleware.Distribute(), controller.VideoStudioVideoModelAuthorization(), controller.VideoStudioRelayTask)

	read := studio.Group("/v1")
	read.Use(middleware.RouteTag("relay"))
	read.GET("/videos/:task_id", controller.VideoStudioNormalizeRelayPath(), controller.VideoStudioRelayTaskFetch)
	read.GET("/videos/:task_id/content", controller.VideoStudioVideoProxy)
}

func serveVideoStudioStatic(c *gin.Context) {
	c.Header("Cache-Control", "no-cache")
	distDir := strings.TrimSpace(os.Getenv("VIDEO_STUDIO_DIST_DIR"))
	if distDir == "" {
		c.String(http.StatusServiceUnavailable, videoStudioUnavailable)
		return
	}
	requestPath := strings.TrimPrefix(c.Param("path"), "/")
	cleanPath := path.Clean("/" + requestPath)
	if strings.Contains(requestPath, "\\") || strings.Contains(cleanPath, "..") {
		c.Status(http.StatusNotFound)
		return
	}
	filePath := filepath.Join(distDir, filepath.FromSlash(strings.TrimPrefix(cleanPath, "/")))
	if info, err := os.Stat(filePath); err != nil || !info.Mode().IsRegular() {
		if strings.HasPrefix(cleanPath, "/assets/") || strings.HasPrefix(cleanPath, "/plugins/") {
			c.Status(http.StatusNotFound)
			return
		}
		filePath = filepath.Join(distDir, "index.html")
	}
	if strings.EqualFold(filepath.Ext(filePath), ".html") {
		// Ingress rewrites entry scripts without changing the source file's mtime.
		c.Header("Cache-Control", "no-store")
		c.Request.Header.Del("If-Modified-Since")
		c.Request.Header.Del("If-None-Match")
	}
	c.File(filePath)
}
