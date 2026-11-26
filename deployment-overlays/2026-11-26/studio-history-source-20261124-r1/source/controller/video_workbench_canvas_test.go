package controller

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const canvasTestPath = "/api/video-studio/workbench/canvas"
const canvasTestFiles = "/api/video-studio/workbench/files/"
const canvasTestManifest = `{
	"version":1,"active_project_id":"p1","projects":[{
		"id":"p1","title":"Canvas project",
		"nodes":[
			{"id":"g","type":"group","position":{"x":-400,"y":10},"data":{"title":"Group"},"style":{"width":800,"height":600}},
			{"id":"a","type":"studio","position":{"x":-20,"y":0},"parentId":"g","extent":"parent","data":{"kind":"text","title":"Script","text":"A script","category":"script","format":"body","bold":true,"italic":false},"dragHandle":".canvas-node-header","style":{"width":300}},
			{"id":"b","type":"studio","position":{"x":800,"y":100},"data":{"kind":"image","title":"Character"},"dragHandle":".canvas-node-header","style":{}}
		],
		"edges":[{"id":"ab","source":"a","target":"b","sourceHandle":"out","targetHandle":"in","type":"default","animated":true,"label":"Reference"}],
		"viewport":{"x":-100,"y":200,"zoom":0.5},
		"views":[{"id":"view","name":"Overview","viewport":{"x":0,"y":0,"zoom":1}}],
		"assets":[{"id":"asset","category":"character","kind":"image","title":"Saved character","text":"Notes","mime":"image/png","filename":"character.png"}]
	}]
}`

func setupVideoWorkbenchCanvasTest(t *testing.T) (*gin.Engine, string, service.AuthIdentity) {
	t.Helper()
	router, token, identity, _ := setupVideoStudioWorkspaceTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.StudioJob{}))
	router.GET(canvasTestPath, GetVideoWorkbenchCanvas)
	router.PUT(canvasTestPath, PutVideoWorkbenchCanvas)
	router.GET(canvasTestFiles+":key", GetVideoStudioWorkspaceFile)
	router.PUT(canvasTestFiles+":key", PutVideoStudioWorkspaceFile)
	router.GET("/workbench/history", GetVideoWorkbenchHistory)
	router.PUT("/workbench/history", PutVideoWorkbenchHistory)
	return router, token, identity
}

func canvasTestRaw(t *testing.T, value any) string {
	t.Helper()
	raw, err := common.Marshal(value)
	require.NoError(t, err)
	return string(raw)
}

func canvasTestObject(t *testing.T) map[string]any {
	t.Helper()
	var manifest map[string]any
	require.NoError(t, common.Unmarshal([]byte(canvasTestManifest), &manifest))
	return manifest
}

func canvasTestProject(manifest map[string]any) map[string]any {
	return manifest["projects"].([]any)[0].(map[string]any)
}

func canvasTestNode(manifest map[string]any, index int) map[string]any {
	return canvasTestProject(manifest)["nodes"].([]any)[index].(map[string]any)
}

func canvasTestGeneration() map[string]any {
	return map[string]any{
		"prompt": "Video draft", "model": "video-model", "group": "video",
		"parameters": map[string]any{
			"seconds": 6.5, "fps": 24, "resolution": "720p", "aspect_ratio": "16:9",
			"size": "1280x720", "quality": "high", "mode": "standard",
			"generate_audio": true, "watermark": false,
		},
		"request_id": "draft-request", "status": "unconfirmed", "error": "",
	}
}

func canvasTestImageGeneration() map[string]any {
	generation := canvasTestGeneration()
	generation["parameters"] = map[string]any{
		"size": "1024x1024", "aspect_ratio": "1:1", "quality": "high",
		"n": 2, "resolution": "1K", "watermark": false,
	}
	return generation
}

func canvasTestGenerationManifest(t *testing.T, generation any) map[string]any {
	t.Helper()
	manifest := canvasTestObject(t)
	data := canvasTestNode(manifest, 2)["data"].(map[string]any)
	data["kind"] = "video"
	data["generation"] = generation
	return manifest
}

