package handler

import (
	octapp "github.com/SchemaBio/Octopus/pkg/app"
	"github.com/SchemaBio/Octopus/pkg/response"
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
	response.Success(c, workflow.List())
}

func (h *TemplateHandler) GetTemplate(c *gin.Context) {
	entry, ok := workflow.Lookup(c.Param("name"))
	if !ok {
		response.ErrorNotFound(c, "template not found")
		return
	}
	response.Success(c, entry)
}

func (h *TemplateHandler) ListPipelines(c *gin.Context) {
	response.Success(c, workflow.List())
}

func (h *TemplateHandler) GetPipeline(c *gin.Context) {
	entry, ok := workflow.Lookup(c.Param("id"))
	if !ok {
		response.ErrorNotFound(c, "pipeline not found")
		return
	}
	response.Success(c, entry)
}
