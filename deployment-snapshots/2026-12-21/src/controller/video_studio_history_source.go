package controller

import (
	"errors"
	"math"
	"net/http"
	"net/url"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func hasStudioSourceParameter(value any) bool {
	switch value := value.(type) {
	case map[string]any:
		for key, nested := range value {
			if key == model.StudioSourceParameter || hasStudioSourceParameter(nested) {
				return true
			}
		}
	case []any:
		for _, nested := range value {
			if hasStudioSourceParameter(nested) {
				return true
			}
		}
	}
	return false
}

func validateWorkbenchHistorySources(jobs []model.StudioJob) error {
	for _, job := range jobs {
		if model.StudioJobSource(&job) == "canvas" {
			return errors.New("canvas tasks cannot become workbench conversations")
		}
	}
	return nil
}

func videoWorkbenchHistoryWithoutCanvas(history videoWorkbenchHistory, jobs []model.StudioJob) (videoWorkbenchHistory, []model.StudioJob) {
	canvas := make(map[string]bool)
	visible := make([]model.StudioJob, 0, len(jobs))
	for _, job := range jobs {
		if model.StudioJobSource(&job) == "canvas" {
			canvas[job.ID] = true
		} else {
			visible = append(visible, job)
		}
	}
	conversations := make([]videoWorkbenchConversation, 0, len(history.Conversations))
	for _, conversation := range history.Conversations {
		ids := make([]string, 0, len(conversation.JobIDs))
		for _, id := range conversation.JobIDs {
			if !canvas[id] {
				ids = append(ids, id)
			}
		}
		if len(ids) > 0 {
			conversation.JobIDs = ids
			conversations = append(conversations, conversation)
		}
	}
	hidden := make([]string, 0, len(history.HiddenJobIDs))
	for _, id := range history.HiddenJobIDs {
		if !canvas[id] {
			hidden = append(hidden, id)
		}
	}
	history.Conversations, history.HiddenJobIDs = conversations, hidden
	return history, visible
}

func studioSubmissionSource(c *gin.Context) string {
	if source := c.GetHeader("X-Studio-Source"); source != "" {
		return source
	}
	return "legacy"
}

func listStudioHistorySource(c *gin.Context) {
	values, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		studioJobError(c, http.StatusBadRequest, "invalid history query")
		return
	}
	for key, items := range values {
		switch key {
		case "source", "kind", "status", "request_id", "p", "page_size", "ps", "size":
		default:
			studioJobError(c, http.StatusBadRequest, "unsupported scoped history parameter: "+key)
			return
		}
		if len(items) != 1 || items[0] == "" {
			studioJobError(c, http.StatusBadRequest, "invalid scoped history parameter: "+key)
			return
		}
	}
	source, kind, status := values.Get("source"), values.Get("kind"), values.Get("status")
	if (source != "" && source != "workbench" && source != "canvas" && source != "legacy") ||
		(kind != "" && kind != "video" && kind != "image") ||
		(status != "" && status != model.StudioJobSucceeded) {
		studioJobError(c, http.StatusBadRequest, "invalid history source, kind or status")
		return
	}
	page := &common.PageInfo{Page: 1, PageSize: common.ItemsPerPage}
	pageSizeSeen := false
	for _, key := range []string{"p", "page_size", "ps", "size"} {
		if value, exists := values[key]; exists {
			number, err := strconv.Atoi(value[0])
			if err != nil || number < 1 || (key != "p" && (number > 100 || pageSizeSeen)) {
				studioJobError(c, http.StatusBadRequest, "invalid scoped history page")
				return
			}
			if key == "p" {
				page.Page = number
			} else {
				page.PageSize, pageSizeSeen = number, true
			}
		}
	}
	if page.Page-1 > math.MaxInt/page.PageSize {
		studioJobError(c, http.StatusBadRequest, "invalid scoped history offset")
		return
	}
	requestID := values.Get("request_id")
	if requestID != "" {
		id, err := uuid.Parse(requestID)
		if err != nil {
			studioJobError(c, http.StatusBadRequest, "invalid request ID")
			return
		}
		requestID = id.String()
	}
	jobs, total, err := model.ListStudioJobsBySource(c.GetInt("id"), kind, source, status, requestID, page)
	if err != nil {
		studioJobError(c, http.StatusInternalServerError, "could not load jobs")
		return
	}
	data := gin.H{"items": studioJobResponses(jobs), "total": total}
	if source != "" {
		data["source"] = source
	}
	common.ApiSuccess(c, data)
}
