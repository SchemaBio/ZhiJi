package handler

import (
	"strconv"
	"strings"

	octapp "github.com/SchemaBio/Octopus/pkg/app"
	"github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/middleware"
	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/gin-gonic/gin"
)

// ProjectHandler serves CRUD operations for Octopus core projects.
type ProjectHandler struct {
	deps *octapp.CoreDeps
}

func NewProjectHandler(deps *octapp.CoreDeps) *ProjectHandler {
	return &ProjectHandler{deps: deps}
}

type projectRequest struct {
	ProjectCode string `json:"project_code"`
	ProjectName string `json:"project_name"`
	Description string `json:"description"`
	Panel       string `json:"panel"`
	Status      string `json:"status"`
}

func (h *ProjectHandler) List(c *gin.Context) {
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	page, pageSize, offset := parsePagination(c)
	q := applyOrgScope(db.Model(&coremodel.Project{}), c, h.deps)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		response.ErrorInternal(c, "failed to count projects")
		return
	}
	var rows []coremodel.Project
	if err := q.Order("created_at DESC").Limit(pageSize).Offset(offset).Find(&rows).Error; err != nil {
		response.ErrorInternal(c, "failed to list projects")
		return
	}
	response.SuccessList(c, rows, total, page, pageSize)
}

func (h *ProjectHandler) Get(c *gin.Context) {
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.ErrorBadRequest(c, "invalid project id")
		return
	}
	var project coremodel.Project
	if err := applyOrgScope(db, c, h.deps).First(&project, id).Error; err != nil {
		response.ErrorNotFound(c, "project not found")
		return
	}
	response.Success(c, project)
}

func (h *ProjectHandler) Create(c *gin.Context) {
	if !hasBusinessPermission(c, h.deps, "samples.write") {
		return
	}
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	var req projectRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorBadRequest(c, "invalid request body")
		return
	}
	code := strings.TrimSpace(req.ProjectCode)
	name := strings.TrimSpace(req.ProjectName)
	if code == "" || name == "" {
		response.ErrorBadRequest(c, "project_code and project_name are required")
		return
	}
	uid, _, _, _ := middleware.GetCurrentUser(c)
	orgID, _ := middleware.GetCurrentOrg(c)
	project := coremodel.Project{
		ProjectCode:   code,
		ProjectName:   name,
		Description:   strings.TrimSpace(req.Description),
		Panel:         strings.TrimSpace(req.Panel),
		Status:        coremodel.ProjectStatusActive,
		CreatedBy:     uid,
		ExternalOrgID: orgID,
	}
	if err := db.Create(&project).Error; err != nil {
		response.ErrorConflict(c, "project could not be created (code may already exist)")
		return
	}
	response.SuccessCreated(c, project)
}

func (h *ProjectHandler) Update(c *gin.Context) {
	if !hasBusinessPermission(c, h.deps, "samples.write") {
		return
	}
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.ErrorBadRequest(c, "invalid project id")
		return
	}
	var project coremodel.Project
	if err := applyOrgScope(db, c, h.deps).First(&project, id).Error; err != nil {
		response.ErrorNotFound(c, "project not found")
		return
	}
	var req projectRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorBadRequest(c, "invalid request body")
		return
	}
	if v := strings.TrimSpace(req.ProjectName); v != "" {
		project.ProjectName = v
	}
	if req.Description != "" {
		project.Description = strings.TrimSpace(req.Description)
	}
	if req.Panel != "" {
		project.Panel = strings.TrimSpace(req.Panel)
	}
	if v := strings.TrimSpace(req.Status); v != "" {
		project.Status = coremodel.ProjectStatus(v)
	}
	if err := db.Save(&project).Error; err != nil {
		response.ErrorInternal(c, "failed to update project")
		return
	}
	response.Success(c, project)
}

func (h *ProjectHandler) Delete(c *gin.Context) {
	if !hasBusinessPermission(c, h.deps, "samples.write") {
		return
	}
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.ErrorBadRequest(c, "invalid project id")
		return
	}
	res := applyOrgScope(db, c, h.deps).Delete(&coremodel.Project{}, id)
	if res.Error != nil {
		response.ErrorInternal(c, "failed to delete project")
		return
	}
	if res.RowsAffected == 0 {
		response.ErrorNotFound(c, "project not found")
		return
	}
	response.Success(c, gin.H{"deleted": true})
}