func canvasTestSnapshot(t *testing.T, body []byte) (int64, json.RawMessage) {
	t.Helper()
	var response struct {
		Success bool `json:"success"`
		Data    struct {
			Revision int64           `json:"revision"`
			Manifest json.RawMessage `json:"manifest"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(body, &response))
	require.True(t, response.Success, string(body))
	return response.Data.Revision, response.Data.Manifest
}

func canvasTestOtherToken(t *testing.T) (string, int) {
	t.Helper()
	other := &model.User{Username: "canvas-other", Password: "unused", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: "default", AffCode: "canvas-other", AuthVersion: 1}
	require.NoError(t, model.DB.Create(other).Error)
	session := &model.UserSession{SID: "canvas-other-session", UserID: other.Id, Version: 1, UserAuthVersion: 1, Status: model.UserSessionStatusActive,
		RefreshHash: "unused", LoginMethod: "password", CreatedAt: time.Now().Unix(), LastActiveAt: time.Now().Unix(), ExpiresAt: time.Now().Add(time.Hour).Unix()}
	require.NoError(t, model.CreateUserSession(session))
	token, _, err := service.IssueVideoStudioToken(service.AuthIdentity{UserID: other.Id, SessionID: session.SID, UserAuthVersion: 1, SessionVersion: 1}, time.Unix(session.ExpiresAt, 0))
	require.NoError(t, err)
	return token, other.Id
}

func canvasTestUpload(t *testing.T, router *gin.Engine, token, key, content string) *httptest.ResponseRecorder {
	t.Helper()
	digest := sha256.Sum256([]byte(content))
	request := httptest.NewRequest(http.MethodPut, canvasTestFiles+key, strings.NewReader(content))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "image/png")
	request.Header.Set("X-Content-SHA256", hex.EncodeToString(digest[:]))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func TestVideoWorkbenchCanvasFrontendMakeNodeAndFormattedAssetRoundTrip(t *testing.T) {
	router, token, identity := setupVideoWorkbenchCanvasTest(t)
	// Captured from toSerializable(createManifest() + makeNode() for each kind),
	// with deterministic IDs, text styling and one formatted text asset.
	const raw = `{"version":1,"active_project_id":"frontend-project","projects":[{
		"id":"frontend-project","title":"Frontend defaults","nodes":[
			{"id":"text","type":"studio","position":{"x":120,"y":80},"data":{"text":"","category":"","kind":"text","title":"\u6587\u672c","format":"h2","bold":true,"italic":false},"dragHandle":".canvas-node-header","style":{"width":280}},
			{"id":"image","type":"studio","position":{"x":120,"y":80},"data":{"text":"","category":"","kind":"image","title":"\u56fe\u7247"},"dragHandle":".canvas-node-header","style":{"width":280}},
			{"id":"video","type":"studio","position":{"x":120,"y":80},"data":{"text":"","category":"","kind":"video","title":"\u89c6\u9891"},"dragHandle":".canvas-node-header","style":{"width":280}},
			{"id":"audio","type":"studio","position":{"x":120,"y":80},"data":{"text":"","category":"","kind":"audio","title":"\u97f3\u9891"},"dragHandle":".canvas-node-header","style":{"width":280}}
		],"edges":[],"viewport":{"x":0,"y":0,"zoom":1},"views":[],
		"assets":[{"id":"formatted-asset","kind":"text","title":"\u6587\u672c","text":"","category":"script","format":"h1","bold":true,"italic":true}]
	}]}`
	saved := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, canvasTestPath, `{"baseRevision":0,"manifest":`+raw+`}`)
	require.Equal(t, http.StatusOK, saved.Code, saved.Body.String())
	revision, manifest := canvasTestSnapshot(t, saved.Body.Bytes())
	assert.Equal(t, int64(1), revision)
	assert.JSONEq(t, raw, string(manifest))
	read := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodGet, canvasTestPath, "")
	require.Equal(t, http.StatusOK, read.Code, read.Body.String())
	_, manifest = canvasTestSnapshot(t, read.Body.Bytes())
	assert.JSONEq(t, raw, string(manifest), "Drag handles and asset text formatting must survive a reload")
	persisted, err := model.FindStudioWorkspace(identity.UserID)
	require.NoError(t, err)
	var fields map[string]json.RawMessage
	require.NoError(t, common.UnmarshalJsonStr(persisted.Manifest, &fields))
	assert.JSONEq(t, raw, string(fields["workbenchCanvas"]))
	var decoded videoWorkbenchCanvas
	require.NoError(t, common.Unmarshal(manifest, &decoded))
	for _, node := range decoded.Projects[0].Nodes {
		assert.Equal(t, ".canvas-node-header", node.DragHandle)
		assert.Empty(t, node.Data.Category)
	}
	text := decoded.Projects[0].Nodes[0].Data
	require.NotNil(t, text.Format)
	assert.Equal(t, "h2", *text.Format)
	assert.True(t, text.Bold)
	assert.False(t, text.Italic)
	asset := decoded.Projects[0].Assets[0]
	require.NotNil(t, asset.Format)
	assert.Equal(t, "h1", *asset.Format)
	assert.True(t, asset.Bold)
	assert.True(t, asset.Italic)
	var nested map[string]any
	require.NoError(t, common.Unmarshal([]byte(raw), &nested))
	project := canvasTestProject(nested)
	canvasTestNode(nested, 0)["parentId"] = "inner"
	canvasTestNode(nested, 0)["extent"] = "parent"
	project["nodes"] = append([]any{
		map[string]any{"id": "outer", "type": "group", "position": map[string]any{"x": 0, "y": 0}, "data": map[string]any{"title": "Outer"}},
		map[string]any{"id": "inner", "type": "group", "parentId": "outer", "position": map[string]any{"x": 0, "y": 0}, "data": map[string]any{"title": "Inner"}},
	}, project["nodes"].([]any)...)
	project["edges"] = []any{
		map[string]any{"id": "ti", "source": "text", "target": "image"},
		map[string]any{"id": "tv", "source": "text", "target": "video"},
		map[string]any{"id": "ia", "source": "image", "target": "audio"},
		map[string]any{"id": "va", "source": "video", "target": "audio"},
	}
	nestedRaw := canvasTestRaw(t, nested)
	legacy := `{"version":1,"canvas":null,"assets":null,"imageLogs":[],"videoLogs":[],"workbenchCanvas":` + nestedRaw + `}`
	response := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, "/storage/workspace", `{"baseRevision":1,"manifest":`+legacy+`}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	read = executeVideoStudioWorkspaceRequest(t, router, token, http.MethodGet, canvasTestPath, "")
	_, manifest = canvasTestSnapshot(t, read.Body.Bytes())
	assert.JSONEq(t, nestedRaw, string(manifest), "Nested groups and converging acyclic workflows are valid")
}

func TestVideoWorkbenchCanvasPersistencePreservationAndNoGeneration(t *testing.T) {
	router, token, identity := setupVideoWorkbenchCanvasTest(t)
	empty := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodGet, canvasTestPath, "")
	require.Equal(t, http.StatusOK, empty.Code, empty.Body.String())
	revision, manifest := canvasTestSnapshot(t, empty.Body.Bytes())
	assert.Zero(t, revision)
	assert.JSONEq(t, `{"version":1,"active_project_id":null,"projects":[]}`, string(manifest))
	// A read must not create a workspace.
	_, err := model.FindStudioWorkspace(identity.UserID)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)

	jobs := []model.StudioJob{
		{ID: "canvas-video", UserID: identity.UserID, RequestID: "existing-video", Kind: "video", Status: model.StudioJobSucceeded, Prompt: "keep video", TaskID: "completed-upstream", CreatedAt: 10, UpdatedAt: 20},
		{ID: "canvas-queued", UserID: identity.UserID, RequestID: "existing-queued", Kind: "image", Status: model.StudioJobQueued, Prompt: "keep queued", CreatedAt: 11, UpdatedAt: 21},
	}
	require.NoError(t, model.DB.Create(&jobs).Error)
	var before []model.StudioJob
	require.NoError(t, model.DB.Order("id").Find(&before).Error)
	seed := `{"version":1,"canvas":{"projects":[{"id":"legacy"}]},"assets":{"assets":[{"id":"old"}]},"imageLogs":[{"id":"image"}],"videoLogs":[{"id":"video"}],"promptSkills":[{"id":"s","name":"Skill","instructions":"Keep"}],"videoWorkbench":{"version":1,"conversations":[{"id":"h","title":"History","job_ids":["canvas-video"],"created_at":1,"updated_at":2}],"hidden_job_ids":[]},"futureNamespace":{"opaque":[1,2,3]}}`
	_, ok, err := model.SaveStudioWorkspace(identity.UserID, 0, seed)
	require.NoError(t, err)
	require.True(t, ok)
	current := canvasTestObject(t)
	canvasTestNode(current, 2)["data"].(map[string]any)["job_id"] = "canvas-video"
	raw := canvasTestRaw(t, current)
	saved := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, canvasTestPath, `{"baseRevision":1,"manifest":`+raw+`}`)
	require.Equal(t, http.StatusOK, saved.Code, saved.Body.String())
	revision, manifest = canvasTestSnapshot(t, saved.Body.Bytes())
	assert.Equal(t, int64(2), revision)
	assert.JSONEq(t, raw, string(manifest))
	persisted, err := model.FindStudioWorkspace(identity.UserID)
	require.NoError(t, err)
	var original, fields map[string]json.RawMessage
	require.NoError(t, common.Unmarshal([]byte(seed), &original))
	require.NoError(t, common.Unmarshal([]byte(persisted.Manifest), &fields))
	for name, value := range original {
		assert.JSONEq(t, string(value), string(fields[name]), "namespace %s must survive", name)
	}
	read := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodGet, canvasTestPath, "")
	require.Equal(t, http.StatusOK, read.Code)
	revision, manifest = canvasTestSnapshot(t, read.Body.Bytes())
	assert.Equal(t, int64(2), revision)
	assert.JSONEq(t, raw, string(manifest))

	// History writes preserve canvas, and share its workspace revision.
	history := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, "/workbench/history", `{"baseRevision":2,"manifest":{"version":1,"conversations":[],"hidden_job_ids":["canvas-video"]}}`)
	require.Equal(t, http.StatusOK, history.Code, history.Body.String())
	stale := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, canvasTestPath, `{"baseRevision":2,"manifest":`+raw+`}`)
	assert.Equal(t, http.StatusConflict, stale.Code)
	assert.Contains(t, stale.Body.String(), "CANVAS_CONFLICT")
	legacy := `{"version":1,"canvas":null,"assets":null,"imageLogs":[],"videoLogs":[]}`
	oldSave := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, "/storage/workspace", `{"baseRevision":3,"manifest":`+legacy+`}`)
	require.Equal(t, http.StatusOK, oldSave.Code, oldSave.Body.String())
	read = executeVideoStudioWorkspaceRequest(t, router, token, http.MethodGet, canvasTestPath, "")
	revision, manifest = canvasTestSnapshot(t, read.Body.Bytes())
	assert.Equal(t, int64(4), revision)
	assert.JSONEq(t, raw, string(manifest))
	historyRead := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodGet, "/workbench/history", "")
	assert.Contains(t, historyRead.Body.String(), `"hidden_job_ids":["canvas-video"]`)
	assert.Contains(t, oldSave.Body.String(), `"promptSkills"`)

	// Clearing projects is persistent metadata deletion, not task deletion.
	cleared := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, canvasTestPath, `{"baseRevision":4,"manifest":{"version":1,"active_project_id":null,"projects":[]}}`)
	require.Equal(t, http.StatusOK, cleared.Code, cleared.Body.String())
	var after []model.StudioJob
	require.NoError(t, model.DB.Order("id").Find(&after).Error)
	assert.Equal(t, before, after, "Canvas operations must not submit, edit, cancel or delete generation jobs")
}

