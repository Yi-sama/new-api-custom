package model

import (
	"errors"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

const StudioSourceParameter = "_studio_source"

// Only absence is legacy. Unknown markers are not reclassified or rewritten.
func StudioJobSource(job *StudioJob) string {
	if len(job.Parameters) == 0 || string(job.Parameters) == "null" {
		return "legacy"
	}
	var fields map[string]any
	if common.Unmarshal(job.Parameters, &fields) != nil {
		return ""
	}
	value, exists := fields[StudioSourceParameter]
	if !exists {
		return "legacy"
	}
	if source, ok := value.(string); ok && (source == "workbench" || source == "canvas") {
		return source
	}
	return ""
}

func studioHistorySourceQuery(db *gorm.DB, userID int, kind, source, status, requestID string) (*gorm.DB, error) {
	query := db.Model(&StudioJob{}).Where("user_id = ?", userID)
	if kind != "" {
		query = query.Where("kind = ?", kind)
	}
	if status != "" {
		query = query.Where("status = ?", status)
	}
	if requestID != "" {
		query = query.Where("request_id = ?", requestID)
	}
	if source == "" {
		return query, nil
	}
	var marker, absent string
	// Parameters is serializer:json TEXT, not a dialect-specific JSON column.
	// Unknown/null markers must not be silently treated as unmarked history.
	switch db.Dialector.Name() {
	case "sqlite":
		marker = "CASE WHEN json_valid(parameters) THEN CASE WHEN json_type(parameters, '$._studio_source') = 'text' THEN json_extract(parameters, '$._studio_source') END END"
		absent = "(parameters IS NULL OR CASE WHEN json_valid(parameters) THEN (json_type(parameters) = 'null' OR (json_type(parameters) = 'object' AND json_type(parameters, '$._studio_source') IS NULL)) ELSE 0 END)"
	case "mysql":
		// Byte comparison stays exact even under a case-insensitive DB collation.
		marker = "CAST((CASE WHEN JSON_VALID(parameters) THEN CASE WHEN JSON_TYPE(JSON_EXTRACT(parameters, '$._studio_source')) = 'STRING' THEN JSON_UNQUOTE(JSON_EXTRACT(parameters, '$._studio_source')) END END) AS BINARY)"
		absent = "(parameters IS NULL OR CASE WHEN JSON_VALID(parameters) THEN (JSON_TYPE(parameters) = 'NULL' OR (JSON_TYPE(parameters) = 'OBJECT' AND JSON_CONTAINS_PATH(parameters, 'one', '$._studio_source') = 0)) ELSE 0 END)"
	case "postgres":
		marker = "CASE WHEN jsonb_typeof(CAST(parameters AS jsonb)->'_studio_source') = 'string' THEN CAST(parameters AS jsonb)->>'_studio_source' END"
		absent = "(parameters IS NULL OR (jsonb_typeof(CAST(parameters AS jsonb)) IN ('object', 'null') AND NOT jsonb_exists(CAST(parameters AS jsonb), '_studio_source')))"
	default:
		return nil, errors.New("unsupported studio history dialect")
	}
	if source == "legacy" {
		query = query.Where(absent)
	} else {
		query = query.Where(marker+" = ?", source)
	}
	return query, nil
}

func ListStudioJobsBySource(userID int, kind, source, status, requestID string, page *common.PageInfo) ([]StudioJob, int64, error) {
	query, err := studioHistorySourceQuery(DB, userID, kind, source, status, requestID)
	if err != nil {
		return nil, 0, err
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	jobs := make([]StudioJob, 0)
	err = query.Order("created_at desc, id desc").Offset(page.GetStartIdx()).Limit(page.GetPageSize()).Find(&jobs).Error
	return jobs, total, err
}
