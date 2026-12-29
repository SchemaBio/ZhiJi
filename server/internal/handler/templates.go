package handler

import (
	octapp "github.com/SchemaBio/Octopus/pkg/app"
	"github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/SchemaBio/ZhiJi/server/internal/service"
	"github.com/SchemaBio/ZhiJi/server/internal/workflow"
	"github.com/gin-gonic/gin"
)

// TemplateHandler exposes the ZhiJi somatic workflow and pipeline catalog.
type TemplateHandler struct {
	deps *octapp.CoreDeps
}

func NewTemplateHandler(deps *octapp.CoreDeps) *TemplateHandler {
	return &TemplateHandler{deps: deps}
}

func (h *TemplateHandler) ListTemplates(c *gin.Context) {
	entries := workflow.List()
	for i := range entries {
		h.checkResources(&entries[i])
	}
	response.Success(c, entries)
}

func (h *TemplateHandler) GetTemplate(c *gin.Context) {
	entry, ok := workflow.Lookup(c.Param("name"))
	if !ok {
		response.ErrorNotFound(c, "template not found")
		return
	}
	h.checkResources(&entry)
	response.Success(c, entry)
}

func (h *TemplateHandler) ListPipelines(c *gin.Context) {
	entries := workflow.List()
	byID := make(map[string]workflow.Entry)
	for i := range entries {
		h.checkResources(&entries[i])
		byID[entries[i].ID] = entries[i]
	}
	if !h.deps.Config.IsSaaS() && h.deps.DB != nil {
		var presets []model.PipelinePreset
		if err := h.deps.DB.WithContext(c.Request.Context()).Order("created_at DESC, id").Find(&presets).Error; err != nil {
			resourceError(c, err)
			return
		}
		for _, preset := range presets {
			if base, ok := byID[preset.BaseID]; ok {
				entries = append(entries, presetEntry(base, preset))
			}
		}
	}
	response.Success(c, entries)
}

func (h *TemplateHandler) GetPipeline(c *gin.Context) {
	entry, ok := workflow.Lookup(c.Param("id"))
	if !ok && !h.deps.Config.IsSaaS() && h.deps.DB != nil {
		var preset model.PipelinePreset
		if err := h.deps.DB.WithContext(c.Request.Context()).First(&preset, "id = ?", c.Param("id")).Error; err != nil {
			resourceError(c, err)
			return
		}
		if base, found := workflow.Lookup(preset.BaseID); found {
			h.checkResources(&base)
			response.Success(c, presetEntry(base, preset))
			return
		}
	}
	if !ok {
		response.ErrorNotFound(c, "pipeline not found")
		return
	}
	h.checkResources(&entry)
	response.Success(c, entry)
}

func taskExecutor(deps *octapp.CoreDeps) coremodel.ExecutorType {
	return coremodel.ExecutorType(firstNonEmpty(deps.Config.Task.DefaultExecutor, "local"))
}

func (h *TemplateHandler) checkResources(entry *workflow.Entry) {
	if entry.Planned || h.deps.Config.IsSaaS() {
		return
	}
	if _, _, err := service.ResolveWorkflowPaths(h.deps.Config, *entry, taskExecutor(h.deps)); err != nil {
		entry.ResourceAvailable = false
		entry.ResourceError = err.Error()
	}
}
