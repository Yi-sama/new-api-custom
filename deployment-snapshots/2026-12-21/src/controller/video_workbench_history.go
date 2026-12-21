package controller

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type videoWorkbenchConversation struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	JobIDs    []string `json:"job_ids"`
	CreatedAt int64    `json:"created_at"`
	UpdatedAt int64    `json:"updated_at"`
}

type videoWorkbenchHistory struct {
	Version       int                          `json:"version"`
	Conversations []videoWorkbenchConversation `json:"conversations"`
	HiddenJobIDs  []string                     `json:"hidden_job_ids"`
}

func videoWorkbenchHistoryJobs(userID int, history videoWorkbenchHistory) ([]model.StudioJob, error) {
	if history.Version != 1 || history.Conversations == nil || history.HiddenJobIDs == nil {
		return nil, errors.New("invalid conversation history")
	}
	ids, conversations := map[string]bool{}, map[string]bool{}
	for _, conversation := range history.Conversations {
		if strings.TrimSpace(conversation.ID) == "" || conversations[conversation.ID] ||
			strings.TrimSpace(conversation.Title) == "" || len(conversation.JobIDs) == 0 ||
			conversation.CreatedAt < 0 || conversation.UpdatedAt < 0 {
			return nil, errors.New("invalid conversation")
		}
		conversations[conversation.ID] = true
		seen := map[string]bool{}
		for _, id := range conversation.JobIDs {
			if id == "" || seen[id] {
				return nil, errors.New("invalid conversation task")
			}
			seen[id], ids[id] = true, true
		}
	}
	for _, id := range history.HiddenJobIDs {
		if id == "" {
			return nil, errors.New("invalid hidden task")
		}
		ids[id] = true
	}
	keys := make([]string, 0, len(ids))
	for id := range ids {
		keys = append(keys, id)
	}
	jobs := make([]model.StudioJob, 0)
	if len(keys) == 0 {
		return jobs, nil
	}
	err := model.DB.Where("user_id = ? AND kind = ? AND id IN ?", userID, "video", keys).Find(&jobs).Error
	if err != nil {
		return nil, err
	}
	if len(jobs) != len(keys) {
		return nil, errors.New("conversation references an unavailable task")
	}
	return jobs, nil
}

func GetVideoWorkbenchHistory(c *gin.Context) {
	workspace, err := model.FindStudioWorkspace(c.GetInt("id"))
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		videoStudioWorkspaceError(c, http.StatusInternalServerError, "HISTORY_READ_FAILED", "could not load conversations")
		return
	}
	revision := int64(0)
	history := videoWorkbenchHistory{Version: 1, Conversations: []videoWorkbenchConversation{}, HiddenJobIDs: []string{}}
	if err == nil {
		revision = workspace.Revision
		var fields map[string]json.RawMessage
		if err := common.UnmarshalJsonStr(workspace.Manifest, &fields); err != nil {
			videoStudioWorkspaceError(c, http.StatusInternalServerError, "HISTORY_READ_FAILED", "could not read saved workspace")
			return
		}
		if raw, exists := fields["videoWorkbench"]; exists {
			if err := common.Unmarshal(raw, &history); err != nil {
				videoStudioWorkspaceError(c, http.StatusInternalServerError, "HISTORY_READ_FAILED", "could not read saved conversations")
				return
			}
		}
	}
	jobs, err := videoWorkbenchHistoryJobs(c.GetInt("id"), history)
	if err != nil {
		videoStudioWorkspaceError(c, http.StatusInternalServerError, "HISTORY_READ_FAILED", "could not read conversation tasks")
		return
	}
	// Presentation-only filtering; never rewrite saved legacy/unknown history.
	history, jobs = videoWorkbenchHistoryWithoutCanvas(history, jobs)
	common.ApiSuccess(c, gin.H{"revision": revision, "manifest": history, "jobs": studioJobResponses(jobs)})
}

func PutVideoWorkbenchHistory(c *gin.Context) {
	defer common.CleanupBodyStorage(c)
	var request struct {
		BaseRevision *int64                `json:"baseRevision"`
		Manifest     videoWorkbenchHistory `json:"manifest"`
	}
	if !strings.HasPrefix(c.GetHeader("Content-Type"), "application/json") {
		videoStudioWorkspaceError(c, http.StatusBadRequest, "HISTORY_INVALID", "conversation history must be JSON")
		return
	}
	if err := common.UnmarshalBodyReusable(c, &request); err != nil || request.BaseRevision == nil || *request.BaseRevision < 0 {
		videoStudioWorkspaceError(c, http.StatusBadRequest, "HISTORY_INVALID", "conversation history and base revision are required")
		return
	}
	jobs, err := videoWorkbenchHistoryJobs(c.GetInt("id"), request.Manifest)
	if err != nil {
		videoStudioWorkspaceError(c, http.StatusBadRequest, "HISTORY_INVALID", err.Error())
		return
	}
	if err := validateWorkbenchHistorySources(jobs); err != nil {
		videoStudioWorkspaceError(c, http.StatusBadRequest, "HISTORY_INVALID", err.Error())
		return
	}
	workspace, err := model.FindStudioWorkspace(c.GetInt("id"))
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		videoStudioWorkspaceError(c, http.StatusInternalServerError, "HISTORY_READ_FAILED", "could not load workspace")
		return
	}
	revision := int64(0)
	fields := map[string]json.RawMessage{
		"version": json.RawMessage("1"), "canvas": json.RawMessage("null"), "assets": json.RawMessage("null"),
		"imageLogs": json.RawMessage("[]"), "videoLogs": json.RawMessage("[]"),
	}
	if err == nil {
		revision = workspace.Revision
		if err := common.UnmarshalJsonStr(workspace.Manifest, &fields); err != nil {
			videoStudioWorkspaceError(c, http.StatusInternalServerError, "HISTORY_READ_FAILED", "could not read saved workspace")
			return
		}
	}
	if revision != *request.BaseRevision {
		videoStudioWorkspaceError(c, http.StatusConflict, "HISTORY_CONFLICT", "conversations changed; refresh before saving")
		return
	}
	fields["videoWorkbench"], err = common.Marshal(request.Manifest)
	if err != nil {
		videoStudioWorkspaceError(c, http.StatusBadRequest, "HISTORY_INVALID", "invalid conversation history")
		return
	}
	raw, err := common.Marshal(fields)
	if err != nil {
		videoStudioWorkspaceError(c, http.StatusInternalServerError, "HISTORY_WRITE_FAILED", "could not encode workspace")
		return
	}
	saved, ok, err := model.SaveStudioWorkspace(c.GetInt("id"), revision, string(raw))
	if err != nil {
		videoStudioWorkspaceError(c, http.StatusInternalServerError, "HISTORY_WRITE_FAILED", "could not save conversations")
		return
	}
	if !ok {
		videoStudioWorkspaceError(c, http.StatusConflict, "HISTORY_CONFLICT", "conversations changed; refresh before saving")
		return
	}
	common.ApiSuccess(c, gin.H{"revision": saved.Revision, "manifest": request.Manifest, "jobs": jobs})
}