func TestVideoWorkbenchCanvasGenerationPersistenceThroughBothAPIs(t *testing.T) {
	router, token, identity := setupVideoWorkbenchCanvasTest(t)
	require.NoError(t, model.DB.Create(&model.StudioJob{
		ID: "existing-video", UserID: identity.UserID, RequestID: "existing-request",
		Kind: "video", Status: model.StudioJobQueued, Prompt: "Original job",
	}).Error)
	require.NoError(t, model.DB.Create(&model.StudioJob{
		ID: "existing-image", UserID: identity.UserID, RequestID: "existing-image-request",
		Kind: "image", Status: model.StudioJobQueued, Prompt: "Original image",
	}).Error)
	var before []model.StudioJob
	require.NoError(t, model.DB.Order("id").Find(&before).Error)
	seed := `{"version":1,"canvas":null,"assets":null,"imageLogs":[],"videoLogs":[],"promptSkills":[{"id":"keep","name":"Keep","instructions":"Preserve this skill"}],"futureNamespace":{"keep":true}}`
	_, ok, err := model.SaveStudioWorkspace(identity.UserID, 0, seed)
	require.NoError(t, err)
	require.True(t, ok)
	current := canvasTestGenerationManifest(t, canvasTestGeneration())
	canvasTestNode(current, 2)["data"].(map[string]any)["job_id"] = "existing-video"
	project := canvasTestProject(current)
	project["nodes"] = append(project["nodes"].([]any), map[string]any{
		"id": "image-generation", "type": "studio", "position": map[string]any{"x": 1000, "y": 0},
		"data": map[string]any{"title": "Image draft", "kind": "image", "generation": canvasTestImageGeneration(), "job_id": "existing-image"},
	})
	revision := int64(1)
	for _, route := range []string{canvasTestPath, "/storage/workspace"} {
		if route == "/storage/workspace" {
			generation := canvasTestNode(current, 2)["data"].(map[string]any)["generation"].(map[string]any)
			generation["status"] = "running"
			generation["error"] = "Last observed state"
		}
		raw := canvasTestRaw(t, current)
		payload := raw
		if route == "/storage/workspace" {
			payload = `{"version":1,"canvas":null,"assets":null,"imageLogs":[],"videoLogs":[],"workbenchCanvas":` + raw + `}`
		}
		saved := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, route,
			fmt.Sprintf(`{"baseRevision":%d,"manifest":%s}`, revision, payload))
		require.Equal(t, http.StatusOK, saved.Code, saved.Body.String())
		revision++
		read := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodGet, canvasTestPath, "")
		require.Equal(t, http.StatusOK, read.Code, read.Body.String())
		actualRevision, manifest := canvasTestSnapshot(t, read.Body.Bytes())
		assert.Equal(t, revision, actualRevision)
		assert.JSONEq(t, raw, string(manifest), "Generation metadata must survive an API reload")
		persisted, err := model.FindStudioWorkspace(identity.UserID)
		require.NoError(t, err)
		var fields map[string]json.RawMessage
		require.NoError(t, common.UnmarshalJsonStr(persisted.Manifest, &fields))
		assert.JSONEq(t, raw, string(fields["workbenchCanvas"]))
		assert.JSONEq(t, `[{"id":"keep","name":"Keep","instructions":"Preserve this skill"}]`, string(fields["promptSkills"]))
		if route == canvasTestPath {
			assert.JSONEq(t, `{"keep":true}`, string(fields["futureNamespace"]))
		}
	}
	var after []model.StudioJob
	require.NoError(t, model.DB.Order("id").Find(&after).Error)
	assert.Equal(t, before, after, "Persisting generation metadata must not submit or mutate jobs")
}

