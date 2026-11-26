package controller

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type videoWorkbenchCanvasPoint struct {
	X *float64 `json:"x"`
	Y *float64 `json:"y"`
}

type videoWorkbenchCanvasViewport struct {
	videoWorkbenchCanvasPoint
	Zoom *float64 `json:"zoom"`
}

type videoWorkbenchCanvasContent struct {
	Kind       *string         `json:"kind,omitempty"`
	Title      *string         `json:"title"`
	Text       string          `json:"text,omitempty"`
	Category   string          `json:"category,omitempty"`
	StorageKey string          `json:"storage_key,omitempty"`
	MIME       string          `json:"mime,omitempty"`
	Filename   string          `json:"filename,omitempty"`
	JobID      string          `json:"job_id,omitempty"`
	AssetIndex json.RawMessage `json:"asset_index,omitempty"`
	Format     *string         `json:"format,omitempty"`
	Bold       bool            `json:"bold,omitempty"`
	Italic     bool            `json:"italic,omitempty"`
	Generation json.RawMessage `json:"generation,omitempty"`
}

type videoWorkbenchCanvasNode struct {
	ID         string                       `json:"id"`
	Type       string                       `json:"type"`
	Position   videoWorkbenchCanvasPoint    `json:"position"`
	Data       *videoWorkbenchCanvasContent `json:"data"`
	ParentID   string                       `json:"parentId,omitempty"`
	DragHandle string                       `json:"dragHandle,omitempty"`
	Extent     json.RawMessage              `json:"extent,omitempty"`
	Style      *struct {
		Width  *float64 `json:"width,omitempty"`
		Height *float64 `json:"height,omitempty"`
	} `json:"style,omitempty"`
}

type videoWorkbenchCanvasEdge struct {
	ID           string `json:"id"`
	Source       string `json:"source"`
	Target       string `json:"target"`
	SourceHandle string `json:"sourceHandle,omitempty"`
	TargetHandle string `json:"targetHandle,omitempty"`
	Type         string `json:"type,omitempty"`
	Animated     bool   `json:"animated,omitempty"`
	Label        string `json:"label,omitempty"`
}

type videoWorkbenchCanvas struct {
	Version         int             `json:"version"`
	ActiveProjectID json.RawMessage `json:"active_project_id"`
	Projects        []struct {
		ID       string                       `json:"id"`
		Title    *string                      `json:"title"`
		Nodes    []videoWorkbenchCanvasNode   `json:"nodes"`
		Edges    []videoWorkbenchCanvasEdge   `json:"edges"`
		Viewport videoWorkbenchCanvasViewport `json:"viewport"`
		Views    []struct {
			ID       string                       `json:"id"`
			Name     *string                      `json:"name"`
			Viewport videoWorkbenchCanvasViewport `json:"viewport"`
		} `json:"views"`
		Assets []struct {
			ID         string          `json:"id"`
			Category   string          `json:"category"`
			Kind       string          `json:"kind"`
			Title      *string         `json:"title"`
			Text       string          `json:"text,omitempty"`
			StorageKey string          `json:"storage_key,omitempty"`
			MIME       string          `json:"mime,omitempty"`
			Filename   string          `json:"filename,omitempty"`
			JobID      string          `json:"job_id,omitempty"`
			AssetIndex json.RawMessage `json:"asset_index,omitempty"`
			Format     *string         `json:"format,omitempty"`
			Bold       bool            `json:"bold,omitempty"`
			Italic     bool            `json:"italic,omitempty"`
		} `json:"assets"`
	} `json:"projects"`
}

func videoWorkbenchCanvasFinite(value *float64) bool {
	return value != nil && !math.IsNaN(*value) && !math.IsInf(*value, 0)
}

func (p videoWorkbenchCanvasPoint) valid() bool {
	return videoWorkbenchCanvasFinite(p.X) && videoWorkbenchCanvasFinite(p.Y)
}

