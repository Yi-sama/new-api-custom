package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudioJobDetailReportsOnlyUpstreamProgress(t *testing.T) {
	router, token, userID := setupStudioJobsTest(t)
	for _, tc := range []struct {
		name, kind, data string
		progress         float64
		reported         bool
		taskStatus       model.TaskStatus
		foreignTask      bool
	}{
		{name: "video", kind: "video", data: `{"status":"in_progress","progress":42.5}`, progress: 42.5, reported: true},
		{name: "queued-upstream", kind: "video", taskStatus: model.TaskStatusQueued, data: `{"status":"queued","progress":20}`, progress: 20, reported: true},
		{name: "submitted-upstream", kind: "video", taskStatus: model.TaskStatusSubmitted, data: `{"status":"submitted","progress":5}`, progress: 5, reported: true},
		{name: "queued-local-default-only", kind: "video", taskStatus: model.TaskStatusQueued, data: `{"status":"queued"}`},
		{name: "async-image", kind: "image", data: `{"status":"IN_PROGRESS","progress":"67.25%"}`, progress: 67.25, reported: true},
		{name: "zero", kind: "video", data: `{"progress":0,"progress_source":"upstream"}`, reported: true},
		{name: "no-percent", kind: "video", data: `{"status":"in_progress"}`},
		{name: "estimated", kind: "video", data: `{"progress":87,"progress_source":"estimated"}`},
		{name: "empty", kind: "video", data: `{"progress":""}`},
		{name: "out-of-range", kind: "image", data: `{"progress":"101%"}`},
		{name: "normalized-wrapper", kind: "video", data: `{"code":"success","data":{"progress":"50%"}}`},
		{name: "terminal", kind: "video", data: `{"progress":100}`, taskStatus: model.TaskStatusSuccess},
		{name: "terminal-failure", kind: "video", data: `{"progress":100}`, taskStatus: model.TaskStatusFailure},
		{name: "other-account", kind: "video", data: `{"progress":81}`, foreignTask: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, owner := tc.taskStatus, userID
			if status == "" {
				status = model.TaskStatusInProgress
			}
			if tc.foreignTask {
				owner++
			}
			task := &model.Task{TaskID: "task-progress-" + tc.name, UserId: owner, Status: status, Progress: "50%", Data: []byte(tc.data)}
			require.NoError(t, model.DB.Create(task).Error)
			job := &model.StudioJob{
				ID: "studio_progress_" + tc.name, UserID: userID, RequestID: common.GetUUID(),
				TaskID: task.TaskID, Kind: tc.kind, Status: model.StudioJobSubmitted,
			}
			require.NoError(t, model.DB.Create(job).Error)

			req := httptest.NewRequest(http.MethodGet, "/jobs/"+job.ID, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			require.Equal(t, http.StatusOK, res.Code, res.Body.String())
			var reply struct {
				Data map[string]any `json:"data"`
			}
			require.NoError(t, common.Unmarshal(res.Body.Bytes(), &reply))
			assert.Equal(t, job.ID, reply.Data["id"])
			assert.Equal(t, job.Status, reply.Data["status"])
			if tc.reported {
				assert.Equal(t, tc.progress, reply.Data["progress"])
				assert.Equal(t, "upstream", reply.Data["progress_source"])
			} else {
				assert.NotContains(t, reply.Data, "progress")
				assert.NotContains(t, reply.Data, "progress_source")
			}
		})
	}
}