func TestVideoWorkbenchCanvasGenerationDraftsStatusesAndStringLimits(t *testing.T) {
	draft := map[string]any{"prompt": "", "model": "", "group": "", "parameters": map[string]any{}}
	for _, kind := range []string{"video", "image"} {
		for _, status := range []string{"", "idle", "submitting", "unconfirmed", "queued", "submitted",
			"running", "in_progress", "succeeded", "failed", "uncertain", "rejected"} {
			t.Run(kind+"/status/"+status, func(t *testing.T) {
				delete(draft, "status")
				if status != "" {
					draft["status"] = status
				}
				current := canvasTestGenerationManifest(t, draft)
				canvasTestNode(current, 2)["data"].(map[string]any)["kind"] = kind
				files, jobs, err := validateVideoWorkbenchCanvasManifest(json.RawMessage(canvasTestRaw(t, current)))
				require.NoError(t, err)
				assert.Empty(t, files)
				assert.Empty(t, jobs, "request_id is metadata, not a job reference")
			})
		}
	}
	for _, field := range []struct {
		name  string
		limit int
	}{{"prompt", 100000}, {"model", 256}, {"group", 256}, {"request_id", 256}, {"error", 4000}} {
		t.Run("limit/"+field.name, func(t *testing.T) {
			generation := canvasTestGeneration()
			value := strings.Repeat("\U00010400", field.limit)
			generation[field.name] = value
			_, _, err := validateVideoWorkbenchCanvasManifest(
				json.RawMessage(canvasTestRaw(t, canvasTestGenerationManifest(t, generation))))
			require.NoError(t, err, "Limits count characters rather than UTF-8 bytes")
			generation[field.name] = value + "\U00010400"
			_, _, err = validateVideoWorkbenchCanvasManifest(
				json.RawMessage(canvasTestRaw(t, canvasTestGenerationManifest(t, generation))))
			require.Error(t, err)
		})
	}
}

func TestVideoWorkbenchCanvasImageAssetIndexRoundTripThroughBothAPIs(t *testing.T) {
	router, token, identity := setupVideoWorkbenchCanvasTest(t)
	require.NoError(t, model.DB.Create(&model.StudioJob{
		ID: "indexed-image", UserID: identity.UserID, RequestID: "indexed-request",
		Kind: "image", Status: model.StudioJobSucceeded,
	}).Error)
	revision := int64(0)
	for _, route := range []string{canvasTestPath, "/storage/workspace"} {
		for _, index := range []int{0, 127} {
			current := canvasTestObject(t)
			data := canvasTestNode(current, 2)["data"].(map[string]any)
			asset := canvasTestProject(current)["assets"].([]any)[0].(map[string]any)
			for _, content := range []map[string]any{data, asset} {
				content["asset_index"] = index
				content["job_id"] = "indexed-image"
			}
			raw := canvasTestRaw(t, current)
			payload := raw
			if route == "/storage/workspace" {
				payload = `{"version":1,"canvas":null,"assets":null,"imageLogs":[],"videoLogs":[],"workbenchCanvas":` + raw + `}`
			}
			saved := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, route,
				fmt.Sprintf(`{"baseRevision":%d,"manifest":%s}`, revision, payload))
			require.Equal(t, http.StatusOK, saved.Code, saved.Body.String())
			revision++
			read := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodGet, canvasTestPath, "")
			require.Equal(t, http.StatusOK, read.Code, read.Body.String())
			actualRevision, manifest := canvasTestSnapshot(t, read.Body.Bytes())
			assert.Equal(t, revision, actualRevision)
			assert.JSONEq(t, raw, string(manifest), "Selected image index must survive a reload")
		}
	}
}

func TestVideoWorkbenchCanvasRejectsInvalidImageAssetIndex(t *testing.T) {
	for _, location := range []string{"node", "asset"} {
		for _, index := range []any{-1, 128, 0.5, "0", true, nil, map[string]any{}, []any{}, json.RawMessage("1e400")} {
			t.Run(fmt.Sprintf("%s/%v", location, index), func(t *testing.T) {
				current := canvasTestObject(t)
				data := canvasTestNode(current, 2)["data"].(map[string]any)
				if location == "asset" {
					data = canvasTestProject(current)["assets"].([]any)[0].(map[string]any)
				}
				data["asset_index"] = index
				_, _, err := validateVideoWorkbenchCanvasManifest(json.RawMessage(canvasTestRaw(t, current)))
				require.Error(t, err)
			})
		}
		for _, kind := range []string{"text", "video", "audio"} {
			t.Run(location+"/"+kind, func(t *testing.T) {
				current := canvasTestObject(t)
				data := canvasTestNode(current, 2)["data"].(map[string]any)
				if location == "asset" {
					data = canvasTestProject(current)["assets"].([]any)[0].(map[string]any)
				}
				data["kind"], data["asset_index"] = kind, 0
				_, _, err := validateVideoWorkbenchCanvasManifest(json.RawMessage(canvasTestRaw(t, current)))
				require.Error(t, err)
			})
		}
	}
	current := canvasTestObject(t)
	canvasTestNode(current, 0)["data"].(map[string]any)["asset_index"] = 0
	_, _, err := validateVideoWorkbenchCanvasManifest(json.RawMessage(canvasTestRaw(t, current)))
	require.Error(t, err, "Groups cannot select generated image assets")
	for _, location := range []string{"node", "asset"} {
		current := canvasTestObject(t)
		data := canvasTestNode(current, 2)["data"].(map[string]any)
		if location == "asset" {
			data = canvasTestProject(current)["assets"].([]any)[0].(map[string]any)
		}
		data["asset_index"], data["url"] = 0, "https://external.invalid/image.png"
		_, _, err := validateVideoWorkbenchCanvasManifest(json.RawMessage(canvasTestRaw(t, current)))
		require.Error(t, err, "An image index cannot admit external paths")
	}
}