func (v videoWorkbenchCanvasViewport) valid() bool {
	return v.videoWorkbenchCanvasPoint.valid() && videoWorkbenchCanvasFinite(v.Zoom) && *v.Zoom > 0
}

func videoWorkbenchCanvasKind(kind string) bool {
	return kind == "text" || kind == "image" || kind == "video" || kind == "audio"
}

func videoWorkbenchCanvasCategory(category string) bool {
	switch category {
	case "", "script", "character", "scene", "prop", "audio":
		return true
	}
	return false
}

func videoWorkbenchCanvasFormat(format *string) bool {
	if format == nil {
		return true
	}
	switch *format {
	case "body", "h1", "h2", "h3":
		return true
	}
	return false
}

func videoWorkbenchCanvasAssetIndex(raw json.RawMessage, kind string) bool {
	if len(raw) == 0 {
		return true
	}
	var index *int
	return kind == "image" && common.Unmarshal(raw, &index) == nil &&
		index != nil && *index >= 0 && *index <= 127
}

func videoWorkbenchCanvasGenerationString(raw json.RawMessage, limit int, nonempty bool) bool {
	if len(raw) == 0 {
		return true
	}
	var value *string
	if common.Unmarshal(raw, &value) != nil || value == nil || utf8.RuneCountInString(*value) > limit {
		return false
	}
	return !nonempty || strings.TrimSpace(*value) != ""
}

