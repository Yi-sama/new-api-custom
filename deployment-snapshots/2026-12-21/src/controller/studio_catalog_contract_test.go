package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudioCatalogRevocationDuringQueue(t *testing.T) {
	router, token, userID := setupStudioJobsTest(t)
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer upstream.Close()
	const name = "gpt-image-1"
	createStudioJobChannel(t, upstream.URL, name, constant.ChannelTypeOpenAI)
	before, err := model.GetUserQuota(userID, false)
	require.NoError(t, err)
	require.NoError(t, validateStudioJobModel("default", "default", name, "image"))
	require.Error(t, validateStudioJobModel("default", "default", name, "video"))
	require.Error(t, validateStudioJobModel("default", "unauthorized", name, "image"))
	job, resp := submitStudioJobTest(t, router, token, common.GetUUID(), "/jobs/images/generations",
		`{"model":"gpt-image-1","prompt":"fixture","n":1,"size":"1024x1024"}`)
	require.Equal(t, http.StatusAccepted, resp.Code, resp.Body.String())
	require.NotEmpty(t, job.ID)
	change := model.DB.Model(&model.Ability{}).Where("model = ?", name).Update("enabled", false)
	require.NoError(t, change.Error)
	require.EqualValues(t, 1, change.RowsAffected)
	groups, err := service.GetVideoStudioCatalog("default")
	require.NoError(t, err)
	require.NotNil(t, groups)
	require.Empty(t, groups)
	require.Error(t, validateStudioJobModel("default", "default", name, "image"))
	require.NoError(t, runVideoStudioJobs(context.Background(), "revoked-model-fixture"))
	saved, err := model.FindStudioJob(userID, job.ID)
	require.NoError(t, err)
	assert.Equal(t, model.StudioJobFailed, saved.Status)
	assert.Zero(t, calls.Load())
	after, err := model.GetUserQuota(userID, false)
	require.NoError(t, err)
	assert.Equal(t, before, after)
}