func TestVideoWorkbenchCanvasRejectsInvalidGeneration(t *testing.T) {
	reject := func(t *testing.T, value any) {
		t.Helper()
		_, _, err := validateVideoWorkbenchCanvasManifest(
			json.RawMessage(canvasTestRaw(t, canvasTestGenerationManifest(t, value))))
		require.Error(t, err)
	}
	for i, value := range []any{nil, []any{}, "draft", true, 12} {
		t.Run(fmt.Sprintf("shape/%d", i), func(t *testing.T) { reject(t, value) })
	}
	for _, field := range []string{"prompt", "model", "group", "parameters"} {
		t.Run("missing/"+field, func(t *testing.T) {
			generation := canvasTestGeneration()
			delete(generation, field)
			reject(t, generation)
		})
	}
	for _, field := range []string{"prompt", "model", "group", "request_id", "error"} {
		for i, value := range []any{nil, 12, false, map[string]any{}, []any{}} {
			t.Run(fmt.Sprintf("string/%s/%d", field, i), func(t *testing.T) {
				generation := canvasTestGeneration()
				generation[field] = value
				reject(t, generation)
			})
		}
	}
	for i, value := range []any{"", " ", "\n\t"} {
		t.Run(fmt.Sprintf("empty-request-id/%d", i), func(t *testing.T) {
			generation := canvasTestGeneration()
			generation["request_id"] = value
			reject(t, generation)
		})
	}
	for i, value := range []any{"done", "", nil, 1, map[string]any{}} {
		t.Run(fmt.Sprintf("status/%d", i), func(t *testing.T) {
			generation := canvasTestGeneration()
			generation["status"] = value
			reject(t, generation)
		})
	}
	for i, value := range []any{nil, []any{}, "parameters", 12} {
		t.Run(fmt.Sprintf("parameters/%d", i), func(t *testing.T) {
			generation := canvasTestGeneration()
			generation["parameters"] = value
			reject(t, generation)
		})
	}
	for _, field := range []string{"price", "tokens", "quote", "job_id", "surprise", "Prompt"} {
		t.Run("unknown/"+field, func(t *testing.T) {
			generation := canvasTestGeneration()
			generation[field] = nil
			reject(t, generation)
		})
	}
	for _, field := range []string{"price", "tokens", "quote", "seed", "durations", "constructor", "__proto__"} {
		t.Run("unknown-parameter/"+field, func(t *testing.T) {
			generation := canvasTestGeneration()
			generation["parameters"] = map[string]any{field: 1}
			reject(t, generation)
		})
	}
	for _, spec := range []struct {
		fields []string
		bad    []any
	}{
		{[]string{"seconds", "fps"}, []any{"6", true, nil, map[string]any{}, []any{}}},
		{[]string{"resolution", "aspect_ratio", "size", "quality", "mode"}, []any{720, true, nil, map[string]any{}, []any{}}},
		{[]string{"generate_audio", "watermark"}, []any{"false", 0, nil, map[string]any{}, []any{}}},
	} {
		for _, field := range spec.fields {
			for i, value := range spec.bad {
				t.Run(fmt.Sprintf("parameter-type/%s/%d", field, i), func(t *testing.T) {
					generation := canvasTestGeneration()
					generation["parameters"] = map[string]any{field: value}
					reject(t, generation)
				})
			}
		}
	}
	for _, value := range []string{"1e400", "-1e400", "NaN", "Infinity"} {
		t.Run("nonfinite/"+value, func(t *testing.T) {
			raw := canvasTestRaw(t, canvasTestGenerationManifest(t, canvasTestGeneration()))
			raw = strings.Replace(raw, `"seconds":6.5`, `"seconds":`+value, 1)
			_, _, err := validateVideoWorkbenchCanvasManifest(json.RawMessage(raw))
			require.Error(t, err)
		})
	}
}

func TestVideoWorkbenchCanvasImageGenerationParameters(t *testing.T) {
	validate := func(t *testing.T, parameters any) error {
		t.Helper()
		generation := canvasTestImageGeneration()
		generation["parameters"] = parameters
		current := canvasTestGenerationManifest(t, generation)
		canvasTestNode(current, 2)["data"].(map[string]any)["kind"] = "image"
		_, _, err := validateVideoWorkbenchCanvasManifest(json.RawMessage(canvasTestRaw(t, current)))
		return err
	}
	require.NoError(t, validate(t, canvasTestImageGeneration()["parameters"]))
	for _, field := range []string{"seconds", "fps", "mode", "generate_audio", "background", "output_format", "seed", "quote"} {
		t.Run("unsupported/"+field, func(t *testing.T) {
			require.Error(t, validate(t, map[string]any{field: "unsupported"}))
		})
	}
	for _, spec := range []struct {
		fields []string
		bad    []any
	}{
		{[]string{"n"}, []any{"2", true, nil, map[string]any{}, []any{}}},
		{[]string{"resolution", "aspect_ratio", "size", "quality"}, []any{720, true, nil, map[string]any{}, []any{}}},
		{[]string{"watermark"}, []any{"false", 0, nil, map[string]any{}, []any{}}},
	} {
		for _, field := range spec.fields {
			for i, value := range spec.bad {
				t.Run(fmt.Sprintf("type/%s/%d", field, i), func(t *testing.T) {
					require.Error(t, validate(t, map[string]any{field: value}))
				})
			}
		}
	}
	for _, field := range []string{"n", "background", "output_format"} {
		t.Run("not-video/"+field, func(t *testing.T) {
			generation := canvasTestGeneration()
			generation["parameters"] = map[string]any{field: 2}
			_, _, err := validateVideoWorkbenchCanvasManifest(
				json.RawMessage(canvasTestRaw(t, canvasTestGenerationManifest(t, generation))))
			require.Error(t, err)
		})
	}
}

func TestVideoWorkbenchCanvasRejectsGenerationOutsideMediaNodesThroughBothAPIs(t *testing.T) {
	router, token, identity := setupVideoWorkbenchCanvasTest(t)
	for _, location := range []string{"text", "audio", "group", "asset"} {
		t.Run(location, func(t *testing.T) {
			current := canvasTestObject(t)
			data := canvasTestNode(current, 2)["data"].(map[string]any)
			if location == "group" {
				data = canvasTestNode(current, 0)["data"].(map[string]any)
			} else if location == "asset" {
				data = canvasTestProject(current)["assets"].([]any)[0].(map[string]any)
				data["kind"] = "video"
			} else {
				data["kind"] = location
			}
			data["generation"] = canvasTestGeneration()
			raw := canvasTestRaw(t, current)
			for _, route := range []string{canvasTestPath, "/storage/workspace"} {
				payload := raw
				if route == "/storage/workspace" {
					payload = `{"version":1,"canvas":null,"assets":null,"imageLogs":[],"videoLogs":[],"workbenchCanvas":` + raw + `}`
				}
				response := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, route,
					`{"baseRevision":0,"manifest":`+payload+`}`)
				assert.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
			}
		})
	}
	_, err := model.FindStudioWorkspace(identity.UserID)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
}

