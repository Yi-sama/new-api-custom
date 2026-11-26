package controller

import (
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProductionWorkbenchLibraryUsesExistingJobContracts(t *testing.T) {
	router, token, userID := setupStudioJobsTest(t)
	jobs := []model.StudioJob{
		{ID: "owned-image", UserID: userID, RequestID: uuid.NewString(), Kind: "image",
			Model: "Midjourney-\u5168\u7cfb\u5217", Status: model.StudioJobSucceeded,
			Prompt: "image fixture", CreatedAt: 10, UpdatedAt: 11},
		{ID: "owned-video", UserID: userID, RequestID: uuid.NewString(), Kind: "video",
			Model: "sora-2", Status: model.StudioJobSucceeded, Prompt: "video fixture", CreatedAt: 20, UpdatedAt: 21},
		{ID: "foreign-image", UserID: userID + 100, RequestID: uuid.NewString(), Kind: "image",
			Model: "gpt-image-1", Status: model.StudioJobSucceeded, CreatedAt: 30},
	}
	require.NoError(t, model.DB.Create(&jobs).Error)
	var before []model.StudioJob
	require.NoError(t, model.DB.Order("id").Find(&before).Error)
	quotaBefore, err := model.GetUserQuota(userID, false)
	require.NoError(t, err)
	for _, job := range jobs[:2] {
		response := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodGet,
			"/jobs?kind="+job.Kind+"&p=1&page_size=20", "")
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var list struct {
			Success bool `json:"success"`
			Data    struct {
				Items []model.StudioJob `json:"items"`
				Total int64             `json:"total"`
			} `json:"data"`
		}
		require.NoError(t, common.Unmarshal(response.Body.Bytes(), &list))
		assert.True(t, list.Success)
		assert.EqualValues(t, 1, list.Data.Total)
		require.Len(t, list.Data.Items, 1)
		assert.Equal(t, job.ID, list.Data.Items[0].ID)
		assert.Equal(t, job.Model, list.Data.Items[0].Model)
		detail := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodGet, "/jobs/"+job.ID, "")
		require.Equal(t, http.StatusOK, detail.Code, detail.Body.String())
		assert.Contains(t, detail.Body.String(), `"prompt":"`+job.Prompt+`"`)
		lookup := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodGet,
			"/jobs?request_id="+job.RequestID, "")
		require.Equal(t, http.StatusOK, lookup.Code, lookup.Body.String())
		assert.Contains(t, lookup.Body.String(), `"id":"`+job.ID+`"`)
	}
	for _, suffix := range []string{"", "/result", "/assets/0"} {
		denied := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodGet, "/jobs/foreign-image"+suffix, "")
		assert.Equal(t, http.StatusNotFound, denied.Code)
	}
	foreignLookup := executeVideoStudioWorkspaceRequest(t, router, token, http.MethodGet,
		"/jobs?request_id="+jobs[2].RequestID, "")
	require.Equal(t, http.StatusOK, foreignLookup.Code, foreignLookup.Body.String())
	assert.JSONEq(t, `{"success":true,"message":"","data":{"items":[],"total":0}}`, foreignLookup.Body.String())
	quotaAfter, err := model.GetUserQuota(userID, false)
	require.NoError(t, err)
	assert.Equal(t, quotaBefore, quotaAfter, "Library reads must not charge the account")
	var after []model.StudioJob
	require.NoError(t, model.DB.Order("id").Find(&after).Error)
	assert.Equal(t, before, after, "Library reads must not mutate or submit jobs")
}
