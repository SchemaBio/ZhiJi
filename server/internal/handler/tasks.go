package handler

import (
	"encoding/json"
	"strings"

	octapp "github.com/SchemaBio/Octopus/pkg/app"
	"github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/middleware"
	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/SchemaBio/ZhiJi/server/internal/workflow"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// TaskHandler manages somatic analysis tasks backed by Octopus coremodel.Task.
type TaskHandler struct {
	deps *octapp.CoreDeps
}

func NewTaskHandler(deps *octapp.CoreDeps) *TaskHandler {
	return &TaskHandler{deps: deps}
}

type createTaskRequest struct {
	Name            string                 `json:"name"`
	SampleID        string                 `json:"sampleId"`
	SampleIDSnake   string                 `json:"sample_id"`
	InternalID      string                 `json:"internalId"`
	InternalIDSnake string                 `json:"internal_id"`
	PipelineID      string                 `json:"pipelineId"`
	PipelineName    string                 `json:"pipelineName"`
	PipelineVersion string                 `json:"pipelineVersion"`
	Template        string                 `json:"template"`
	Remark          string                 `json:"remark"`
	Inputs          map[string]interface{} `json:"inputs"`
}

type updateTaskRequest struct {
	InternalID string `json:"internalId"`
	Pipeline   string `json:"pipeline"`
	Remark     string `json:"remark"`
}

func taskDTO(t *coremodel.Task) gin.H {
	return gin.H{
		"id":                  t.ID,
		"uuid":                t.UUID,
		"name":                t.Name,
		"sample_id":           t.SampleID,
		"internal_id":         t.InternalID,
		"pipeline":            t.Pipeline,
		"pipeline_version":    t.PipelineVersion,
		"template":            t.Template,
		"result_capabilities": workflow.ResultCapabilities(t.Template),
		"executor":            string(t.Executor),
		"status":              string(t.Status),
		"progress":            t.Progress,
		"remark":              t.Remark,
		"created_by":          t.CreatedBy,
		"started_at":          t.StartedAt,
		"finished_at":         t.FinishedAt,
		"created_at":          t.CreatedAt,
		"updated_at":          t.UpdatedAt,
	}
}

func (h *TaskHandler) List(c *gin.Context) {
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	page, pageSize, offset := parsePagination(c)
	q := applyOrgScope(db.Model(&coremodel.Task{}), c, h.deps)
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		q = q.Where("status = ?", status)
	}
	if search := strings.TrimSpace(c.Query("search")); search != "" {
		like := "%" + strings.ToLower(search) + "%"
		q = q.Where("LOWER(name) LIKE ? OR LOWER(internal_id) LIKE ? OR LOWER(pipeline) LIKE ?", like, like, like)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		response.ErrorInternal(c, "failed to count tasks")
		return
	}
	var rows []coremodel.Task
	if err := q.Order("created_at DESC").Limit(pageSize).Offset(offset).Find(&rows).Error; err != nil {
		response.ErrorInternal(c, "failed to list tasks")
		return
	}
	items := make([]gin.H, 0, len(rows))
	for i := range rows {
		items = append(items, taskDTO(&rows[i]))
	}
	response.SuccessList(c, items, total, page, pageSize)
}

func (h *TaskHandler) Get(c *gin.Context) {
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	var task coremodel.Task
	if err := applyOrgScope(db, c, h.deps).Where("id = ? OR uuid = ?", id, id).First(&task).Error; err != nil {
		response.ErrorNotFound(c, "task not found")
		return
	}
	response.Success(c, taskDTO(&task))
}

func (h *TaskHandler) Create(c *gin.Context) {
	if !hasBusinessPermission(c, h.deps, "tasks.manage") {
		return
	}
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	var req createTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorBadRequest(c, "invalid request body")
		return
	}
	templateKey := firstNonEmpty(req.Template, req.PipelineID)
	entry, ok := workflow.Lookup(templateKey)
	if !ok {
		response.ErrorBadRequest(c, "unsupported somatic workflow template")
		return
	}
	if entry.Planned {
		response.ErrorBadRequest(c, "workflow template is planned and not yet enabled for execution")
		return
	}
	inputJSON := "{}"
	if req.Inputs != nil {
		raw, err := json.Marshal(req.Inputs)
		if err != nil {
			response.ErrorBadRequest(c, "invalid inputs payload")
			return
		}
		inputJSON = string(raw)
	}
	id := uuid.NewString()
	uid, _, _, _ := middleware.GetCurrentUser(c)
	orgID, _ := middleware.GetCurrentOrg(c)
	task := coremodel.Task{
		ID:              id,
		UUID:            id,
		Name:            firstNonEmpty(req.Name, entry.Name),
		SampleID:        firstNonEmpty(req.SampleID, req.SampleIDSnake),
		InternalID:      firstNonEmpty(req.InternalID, req.InternalIDSnake),
		Pipeline:        firstNonEmpty(req.PipelineName, entry.ID),
		PipelineVersion: firstNonEmpty(req.PipelineVersion, "v1"),
		Template:        entry.Template,
		Executor:        coremodel.ExecutorLocal,
		InputJSON:       inputJSON,
		Status:          coremodel.TaskStatusQueued,
		Progress:        0,
		Remark:          strings.TrimSpace(req.Remark),
		ExternalOrgID:   orgID,
		CreatedBy:       uid,
		Product:         model.SomaticProduct,
	}
	if err := db.Create(&task).Error; err != nil {
		response.ErrorInternal(c, "failed to create task")
		return
	}
	response.SuccessCreated(c, taskDTO(&task))
}

func (h *TaskHandler) Update(c *gin.Context) {
	if !hasBusinessPermission(c, h.deps, "tasks.manage") {
		return
	}
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	var task coremodel.Task
	if err := applyOrgScope(db, c, h.deps).Where("id = ? OR uuid = ?", id, id).First(&task).Error; err != nil {
		response.ErrorNotFound(c, "task not found")
		return
	}
	var req updateTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorBadRequest(c, "invalid request body")
		return
	}
	if v := strings.TrimSpace(req.InternalID); v != "" {
		task.InternalID = v
	}
	if v := strings.TrimSpace(req.Pipeline); v != "" {
		task.Pipeline = v
	}
	if req.Remark != "" {
		task.Remark = strings.TrimSpace(req.Remark)
	}
	if err := db.Save(&task).Error; err != nil {
		response.ErrorInternal(c, "failed to update task")
		return
	}
	response.Success(c, taskDTO(&task))
}

func (h *TaskHandler) Delete(c *gin.Context) {
	if !hasBusinessPermission(c, h.deps, "tasks.manage") {
		return
	}
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	res := applyOrgScope(db, c, h.deps).Where("id = ? OR uuid = ?", id, id).Delete(&coremodel.Task{})
	if res.Error != nil {
		response.ErrorInternal(c, "failed to delete task")
		return
	}
	if res.RowsAffected == 0 {
		response.ErrorNotFound(c, "task not found")
		return
	}
	response.Success(c, gin.H{"deleted": true})
}