func TestVideoWorkbenchCanvasAccountIsolationAndRealFiles(t *testing.T) {
	router, token, identity := setupVideoWorkbenchCanvasTest(t)
	otherToken, otherID := canvasTestOtherToken(t)
	content := "real canvas image bytes"
	uploaded := canvasTestUpload(t, router, token, "image:canvas", content)
	require.Equal(t, http.StatusOK, uploaded.Code, uploaded.Body.String())
	digest := sha256.Sum256([]byte(content))
	hash := hex.EncodeToString(digest[:])
	diskBytes, err := os.ReadFile(service.VideoStudioWorkspaceBlobPath(identity.UserID, hash))
	require.NoError(t, err)
	assert.Equal(t, []byte(content), diskBytes)
	keyDigest := sha256.Sum256([]byte("image:canvas"))
	receipt, err := model.FindStudioWorkspaceFile(identity.UserID, hex.EncodeToString(keyDigest[:]))
	require.NoError(t, err)
	assert.Equal(t, hash, receipt.ContentHash)
	read := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodGet, canvasTestFiles+"image:canvas", "")
	require.Equal(t, http.StatusOK, read.Code)
	assert.Equal(t, content, read.Body.String())
	assert.Equal(t, "image/png", read.Header().Get("Content-Type"))
	assert.Equal(t, hash, read.Header().Get("X-Content-SHA256"))
	assert.Equal(t, "nosniff", read.Header().Get("X-Content-Type-Options"))
	assert.Equal(t, "private, no-store", read.Header().Get("Cache-Control"))
	require.Equal(t, http.StatusOK, canvasTestUpload(t, router, token, "image:canvas", content).Code)
	conflict := canvasTestUpload(t, router, token, "image:canvas", "different bytes")
	assert.Equal(t, http.StatusConflict, conflict.Code)
	assert.Contains(t, conflict.Body.String(), "FILE_CONFLICT")
	otherRead := executeVideoStudioWorkspaceRequest(t, router, otherToken, http.MethodGet, canvasTestFiles+"image:canvas", "")
	assert.Equal(t, http.StatusNotFound, otherRead.Code)
	missing := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodGet, canvasTestFiles+"missing", "")
	assert.Equal(t, http.StatusNotFound, missing.Code)
	require.NoError(t, model.DB.Create(&model.StudioJob{ID: "private-job", UserID: identity.UserID, RequestID: "private-job", Kind: "image", Status: model.StudioJobSucceeded}).Error)
	private := canvasTestObject(t)
	canvasTestNode(private, 2)["data"].(map[string]any)["storage_key"] = "image:canvas"
	canvasTestProject(private)["assets"].([]any)[0].(map[string]any)["job_id"] = "private-job"
	raw := canvasTestRaw(t, private)
	saved := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, canvasTestPath, `{"baseRevision":0,"manifest":`+raw+`}`)
	require.Equal(t, http.StatusOK, saved.Code, saved.Body.String())
	rejected := executeVideoStudioWorkspaceRequest(t, router, otherToken, http.MethodPut, canvasTestPath, `{"baseRevision":0,"manifest":`+raw+`}`)
	assert.Equal(t, http.StatusBadRequest, rejected.Code)
	assert.Contains(t, rejected.Body.String(), "CANVAS_INVALID")
	otherEmpty := executeVideoStudioWorkspaceRequest(t, router, otherToken, http.MethodGet, canvasTestPath, "")
	revision, manifest := canvasTestSnapshot(t, otherEmpty.Body.Bytes())
	assert.Zero(t, revision)
	assert.JSONEq(t, `{"version":1,"active_project_id":null,"projects":[]}`, string(manifest))
	otherSave := executeVideoStudioWorkspaceRequest(t, router, otherToken, http.MethodPut, canvasTestPath, `{"baseRevision":0,"manifest":`+canvasTestManifest+`}`)
	require.Equal(t, http.StatusOK, otherSave.Code, otherSave.Body.String())
	otherWorkspace, err := model.FindStudioWorkspace(otherID)
	require.NoError(t, err)
	assert.NotContains(t, otherWorkspace.Manifest, "private-job")
	primaryRead := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodGet, canvasTestPath, "")
	_, primaryManifest := canvasTestSnapshot(t, primaryRead.Body.Bytes())
	assert.JSONEq(t, raw, string(primaryManifest))
}

