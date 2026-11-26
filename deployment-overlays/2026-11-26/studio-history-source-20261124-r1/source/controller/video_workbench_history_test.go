package controller

import (
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVideoWorkbenchHistoryPersistenceAndIsolation(t *testing.T) {
	router, token, identity, _ := setupVideoStudioWorkspaceTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.StudioJob{}))
	router.GET("/workbench/history", GetVideoWorkbenchHistory)
	router.PUT("/workbench/history", PutVideoWorkbenchHistory)
	for _, job := range []model.StudioJob{
		{ID: "turn-one", UserID: identity.UserID, RequestID: "one", Kind: "video", Prompt: "first prompt", Model: "model-a", Status: model.StudioJobSucceeded},
		{ID: "turn-two", UserID: identity.UserID, RequestID: "two", Kind: "video", Prompt: "second prompt", Model: "model-b", Status: model.StudioJobFailed},
		{ID: "foreign", UserID: identity.UserID + 1, RequestID: "other", Kind: "video", Status: model.StudioJobSucceeded},
	} {
		require.NoError(t, model.DB.Create(&job).Error)
	}
	workspace := `{"version":1,"canvas":{"projects":[{"id":"keep-canvas"}]},"assets":null,"imageLogs":[{"id":"keep-image"}],"videoLogs":[],"promptSkills":[]}`
	seed := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, "/storage/workspace", `{"baseRevision":0,"manifest":`+workspace+`}`)
	require.Equal(t, http.StatusOK, seed.Code, seed.Body.String())
	read := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodGet, "/workbench/history", "")
	require.Equal(t, http.StatusOK, read.Code, read.Body.String())
	assert.Contains(t, read.Body.String(), `"conversations":[]`)
	history := `{"version":1,"conversations":[{"id":"original","title":"Original","job_ids":["turn-one","turn-two"],"created_at":1,"updated_at":2},{"id":"branch","title":"Original (2)","job_ids":["turn-one","turn-two"],"created_at":3,"updated_at":3}],"hidden_job_ids":["turn-one","turn-two"]}`
	saved := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, "/workbench/history", `{"baseRevision":1,"manifest":`+history+`}`)
	require.Equal(t, http.StatusOK, saved.Code, saved.Body.String())
	assert.Contains(t, saved.Body.String(), `"revision":2`)
	read = executeVideoStudioWorkspaceRequest(t, router, token, http.MethodGet, "/workbench/history", "")
	assert.Contains(t, read.Body.String(), `"title":"Original (2)"`)
	assert.Contains(t, read.Body.String(), `"prompt":"second prompt"`)
	assert.NotContains(t, read.Body.String(), `"id":"foreign"`)
	var fields map[string]any
	persisted, err := model.FindStudioWorkspace(identity.UserID)
	require.NoError(t, err)
	require.NoError(t, common.UnmarshalJsonStr(persisted.Manifest, &fields))
	assert.Equal(t, map[string]any{"projects": []any{map[string]any{"id": "keep-canvas"}}}, fields["canvas"])
	assert.Equal(t, []any{map[string]any{"id": "keep-image"}}, fields["imageLogs"])
	conflict := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, "/workbench/history", `{"baseRevision":1,"manifest":`+history+`}`)
	assert.Equal(t, http.StatusConflict, conflict.Code)
	foreign := `{"version":1,"conversations":[{"id":"attack","title":"Other user","job_ids":["foreign"],"created_at":1,"updated_at":1}],"hidden_job_ids":[]}`
	rejected := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, "/workbench/history", `{"baseRevision":2,"manifest":`+foreign+`}`)
	assert.Equal(t, http.StatusBadRequest, rejected.Code)
	unauthenticated := executeVideoStudioWorkspaceRequest(t, router, "", http.MethodGet, "/workbench/history", "")
	assert.Equal(t, http.StatusUnauthorized, unauthenticated.Code)
	oldClient := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, "/storage/workspace", `{"baseRevision":2,"manifest":`+workspace+`}`)
	require.Equal(t, http.StatusOK, oldClient.Code, oldClient.Body.String())
	read = executeVideoStudioWorkspaceRequest(t, router, token, http.MethodGet, "/workbench/history", "")
	assert.Contains(t, read.Body.String(), `"title":"Original (2)"`, "Older canvas clients must not erase conversations")
	removed := `{"version":1,"conversations":[],"hidden_job_ids":["turn-one","turn-two"]}`
	deleted := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodPut, "/workbench/history", `{"baseRevision":3,"manifest":`+removed+`}`)
	require.Equal(t, http.StatusOK, deleted.Code, deleted.Body.String())
	read = executeVideoStudioWorkspaceRequest(t, router, token, http.MethodGet, "/workbench/history", "")
	assert.Contains(t, read.Body.String(), `"conversations":[]`)
	var count int64
	require.NoError(t, model.DB.Model(&model.StudioJob{}).Count(&count).Error)
	assert.Equal(t, int64(3), count, "Copy and deletion must not create, submit or delete generation tasks")
	original, err := model.FindStudioJob(identity.UserID, "turn-one")
	require.NoError(t, err)
	assert.Equal(t, model.StudioJobSucceeded, original.Status)
}