func validateVideoWorkbenchCanvasGeneration(raw json.RawMessage, kind string) bool {
	var generation map[string]json.RawMessage
	if common.Unmarshal(raw, &generation) != nil || generation == nil {
		return false
	}
	for field := range generation {
		switch field {
		case "prompt", "model", "group", "parameters", "request_id", "status", "error":
		default:
			return false
		}
	}
	for _, field := range []string{"prompt", "model", "group", "parameters"} {
		if len(generation[field]) == 0 {
			return false
		}
	}
	if !videoWorkbenchCanvasGenerationString(generation["prompt"], 100000, false) ||
		!videoWorkbenchCanvasGenerationString(generation["model"], 256, false) ||
		!videoWorkbenchCanvasGenerationString(generation["group"], 256, false) ||
		!videoWorkbenchCanvasGenerationString(generation["request_id"], 256, true) ||
		!videoWorkbenchCanvasGenerationString(generation["error"], 4000, false) {
		return false
	}
	if len(generation["status"]) != 0 {
		var status string
		if common.Unmarshal(generation["status"], &status) != nil {
			return false
		}
		switch status {
		case "idle", "submitting", "unconfirmed", "queued", "submitted", "running",
			"in_progress", "succeeded", "failed", "uncertain", "rejected":
		default:
			return false
		}
	}
	var parameters map[string]any
	if common.Unmarshal(generation["parameters"], &parameters) != nil || parameters == nil {
		return false
	}
	// Keep field names and scalar types aligned with js/catalog.js videoParameters.
	// Image fields are limited to the existing studio/ImageRequest contract.
	for field, value := range parameters {
		switch field {
		case "seconds", "fps", "n":
			if (kind == "image") != (field == "n") {
				return false
			}
			number, ok := value.(float64)
			if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
				return false
			}
		case "resolution", "mode", "aspect_ratio", "size", "quality":
			if field == "mode" && kind != "video" {
				return false
			}
			if _, ok := value.(string); !ok {
				return false
			}
		case "generate_audio", "watermark":
			if _, ok := value.(bool); !ok || (field == "generate_audio" && kind != "video") {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func videoWorkbenchCanvasUnique(id string, seen map[string]bool) bool {
	if strings.TrimSpace(id) == "" || seen[id] {
		return false
	}
	seen[id] = true
	return true
}

func validateVideoWorkbenchCanvasExtent(node videoWorkbenchCanvasNode) bool {
	if len(node.Extent) == 0 || bytes.Equal(bytes.TrimSpace(node.Extent), []byte("null")) {
		return true
	}
	var parent string
	if common.Unmarshal(node.Extent, &parent) == nil {
		return parent == "parent" && node.ParentID != ""
	}
	var bounds [][]*float64
	if common.Unmarshal(node.Extent, &bounds) != nil || len(bounds) != 2 || len(bounds[0]) != 2 || len(bounds[1]) != 2 {
		return false
	}
	for _, point := range bounds {
		for _, value := range point {
			if !videoWorkbenchCanvasFinite(value) {
				return false
			}
		}
	}
	return *bounds[0][0] <= *bounds[1][0] && *bounds[0][1] <= *bounds[1][1]
}

// Validation returns references so both canvas and legacy workspace saves apply
// the same account-scoped storage and job ownership checks.
func validateVideoWorkbenchCanvasManifest(raw json.RawMessage) (map[string]struct{}, map[string]struct{}, error) {
	var manifest videoWorkbenchCanvas
	// common.DecodeJson does not expose DisallowUnknownFields.
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil || !json.Valid(raw) || manifest.Version != 1 ||
		len(manifest.ActiveProjectID) == 0 || manifest.Projects == nil {
		return nil, nil, errors.New("invalid canvas manifest")
	}
	var active *string
	if err := common.Unmarshal(manifest.ActiveProjectID, &active); err != nil {
		return nil, nil, errors.New("invalid active canvas project")
	}
	files, jobs := map[string]struct{}{}, map[string]struct{}{}
	collect := func(key, job string) {
		if key != "" {
			files[key] = struct{}{}
		}
		if job != "" {
			jobs[job] = struct{}{}
		}
	}
	projects := map[string]bool{}
	for _, project := range manifest.Projects {
		if !videoWorkbenchCanvasUnique(project.ID, projects) || project.Title == nil || project.Nodes == nil ||
			project.Edges == nil || project.Views == nil || project.Assets == nil || !project.Viewport.valid() {
			return nil, nil, errors.New("invalid canvas project")
		}
		nodeIDs, parents, nodeTypes := map[string]bool{}, map[string]string{}, map[string]string{}
		for _, node := range project.Nodes {
			if !videoWorkbenchCanvasUnique(node.ID, nodeIDs) || !node.Position.valid() || node.Data == nil || node.Data.Title == nil ||
				!videoWorkbenchCanvasCategory(node.Data.Category) ||
				!videoWorkbenchCanvasFormat(node.Data.Format) ||
				(node.DragHandle != "" && node.DragHandle != ".canvas-node-header") ||
				(node.Type != "studio" && node.Type != "group") ||
				(node.Type == "studio" && (node.Data.Kind == nil || !videoWorkbenchCanvasKind(*node.Data.Kind))) ||
				(node.Type == "group" && node.Data.Kind != nil) || !validateVideoWorkbenchCanvasExtent(node) {
				return nil, nil, errors.New("invalid canvas node")
			}
			if len(node.Data.Generation) != 0 && (node.Type != "studio" || node.Data.Kind == nil ||
				(*node.Data.Kind != "video" && *node.Data.Kind != "image") ||
				!validateVideoWorkbenchCanvasGeneration(node.Data.Generation, *node.Data.Kind)) {
				return nil, nil, errors.New("invalid canvas node generation")
			}
			if len(node.Data.AssetIndex) != 0 && (node.Type != "studio" || node.Data.Kind == nil ||
				!videoWorkbenchCanvasAssetIndex(node.Data.AssetIndex, *node.Data.Kind)) {
				return nil, nil, errors.New("invalid canvas node asset_index")
			}
			if node.Style != nil {
				for _, dimension := range []*float64{node.Style.Width, node.Style.Height} {
					if dimension != nil && (!videoWorkbenchCanvasFinite(dimension) || *dimension <= 0) {
						return nil, nil, errors.New("invalid canvas node dimensions")
					}
				}
			}
			parents[node.ID] = node.ParentID
			nodeTypes[node.ID] = node.Type
			collect(node.Data.StorageKey, node.Data.JobID)
		}
		for id, parent := range parents {
			if parent != "" && (!nodeIDs[parent] || id == parent || nodeTypes[parent] != "group") {
				return nil, nil, errors.New("invalid canvas parent")
			}
		}
		// Iterative traversal avoids stack depth limits for deeply nested groups.
		state := map[string]uint8{}
		for id := range parents {
			path := []string{}
			for id != "" && state[id] != 2 {
				if state[id] == 1 {
					return nil, nil, errors.New("canvas parent cycle")
				}
				state[id] = 1
				path = append(path, id)
				id = parents[id]
			}
			for _, visited := range path {
				state[visited] = 2
			}
		}
		edges := map[string]bool{}
		pairs := map[[2]string]bool{}
		outgoing, indegree := map[string][]string{}, map[string]int{}
		for _, edge := range project.Edges {
			pair := [2]string{edge.Source, edge.Target}
			if !videoWorkbenchCanvasUnique(edge.ID, edges) || !nodeIDs[edge.Source] || !nodeIDs[edge.Target] ||
				edge.Source == edge.Target || pairs[pair] {
				return nil, nil, errors.New("invalid canvas edge")
			}
			pairs[pair] = true
			outgoing[edge.Source] = append(outgoing[edge.Source], edge.Target)
			indegree[edge.Target]++
		}
		pending := []string{}
		for id := range nodeIDs {
			if indegree[id] == 0 {
				pending = append(pending, id)
			}
		}
		visited := 0
		for len(pending) > 0 {
			id := pending[len(pending)-1]
			pending = pending[:len(pending)-1]
			visited++
			for _, target := range outgoing[id] {
				indegree[target]--
				if indegree[target] == 0 {
					pending = append(pending, target)
				}
			}
		}
		if visited != len(nodeIDs) {
			return nil, nil, errors.New("canvas workflow cycle")
		}
		views := map[string]bool{}
		for _, view := range project.Views {
			if !videoWorkbenchCanvasUnique(view.ID, views) || view.Name == nil || !view.Viewport.valid() {
				return nil, nil, errors.New("invalid canvas view")
			}
		}
		assets := map[string]bool{}
		for _, asset := range project.Assets {
			if !videoWorkbenchCanvasUnique(asset.ID, assets) || asset.Title == nil ||
				asset.Category == "" || !videoWorkbenchCanvasCategory(asset.Category) ||
				!videoWorkbenchCanvasKind(asset.Kind) || !videoWorkbenchCanvasFormat(asset.Format) ||
				!videoWorkbenchCanvasAssetIndex(asset.AssetIndex, asset.Kind) {
				return nil, nil, errors.New("invalid canvas asset")
			}
			collect(asset.StorageKey, asset.JobID)
		}
	}
	if active != nil && !projects[*active] {
		return nil, nil, errors.New("active canvas project does not exist")
	}
	return files, jobs, nil
}

func validateVideoWorkbenchCanvasJobs(userID int, jobs map[string]struct{}) error {
	for id := range jobs {
		if _, err := model.FindStudioJob(userID, id); err != nil {
			return err
		}
	}
	return nil
}

func GetVideoWorkbenchCanvas(c *gin.Context) {
	workspace, err := model.FindStudioWorkspace(c.GetInt("id"))
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		videoStudioWorkspaceError(c, http.StatusInternalServerError, "CANVAS_READ_FAILED", "could not load canvas")
		return
	}
	revision := int64(0)
	manifest := json.RawMessage(`{"version":1,"active_project_id":null,"projects":[]}`)
	if err == nil {
		revision = workspace.Revision
		var fields map[string]json.RawMessage
		if err := common.UnmarshalJsonStr(workspace.Manifest, &fields); err != nil || fields == nil {
			videoStudioWorkspaceError(c, http.StatusInternalServerError, "CANVAS_READ_FAILED", "could not read saved workspace")
			return
		}
		if raw, exists := fields["workbenchCanvas"]; exists {
			manifest = raw
		}
	}
	common.ApiSuccess(c, gin.H{"revision": revision, "manifest": manifest})
}

func PutVideoWorkbenchCanvas(c *gin.Context) {
	defer common.CleanupBodyStorage(c)
	var request struct {
		BaseRevision *int64          `json:"baseRevision"`
		Manifest     json.RawMessage `json:"manifest"`
	}
	if !strings.HasPrefix(c.GetHeader("Content-Type"), "application/json") {
		videoStudioWorkspaceError(c, http.StatusBadRequest, "CANVAS_INVALID", "canvas must be JSON")
		return
	}
	if err := common.UnmarshalBodyReusable(c, &request); err != nil {
		status := http.StatusBadRequest
		if common.IsRequestBodyTooLargeError(err) {
			status = http.StatusRequestEntityTooLarge
		}
		videoStudioWorkspaceError(c, status, "CANVAS_INVALID", "invalid canvas request")
		return
	}
	if request.BaseRevision == nil || *request.BaseRevision < 0 {
		videoStudioWorkspaceError(c, http.StatusBadRequest, "CANVAS_INVALID", "canvas and base revision are required")
		return
	}
	files, jobs, err := validateVideoWorkbenchCanvasManifest(request.Manifest)
	if err != nil {
		videoStudioWorkspaceError(c, http.StatusBadRequest, "CANVAS_INVALID", err.Error())
		return
	}
	for key := range files {
		digest := sha256.Sum256([]byte(key))
		if _, err := model.FindStudioWorkspaceFile(c.GetInt("id"), hex.EncodeToString(digest[:])); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				videoStudioWorkspaceError(c, http.StatusBadRequest, "CANVAS_INVALID", "canvas references a file that has not been uploaded")
			} else {
				videoStudioWorkspaceError(c, http.StatusInternalServerError, "CANVAS_READ_FAILED", "could not validate canvas files")
			}
			return
		}
	}
	if err := validateVideoWorkbenchCanvasJobs(c.GetInt("id"), jobs); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			videoStudioWorkspaceError(c, http.StatusBadRequest, "CANVAS_INVALID", "canvas references an unavailable task")
		} else {
			videoStudioWorkspaceError(c, http.StatusInternalServerError, "CANVAS_READ_FAILED", "could not validate canvas tasks")
		}
		return
	}
	workspace, err := model.FindStudioWorkspace(c.GetInt("id"))
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		videoStudioWorkspaceError(c, http.StatusInternalServerError, "CANVAS_READ_FAILED", "could not load workspace")
		return
	}
	revision := int64(0)
	fields := map[string]json.RawMessage{
		"version": json.RawMessage("1"), "canvas": json.RawMessage("null"), "assets": json.RawMessage("null"),
		"imageLogs": json.RawMessage("[]"), "videoLogs": json.RawMessage("[]"),
	}
	if err == nil {
		revision = workspace.Revision
		if err := common.UnmarshalJsonStr(workspace.Manifest, &fields); err != nil || fields == nil {
			videoStudioWorkspaceError(c, http.StatusInternalServerError, "CANVAS_READ_FAILED", "could not read saved workspace")
			return
		}
	}
	if revision != *request.BaseRevision {
		videoStudioWorkspaceError(c, http.StatusConflict, "CANVAS_CONFLICT", "canvas changed; refresh before saving")
		return
	}
	fields["workbenchCanvas"] = request.Manifest
	raw, err := common.Marshal(fields)
	if err != nil {
		videoStudioWorkspaceError(c, http.StatusInternalServerError, "CANVAS_WRITE_FAILED", "could not encode workspace")
		return
	}
	saved, ok, err := model.SaveStudioWorkspace(c.GetInt("id"), revision, string(raw))
	if err != nil {
		videoStudioWorkspaceError(c, http.StatusInternalServerError, "CANVAS_WRITE_FAILED", "could not save canvas")
		return
	}
	if !ok {
		videoStudioWorkspaceError(c, http.StatusConflict, "CANVAS_CONFLICT", "canvas changed; refresh before saving")
		return
	}
	common.ApiSuccess(c, gin.H{"revision": saved.Revision, "manifest": request.Manifest})
}