func TestVideoWorkbenchCanvasRejectsInvalidGraphs(t *testing.T) {
	router, token, identity := setupVideoWorkbenchCanvasTest(t)
	cases := []struct {
		name string
		edit func(map[string]any)
	}{
		{"version", func(m map[string]any) { m["version"] = 2 }},
		{"missing-active", func(m map[string]any) { delete(m, "active_project_id") }},
		{"active-not-project", func(m map[string]any) { m["active_project_id"] = "missing" }},
		{"active-type", func(m map[string]any) { m["active_project_id"] = 1 }},
		{"null-projects", func(m map[string]any) { m["projects"] = nil }},
		{"duplicate-project", func(m map[string]any) { m["projects"] = append(m["projects"].([]any), canvasTestProject(m)) }},
		{"blank-project", func(m map[string]any) { canvasTestProject(m)["id"] = " " }},
		{"missing-title", func(m map[string]any) { delete(canvasTestProject(m), "title") }},
		{"null-nodes", func(m map[string]any) { canvasTestProject(m)["nodes"] = nil }},
		{"null-edges", func(m map[string]any) { canvasTestProject(m)["edges"] = nil }},
		{"null-views", func(m map[string]any) { canvasTestProject(m)["views"] = nil }},
		{"null-assets", func(m map[string]any) { canvasTestProject(m)["assets"] = nil }},
		{"duplicate-node", func(m map[string]any) { canvasTestNode(m, 2)["id"] = "a" }},
		{"unknown-node-type", func(m map[string]any) { canvasTestNode(m, 2)["type"] = "other" }},
		{"unknown-kind", func(m map[string]any) { canvasTestNode(m, 2)["data"].(map[string]any)["kind"] = "other" }},
		{"missing-kind", func(m map[string]any) { delete(canvasTestNode(m, 2)["data"].(map[string]any), "kind") }},
		{"group-kind", func(m map[string]any) { canvasTestNode(m, 0)["data"].(map[string]any)["kind"] = "text" }},
		{"missing-node-data", func(m map[string]any) { delete(canvasTestNode(m, 2), "data") }},
		{"missing-x", func(m map[string]any) { delete(canvasTestNode(m, 2)["position"].(map[string]any), "x") }},
		{"null-y", func(m map[string]any) { canvasTestNode(m, 2)["position"].(map[string]any)["y"] = nil }},
		{"zero-zoom", func(m map[string]any) { canvasTestProject(m)["viewport"].(map[string]any)["zoom"] = 0 }},
		{"negative-zoom", func(m map[string]any) { canvasTestProject(m)["viewport"].(map[string]any)["zoom"] = -1 }},
		{"missing-viewport", func(m map[string]any) { delete(canvasTestProject(m), "viewport") }},
		{"negative-dimension", func(m map[string]any) { canvasTestNode(m, 0)["style"].(map[string]any)["width"] = -1 }},
		{"missing-parent", func(m map[string]any) { canvasTestNode(m, 1)["parentId"] = "missing" }},
		{"parent-not-group", func(m map[string]any) { canvasTestNode(m, 1)["parentId"] = "b" }},
		{"self-parent", func(m map[string]any) { canvasTestNode(m, 1)["parentId"] = "a" }},
		{"parent-cycle", func(m map[string]any) { canvasTestNode(m, 0)["parentId"] = "a" }},
		{"group-parent-cycle", func(m map[string]any) {
			canvasTestNode(m, 0)["parentId"] = "g2"
			p := canvasTestProject(m)
			p["nodes"] = append(p["nodes"].([]any), map[string]any{
				"id": "g2", "type": "group", "position": map[string]any{"x": 0, "y": 0},
				"data": map[string]any{"title": "Second group"}, "parentId": "g",
			})
		}},
		{"unknown-drag-handle", func(m map[string]any) { canvasTestNode(m, 1)["dragHandle"] = ".other-header" }},
		{"nonstring-drag-handle", func(m map[string]any) { canvasTestNode(m, 1)["dragHandle"] = true }},
		{"bad-extent", func(m map[string]any) { canvasTestNode(m, 1)["extent"] = "window" }},
		{"unparented-extent", func(m map[string]any) { delete(canvasTestNode(m, 1), "parentId") }},
		{"bad-extent-bounds", func(m map[string]any) { canvasTestNode(m, 1)["extent"] = []any{[]int{100, 0}, []int{0, 100}} }},
		{"missing-edge-source", func(m map[string]any) {
			canvasTestProject(m)["edges"].([]any)[0].(map[string]any)["source"] = "missing"
		}},
		{"self-edge", func(m map[string]any) { canvasTestProject(m)["edges"].([]any)[0].(map[string]any)["target"] = "a" }},
		{"duplicate-edge", func(m map[string]any) {
			p := canvasTestProject(m)
			p["edges"] = append(p["edges"].([]any), p["edges"].([]any)[0])
		}},
		{"duplicate-edge-pair", func(m map[string]any) {
			p := canvasTestProject(m)
			p["edges"] = append(p["edges"].([]any), map[string]any{
				"id": "ab-second", "source": "a", "target": "b", "sourceHandle": "other", "targetHandle": "other",
			})
		}},
		{"workflow-cycle", func(m map[string]any) {
			p := canvasTestProject(m)
			p["edges"] = append(p["edges"].([]any), map[string]any{"id": "ba", "source": "b", "target": "a"})
		}},
		{"long-workflow-cycle", func(m map[string]any) {
			p := canvasTestProject(m)
			p["edges"] = append(p["edges"].([]any),
				map[string]any{"id": "bg", "source": "b", "target": "g"},
				map[string]any{"id": "ga", "source": "g", "target": "a"})
		}},
		{"duplicate-view", func(m map[string]any) {
			p := canvasTestProject(m)
			p["views"] = append(p["views"].([]any), p["views"].([]any)[0])
		}},
		{"view-zoom", func(m map[string]any) {
			canvasTestProject(m)["views"].([]any)[0].(map[string]any)["viewport"].(map[string]any)["zoom"] = 0
		}},
		{"duplicate-asset", func(m map[string]any) {
			p := canvasTestProject(m)
			p["assets"] = append(p["assets"].([]any), p["assets"].([]any)[0])
		}},
		{"asset-category", func(m map[string]any) {
			canvasTestProject(m)["assets"].([]any)[0].(map[string]any)["category"] = "other"
		}},
		{"empty-asset-category", func(m map[string]any) {
			canvasTestProject(m)["assets"].([]any)[0].(map[string]any)["category"] = ""
		}},
		{"missing-asset-category", func(m map[string]any) {
			delete(canvasTestProject(m)["assets"].([]any)[0].(map[string]any), "category")
		}},
		{"node-format", func(m map[string]any) { canvasTestNode(m, 1)["data"].(map[string]any)["format"] = "paragraph" }},
		{"empty-node-format", func(m map[string]any) { canvasTestNode(m, 1)["data"].(map[string]any)["format"] = "" }},
		{"asset-format", func(m map[string]any) {
			canvasTestProject(m)["assets"].([]any)[0].(map[string]any)["format"] = "heading"
		}},
		{"asset-bold-type", func(m map[string]any) {
			canvasTestProject(m)["assets"].([]any)[0].(map[string]any)["bold"] = "true"
		}},
		{"asset-italic-type", func(m map[string]any) {
			canvasTestProject(m)["assets"].([]any)[0].(map[string]any)["italic"] = 1
		}},
		{"node-category", func(m map[string]any) { canvasTestNode(m, 2)["data"].(map[string]any)["category"] = "other" }},
		{"unknown-field", func(m map[string]any) { m["surprise"] = true }},
		{"unknown-node-field", func(m map[string]any) { canvasTestNode(m, 1)["surprise"] = true }},
		{"unknown-node-data-field", func(m map[string]any) { canvasTestNode(m, 1)["data"].(map[string]any)["surprise"] = true }},
		{"unknown-asset-field", func(m map[string]any) {
			canvasTestProject(m)["assets"].([]any)[0].(map[string]any)["surprise"] = true
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := canvasTestObject(t)
			tc.edit(m)
			response := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, canvasTestPath, `{"baseRevision":0,"manifest":`+canvasTestRaw(t, m)+`}`)
			assert.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
			assert.Contains(t, response.Body.String(), "CANVAS_INVALID")
			legacy := `{"version":1,"canvas":null,"assets":null,"imageLogs":[],"videoLogs":[],"workbenchCanvas":` + canvasTestRaw(t, m) + `}`
			response = executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, "/storage/workspace", `{"baseRevision":0,"manifest":`+legacy+`}`)
			assert.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
			assert.Contains(t, response.Body.String(), "WORKSPACE_INVALID")
		})
	}
	for _, raw := range []string{"null", "[]", "{}", strings.Replace(canvasTestManifest, `"x":-400`, `"x":1e400`, 1), strings.Replace(canvasTestManifest, `"zoom":0.5`, `"zoom":1e400`, 1)} {
		response := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, canvasTestPath, `{"baseRevision":0,"manifest":`+raw+`}`)
		assert.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	}
	_, err := model.FindStudioWorkspace(identity.UserID)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound, "Invalid requests must not create a workspace")
}

func TestVideoWorkbenchCanvasRejectsUnownedReferencesThroughBothAPIs(t *testing.T) {
	router, token, identity := setupVideoWorkbenchCanvasTest(t)
	otherToken, otherID := canvasTestOtherToken(t)
	require.Equal(t, http.StatusOK, canvasTestUpload(t, router, otherToken, "foreign-file", "private").Code)
	require.NoError(t, model.DB.Create(&model.StudioJob{ID: "foreign-job", UserID: otherID, RequestID: "foreign-job", Kind: "video", Status: model.StudioJobSucceeded}).Error)
	for _, location := range []string{"video", "image", "asset"} {
		for _, reference := range []struct{ field, value string }{
			{"storage_key", "foreign-file"}, {"storage_key", "missing-file"}, {"job_id", "foreign-job"}, {"job_id", "missing-job"},
		} {
			t.Run(location+"/"+reference.field+"/"+reference.value, func(t *testing.T) {
				m := canvasTestObject(t)
				container := canvasTestNode(m, 2)["data"].(map[string]any)
				container["kind"] = "video"
				container["generation"] = canvasTestGeneration()
				if location == "image" {
					container["kind"] = "image"
					container["generation"] = canvasTestImageGeneration()
				}
				if location == "asset" {
					container = canvasTestProject(m)["assets"].([]any)[0].(map[string]any)
				}
				container[reference.field] = reference.value
				raw := canvasTestRaw(t, m)
				for _, route := range []string{canvasTestPath, "/storage/workspace"} {
					manifest := raw
					if route == "/storage/workspace" {
						manifest = `{"version":1,"canvas":null,"assets":null,"imageLogs":[],"videoLogs":[],"workbenchCanvas":` + raw + `}`
					}
					response := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, route, `{"baseRevision":0,"manifest":`+manifest+`}`)
					assert.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
				}
			})
		}
	}
	_, err := model.FindStudioWorkspace(identity.UserID)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
}

