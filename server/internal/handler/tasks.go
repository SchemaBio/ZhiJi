package handler

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	octapp "github.com/SchemaBio/Octopus/pkg/app"
	"github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/middleware"
	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/SchemaBio/ZhiJi/server/internal/workflow"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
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
	NormalSampleID  string                 `json:"normal_sample_id"`
	VCFAssetID      string                 `json:"vcf_asset_id"`
	VCFSampleName   string                 `json:"vcf_sample_name"`
	BedAssetID      string                 `json:"bed_asset_id"`
	PipelineIDSnake string                 `json:"pipeline_id"`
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
	InternalID string  `json:"internalId"`
	Pipeline   string  `json:"pipeline"`
	Remark     *string `json:"remark"`
}

func taskDTO(t *coremodel.Task) gin.H {
	var options struct {
		NormalID         string `json:"normal_sample_id"`
		NormalInternalID string `json:"normal_sample_internal_id"`
	}
	_ = json.Unmarshal([]byte(t.InputJSON), &options)
	pipelineID, display := taskPipelineDisplay(t)
	return gin.H{
		"pipeline_id":               pipelineID,
		"origin":                    t.Origin,
		"phase_updated_at":          t.PhaseUpdatedAt,
		"execution_reason_code":     t.ExecutionReasonCode,
		"retryStartedAt":            t.RetryStartedAt,
		"normal_sample_id":          options.NormalID,
		"normal_sample_internal_id": options.NormalInternalID,
		"estimated_minutes":         t.EstimatedMinutes,
		"completed_at":              t.FinishedAt,
		"id":                        t.ID,
		"uuid":                      t.UUID,
		"attempt_id":                taskAttemptID(t),
		"execution_phase":           t.ExecutionPhase,
		"result_import_status":      t.ResultImportStatus,
		"interpretationCompletedAt": t.InterpretationCompletedAt,
		"interpretationCompletedBy": t.InterpretationCompletedBy,
		"name":                      t.Name,
		"sample_id":                 t.SampleID,
		"internal_id":               t.InternalID,
		"pipeline":                  display,
		"pipeline_version":          t.PipelineVersion,
		"template":                  t.Template,
		"result_capabilities":       workflow.ResultCapabilities(t.Template),
		"executor":                  string(t.Executor),
		"status":                    string(t.Status),
		"progress":                  t.Progress,
		"remark":                    t.Remark,
		"created_by":                t.CreatedBy,
		"started_at":                t.StartedAt,
		"finished_at":               t.FinishedAt,
		"created_at":                t.CreatedAt,
		"updated_at":                t.UpdatedAt,
		"expires_at":                t.ExpiresAt,
	}
}

