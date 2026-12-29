package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/SchemaBio/ZhiJi/server/internal/workflow"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func presetEntry(base workflow.Entry, p model.PipelinePreset) workflow.Entry {
	base.ID, base.Name, base.Description = p.ID, p.Name, p.Description
	base.Status, base.IsBuiltin, base.Version = p.Status, false, fmt.Sprintf("v%d", p.Revision)
	return base
}

func (h *TemplateHandler) SavePreset(c *gin.Context) {
	if !hasBusinessPermission(c, h.deps, "pipelines.manage") {
		return
	}
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	var input struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		BaseID      string `json:"base_pipeline_id"`
		Status      string `json:"status"`
		Version     string `json:"version"`
		BED         string `json:"bed_asset_id"`
		Baseline    string `json:"cnv_baseline_id"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	if c.ShouldBindJSON(&input) != nil {
		response.ErrorBadRequest(c, "invalid pipeline")
		return
	}
	row := model.PipelinePreset{Name: strings.TrimSpace(input.Name), Description: strings.TrimSpace(input.Description), BaseID: input.BaseID, Status: firstNonEmpty(input.Status, "active"), Revision: 1}
	row.NameKey = strings.ToLower(row.Name)
	base, ok := workflow.Lookup(row.BaseID)
	if !ok || base.ID != row.BaseID || base.Planned || input.BED != "" || input.Baseline != "" || row.Name == "" || !validResourceText(row.Name, 200) || !validResourceText(row.Description, 4000) || (row.Status != "active" && row.Status != "inactive") {
		response.ErrorBadRequest(c, "invalid pipeline fields or unsupported base workflow")
		return
	}
	h.checkResources(&base)
	if row.Status == "active" && !base.ResourceAvailable {
		response.ErrorBadRequest(c, base.ResourceError)
		return
	}
	if c.Request.Method == http.MethodPost {
		row.ID = uuid.NewString()
		if err := db.Create(&row).Error; err != nil {
			resourceError(c, err)
			return
		}
		response.SuccessCreated(c, presetEntry(base, row))
		return
	}
	var old model.PipelinePreset
	if err := db.First(&old, "id = ?", c.Param("id")).Error; err != nil {
		resourceError(c, err)
		return
	}
	row.ID = old.ID
	row.Revision = old.Revision + 1
	if input.Version != fmt.Sprintf("v%d", old.Revision) {
		response.ErrorConflict(c, "pipeline changed, reload and try again")
		return
	}
	result := db.Model(&row).Where("revision = ?", old.Revision).Select("BaseID", "Name", "NameKey", "Description", "Status", "Revision", "UpdatedAt").Updates(&row)
	if result.Error != nil {
		resourceError(c, result.Error)
		return
	}
	if result.RowsAffected == 0 {
		response.ErrorConflict(c, "pipeline changed, reload and try again")
		return
	}
	response.Success(c, presetEntry(base, row))
}

func (h *TemplateHandler) DeletePreset(c *gin.Context) {
	if !hasBusinessPermission(c, h.deps, "pipelines.manage") {
		return
	}
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	result := db.Where("id = ?", c.Param("id")).Delete(&model.PipelinePreset{})
	if result.Error != nil {
		resourceError(c, result.Error)
		return
	}
	if result.RowsAffected == 0 {
		response.ErrorNotFound(c, "pipeline not found")
		return
	}
	response.Success(c, gin.H{"deleted": true})
}

func resolveSubmissionPipeline(db *gorm.DB, id string) (workflow.Entry, *model.PipelinePreset, error) {
	if entry, ok := workflow.Lookup(id); ok {
		return entry, nil, nil
	}
	var p model.PipelinePreset
	if err := db.First(&p, "id = ? AND status = ?", id, "active").Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return workflow.Entry{}, nil, invalidTask("unknown or disabled pipeline")
		}
		return workflow.Entry{}, nil, err
	}
	entry, ok := workflow.Lookup(p.BaseID)
	if !ok || entry.ID != p.BaseID {
		return workflow.Entry{}, nil, invalidTask("unsupported base workflow")
	}
	return entry, &p, nil
}

func taskPipelineDisplay(task *coremodel.Task) (string, string) {
	var p model.PipelinePreset
	if json.Unmarshal([]byte(task.PipelineSnapshotJSON), &p) == nil && p.ID != "" && p.BaseID == task.Pipeline {
		return p.ID, p.Name
	}
	if entry, ok := workflow.Lookup(task.Pipeline); ok && entry.ID == task.Pipeline {
		return entry.ID, entry.Name
	}
	return task.Pipeline, task.Pipeline
}