func TestVideoWorkbenchCanvasRequestAndAuthentication(t *testing.T) {
	router, token, _ := setupVideoWorkbenchCanvasTest(t)
	for _, request := range []string{
		`{}`, `{"baseRevision":0}`, `{"baseRevision":-1,"manifest":` + canvasTestManifest + `}`,
		`{"manifest":` + canvasTestManifest + `}`, `{"baseRevision":null,"manifest":` + canvasTestManifest + `}`,
		`{"baseRevision":"0","manifest":` + canvasTestManifest + `}`, `{"baseRevision":0.5,"manifest":` + canvasTestManifest + `}`,
		`{"baseRevision":0,"manifest":`,
	} {
		response := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, canvasTestPath, request)
		assert.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	}
	wrongType := httptest.NewRequest(http.MethodPut, canvasTestPath, strings.NewReader(`{"baseRevision":0,"manifest":`+canvasTestManifest+`}`))
	wrongType.Header.Set("Authorization", "Bearer "+token)
	wrongType.Header.Set("Content-Type", "text/plain")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, wrongType)
	assert.Equal(t, http.StatusBadRequest, response.Code)
	for _, route := range []string{canvasTestPath, canvasTestFiles + "anything"} {
		for _, method := range []string{http.MethodGet, http.MethodPut} {
			response := executeVideoStudioWorkspaceRequest(t, router, "", method, route, "")
			assert.Equal(t, http.StatusUnauthorized, response.Code, "%s %s", method, route)
		}
	}
	// Numeric extent and an empty/no-active project selection are valid.
	m := canvasTestObject(t)
	m["active_project_id"] = nil
	canvasTestNode(m, 1)["extent"] = [][]float64{{-1000, -1000}, {1000, 1000}}
	saved := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, canvasTestPath, `{"baseRevision":0,"manifest":`+canvasTestRaw(t, m)+`}`)
	require.Equal(t, http.StatusOK, saved.Code, saved.Body.String())
	duplicateCreate := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, canvasTestPath, `{"baseRevision":0,"manifest":`+canvasTestManifest+`}`)
	assert.Equal(t, http.StatusConflict, duplicateCreate.Code)
	future := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, canvasTestPath, `{"baseRevision":100,"manifest":`+canvasTestManifest+`}`)
	assert.Equal(t, http.StatusConflict, future.Code)
}

func TestVideoWorkbenchCanvasCASRaceDoesNotRetryOrOverwrite(t *testing.T) {
	router, token, identity := setupVideoWorkbenchCanvasTest(t)
	seed := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, canvasTestPath, `{"baseRevision":0,"manifest":`+canvasTestManifest+`}`)
	require.Equal(t, http.StatusOK, seed.Code, seed.Body.String())
	winner := `{"version":1,"canvas":null,"assets":null,"imageLogs":[],"videoLogs":[],"workbenchCanvas":{"version":1,"active_project_id":null,"projects":[]},"winner":{"keep":true}}`
	attempts := 0
	require.NoError(t, model.DB.Callback().Update().Before("gorm:update").Register("canvas-test-race", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Model.(*model.StudioWorkspace); !ok {
			return
		}
		attempts++
		if attempts == 1 {
			// Simulate a competing writer after the handler's read but before CAS.
			result := tx.Session(&gorm.Session{NewDB: true}).Exec("UPDATE studio_workspaces SET revision = 2, manifest = ? WHERE user_id = ? AND revision = 1", winner, identity.UserID)
			require.NoError(t, result.Error)
			require.EqualValues(t, 1, result.RowsAffected)
		}
	}))
	t.Cleanup(func() { require.NoError(t, model.DB.Callback().Update().Remove("canvas-test-race")) })
	response := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, canvasTestPath, `{"baseRevision":1,"manifest":`+canvasTestManifest+`}`)
	assert.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	assert.Equal(t, 1, attempts, "CAS conflicts must not be retried")
	persisted, err := model.FindStudioWorkspace(identity.UserID)
	require.NoError(t, err)
	assert.Equal(t, int64(2), persisted.Revision)
	assert.JSONEq(t, winner, persisted.Manifest)
}

func TestVideoWorkbenchCanvasFileIntegrity(t *testing.T) {
	router, token, _ := setupVideoWorkbenchCanvasTest(t)
	for _, hash := range []string{"", "bad", strings.Repeat("z", 64), strings.Repeat("0", 64)} {
		request := httptest.NewRequest(http.MethodPut, canvasTestFiles+"bad", bytes.NewBufferString("bytes"))
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("X-Content-SHA256", hash)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		assert.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
		assert.Contains(t, response.Body.String(), "FILE_INVALID")
	}
	read := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodGet, canvasTestFiles+"bad", "")
	assert.Equal(t, http.StatusNotFound, read.Code)
}

func TestVideoWorkbenchCanvasLegacyValidationAndEmptyNamespace(t *testing.T) {
	router, token, _ := setupVideoWorkbenchCanvasTest(t)
	for _, raw := range []string{"null", "{}", `{"version":1,"active_project_id":null,"projects":null}`} {
		manifest := `{"version":1,"canvas":null,"assets":null,"imageLogs":[],"videoLogs":[],"workbenchCanvas":` + raw + `}`
		response := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, "/storage/workspace", `{"baseRevision":0,"manifest":`+manifest+`}`)
		assert.Equal(t, http.StatusBadRequest, response.Code)
	}
	saved := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, "/storage/workspace", `{"baseRevision":0,"manifest":{"version":1,"canvas":null,"assets":null,"imageLogs":[],"videoLogs":[]}}`)
	require.Equal(t, http.StatusOK, saved.Code)
	read := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodGet, canvasTestPath, "")
	revision, manifest := canvasTestSnapshot(t, read.Body.Bytes())
	assert.Equal(t, int64(1), revision)
	assert.JSONEq(t, `{"version":1,"active_project_id":null,"projects":[]}`, string(manifest))
	// A namespace supplied by a newer legacy client is validated and accepted.
	body := fmt.Sprintf(`{"baseRevision":1,"manifest":{"version":1,"canvas":null,"assets":null,"imageLogs":[],"videoLogs":[],"workbenchCanvas":%s}}`, canvasTestManifest)
	saved = executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, "/storage/workspace", body)
	require.Equal(t, http.StatusOK, saved.Code, saved.Body.String())
}