func (h *TaskHandler) List(c *gin.Context) {
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	page, pageSize, offset := parsePagination(c)
	q := applyOrgScope(db.Model(&coremodel.Task{}), c, h.deps).Where("expires_at IS NULL OR expires_at > ?", time.Now())
	if sample := firstNonEmpty(c.Query("sampleId"), c.Query("sample_id")); sample != "" {
		q = q.Where("sample_id = ?", sample)
	}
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
	if err := applyOrgScope(db, c, h.deps).Where("expires_at IS NULL OR expires_at > ?", time.Now()).Where("id = ? OR uuid = ?", id, id).First(&task).Error; err != nil {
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
	if !h.deps.Config.IsSaaS() {
		task, err := h.createLocal(c, db, req)
		if err != nil {
			taskRequestError(c, err)
			return
		}
		response.SuccessCreated(c, taskDTO(task))
		return
	}
	// Gateway-managed tasks do not use the local runner.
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
	if err := applyOrgScope(db, c, h.deps).Where("expires_at IS NULL OR expires_at > ?", time.Now()).Where("id = ? OR uuid = ?", id, id).First(&task).Error; err != nil {
		response.ErrorNotFound(c, "task not found")
		return
	}
	var req updateTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorBadRequest(c, "invalid request body")
		return
	}
	if task.Origin == "zhiji" {
		if (req.InternalID != "" && req.InternalID != task.InternalID) ||
			(req.Pipeline != "" && req.Pipeline != task.Pipeline && req.Pipeline != taskDTO(&task)["pipeline"]) {
			response.ErrorConflict(c, "sample and pipeline are fixed for a submitted task")
			return
		}
		req.Pipeline = ""
	}
	if v := strings.TrimSpace(req.InternalID); v != "" {
		task.InternalID = v
	}
	if v := strings.TrimSpace(req.Pipeline); v != "" {
		task.Pipeline = v
	}
	if req.Remark != nil {
		task.Remark = strings.TrimSpace(*req.Remark)
	}
	res := db.Model(&task).Where("interpretation_completed_at IS NULL AND status = ? AND execution_attempt_id IS NOT DISTINCT FROM ?", task.Status, task.ExecutionAttemptID)
	if task.Origin == "zhiji" {
		res = res.Select("remark").Updates(&task)
	} else {
		res = db.Model(&task).Where("interpretation_completed_at IS NULL").Select("internal_id", "pipeline", "remark").Updates(&task)
	}
	if res.Error == nil && res.RowsAffected == 0 {
		response.ErrorConflict(c, "interpretation is locked or task has changed")
		return
	}
	if res.Error != nil {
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
	err := db.Transaction(func(tx *gorm.DB) error {
		var task coremodel.Task
		if err := applyOrgScope(tx, c, h.deps).Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? OR uuid = ?", id, id).First(&task).Error; err != nil {
			return err
		}
		if task.InterpretationCompletedAt != nil || task.Status == coremodel.TaskStatusRunning ||
			task.ExecutionPhase == "terminating" || task.ResultImportStatus == coremodel.ResultImportStatusRunning {
			return errConflict
		}
		if task.Origin == "zhiji" {
			if err := tx.Where("task_uuid = ?", task.UUID).Delete(&coremodel.TaskDataAsset{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("task_uuid = ?", task.UUID).Delete(&model.AssessmentDraft{}).Error; err != nil {
			return err
		}
		return tx.Delete(&task).Error
	})
	if errors.Is(err, errConflict) || errors.Is(err, gorm.ErrRecordNotFound) {
		response.ErrorConflict(c, "task missing, active or locked")
		return
	}
	if err != nil {
		response.ErrorInternal(c, "failed to delete task")
		return
	}
	response.Success(c, gin.H{"deleted": true})
}

// The task row serializes completion with imports and overlay edits across replicas.
func changeCompletion(task *coremodel.Task, attempt string, completed bool, actor string, now time.Time) error {
	if attempt != taskAttemptID(task) {
		return errConflict
	}
	if completed && ((task.Status != coremodel.TaskStatusPendingInterpretation && task.Status != coremodel.TaskStatusCompleted) ||
		(task.ExecutionPhase != "" && task.ExecutionPhase != "idle" && task.ExecutionPhase != "terminal") ||
		(task.ResultImportStatus != "" && task.ResultImportStatus != coremodel.ResultImportStatusSuccess)) {
		return errConflict
	}
	if (task.InterpretationCompletedAt != nil) == completed {
		return nil
	}
	if completed {
		task.InterpretationCompletedAt = &now
		task.InterpretationCompletedBy = actor
	} else {
		task.InterpretationCompletedAt = nil
		task.InterpretationCompletedBy = ""
	}
	return nil
}

func (h *TaskHandler) SetInterpretationCompleted(c *gin.Context) {
	if !hasBusinessPermission(c, h.deps, "interpretation_reports.manage") {
		return
	}
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	var req struct {
		Completed *bool  `json:"completed" binding:"required"`
		AttemptID string `json:"attemptId" binding:"required"`
	}
	if c.ShouldBindJSON(&req) != nil {
		response.ErrorBadRequest(c, "completed and attemptId are required")
		return
	}
	_, actor, _, _ := middleware.GetCurrentUser(c)
	id := c.Param("id")
	var task coremodel.Task
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := applyOrgScope(tx, c, h.deps).Where("expires_at IS NULL OR expires_at > ?", time.Now()).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? OR uuid = ?", id, id).First(&task).Error; err != nil {
			return err
		}
		if err := changeCompletion(&task, req.AttemptID, *req.Completed, actor, time.Now().UTC()); err != nil {
			return err
		}
		return tx.Model(&task).Select("interpretation_completed_at", "interpretation_completed_by").Updates(&task).Error
	})
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		response.ErrorNotFound(c, "task not found")
	case errors.Is(err, errConflict):
		response.ErrorConflict(c, "task is not ready or execution attempt changed")
	case err != nil:
		response.ErrorInternal(c, "failed to update interpretation")
	default:
		response.Success(c, taskDTO(&task))
	}
}
