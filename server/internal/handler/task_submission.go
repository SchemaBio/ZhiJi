package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/middleware"
	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/SchemaBio/ZhiJi/server/internal/service"
	"github.com/SchemaBio/ZhiJi/server/internal/workflow"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type invalidSubmission struct{ error }

func invalidTask(format string, args ...any) error {
	return invalidSubmission{fmt.Errorf(format, args...)}
}

func submissionMessage(err error) string {
	var invalid invalidSubmission
	if errors.As(err, &invalid) {
		return invalid.Error()
	}
	return "task submission failed"
}

func taskRequestError(c *gin.Context, err error) {
	var invalid invalidSubmission
	if errors.As(err, &invalid) {
		response.ErrorBadRequest(c, invalid.Error())
		return
	}
	response.ErrorInternal(c, "task submission failed")
}

func (h *TaskHandler) sampleForTask(c *gin.Context, db *gorm.DB, id string) (model.Sample, error) {
	var rows []model.Sample
	if id == "" {
		return model.Sample{}, invalidTask("sample ID is required")
	}
	if err := applyOrgScope(db, c, h.deps).Where("uuid = ? OR internal_id = ?", id, id).Limit(2).Find(&rows).Error; err != nil {
		return model.Sample{}, err
	}
	if len(rows) != 1 {
		return model.Sample{}, invalidTask("sample ID not found or ambiguous")
	}
	if rows[0].ExpiresAt != nil && !rows[0].ExpiresAt.After(time.Now()) {
		return model.Sample{}, invalidTask("sample expired")
	}
	return rows[0], nil
}

// Only identifiers may cross the HTTP boundary. Resolve paths and the WDL from
// server-owned resources, even if older clients send workflow inputs directly.
func submissionOptions(req createTaskRequest, entry workflow.Entry) (map[string]string, error) {
	inputs := map[string]string{}
	explicit := map[string]string{"normal_sample_id": req.NormalSampleID, "vcf_asset_id": req.VCFAssetID, "vcf_sample_name": req.VCFSampleName, "bed_asset_id": req.BedAssetID,
		"read_1_asset_id": "", "read_2_asset_id": "", "normal_1_asset_id": "", "normal_2_asset_id": ""}
	for key, value := range explicit {
		value = strings.TrimSpace(value)
		if raw, ok := req.Inputs[key]; ok && raw != nil {
			text, ok := raw.(string)
			if !ok || value != "" && value != strings.TrimSpace(text) {
				return nil, invalidTask("invalid %s", key)
			}
			value = strings.TrimSpace(text)
		}
		if value == "" {
			continue
		}
		if len(value) > 256 || strings.ContainsAny(value, "/\\\x00\r\n") {
			return nil, invalidTask("invalid %s", key)
		}
		if strings.HasPrefix(key, "normal_") && entry.Template != "tumor_paired" ||
			strings.HasPrefix(key, "vcf_") != (entry.Template == "vcf2anno") {
			return nil, invalidTask("incompatible %s for selected workflow", key)
		}
		inputs[key] = value
	}
	return inputs, nil
}

// Same byte-based estimate as YiJian. Missing reads use the default per sample.
func taskMinutes(template string, assets map[string]coremodel.DataAsset) int {
	if template == "vcf2anno" {
		return 25
	}
	minutes := 0
	for _, prefix := range []string{"read_", "normal_"} {
		if prefix == "normal_" && template != "tumor_paired" {
			continue
		}
		a, b := assets[prefix+"1"], assets[prefix+"2"]
		if a.FileSize <= 0 || b.FileSize <= 0 {
			minutes += 60
			continue
		}
		minutes += int(math.Ceil((float64(a.FileSize) + float64(b.FileSize)) * 60 / (10 << 30)))
	}
	return minutes
}

func (h *TaskHandler) prepareTask(c *gin.Context, db *gorm.DB, req createTaskRequest) (*coremodel.Task, map[string]coremodel.DataAsset, error) {
	entry, preset, err := resolveSubmissionPipeline(db, firstNonEmpty(req.PipelineID, req.PipelineIDSnake, req.Template))
	if err != nil {
		return nil, nil, err
	}
	if entry.Planned || req.Template != "" && req.Template != entry.Template && req.Template != entry.ID {
		return nil, nil, invalidTask("unsupported or mismatched somatic workflow")
	}
	executor := taskExecutor(h.deps)
	if _, _, err := service.ResolveWorkflowPaths(h.deps.Config, entry, executor); err != nil {
		return nil, nil, invalidTask("%v", err)
	}
	internal := firstNonEmpty(req.InternalID, req.InternalIDSnake)
	sample, err := h.sampleForTask(c, db, firstNonEmpty(req.SampleID, req.SampleIDSnake, internal))
	if err != nil {
		return nil, nil, err
	}
	if internal != "" && sample.InternalID != internal {
		return nil, nil, invalidTask("sample and internal ID disagree")
	}
	opts, err := submissionOptions(req, entry)
	if err != nil {
		return nil, nil, err
	}
	if entry.Template == "tumor_paired" {
		normal, err := h.sampleForTask(c, db, firstNonEmpty(opts["normal_sample_id"], sample.NormalSampleID))
		if err != nil {
			return nil, nil, invalidTask("matched normal sample missing or ambiguous")
		}
		if normal.UUID == sample.UUID || normal.ExternalOrgID != sample.ExternalOrgID || normal.TenantID != sample.TenantID {
			return nil, nil, invalidTask("invalid matched normal sample")
		}
		opts["normal_sample_id"] = normal.UUID
		opts["normal_sample_internal_id"] = normal.InternalID
	}
	raw, err := json.Marshal(opts)
	if err != nil {
		return nil, nil, err
	}
	uid, _, _, _ := middleware.GetCurrentUser(c)
	id := uuid.NewString()
	task := &coremodel.Task{
		ID: id, UUID: id, Origin: "zhiji", Product: model.SomaticProduct, Name: firstNonEmpty(req.Name, entry.Name),
		SampleID: sample.UUID, SampleIDRef: sample.ID, InternalID: sample.InternalID, ProjectID: sample.ProjectID,
		ExternalOrgID: sample.ExternalOrgID, TenantID: sample.TenantID, CreatedBy: uid,
		Pipeline: entry.ID, PipelineVersion: "v1", Template: entry.Template, Executor: executor,
		Status: coremodel.TaskStatusQueued, ExecutionPhase: "idle", ExecutionAttemptID: uuid.NewString(),
		ResultImportStatus: coremodel.ResultImportStatusPending, InputJSON: string(raw), Remark: strings.TrimSpace(req.Remark),
	}
	if preset != nil {
		version := fmt.Sprintf("v%d", preset.Revision)
		if req.PipelineVersion != "" && req.PipelineVersion != version {
			return nil, nil, invalidTask("pipeline changed, reload and try again")
		}
		snapshot, err := json.Marshal(preset)
		if err != nil {
			return nil, nil, err
		}
		task.PipelineSnapshotJSON = string(snapshot)
		task.PipelineVersion = version
		task.Name = firstNonEmpty(req.Name, preset.Name)
	}
	deps := *h.deps
	deps.DB = db
	_, assets, err := service.ResolveTaskAssets(c.Request.Context(), &deps, task)
	if errors.Is(err, service.ErrWaitingData) {
		task.Status = coremodel.TaskStatusWaitingData
	} else if err != nil {
		var sqlErr interface{ SQLState() string }
		if errors.As(err, &sqlErr) {
			return nil, nil, err
		}
		return nil, nil, invalidTask("%v", err)
	}
	task.EstimatedMinutes = taskMinutes(entry.Template, assets)
	return task, assets, nil
}

func (h *TaskHandler) createLocal(c *gin.Context, db *gorm.DB, req createTaskRequest) (*coremodel.Task, error) {
	var task *coremodel.Task
	err := db.Transaction(func(tx *gorm.DB) error {
		var assets map[string]coremodel.DataAsset
		var err error
		task, assets, err = h.prepareTask(c, tx, req)
		if err != nil {
			return err
		}
		if err = tx.Create(task).Error; err != nil {
			return err
		}
		return service.BindTaskAssets(tx, task, assets)
	})
	return task, err
}

func (h *TaskHandler) Estimate(c *gin.Context) {
	if !hasBusinessPermission(c, h.deps, "tasks.manage") {
		return
	}
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	var req createTaskRequest
	if c.ShouldBindJSON(&req) != nil {
		response.ErrorBadRequest(c, "invalid request body")
		return
	}
	task, _, err := h.prepareTask(c, db, req)
	if err != nil {
		taskRequestError(c, err)
		return
	}
	response.Success(c, gin.H{"estimated_minutes": task.EstimatedMinutes, "status": task.Status})
}

func (h *TaskHandler) Action(runner *service.Runtime, action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !hasBusinessPermission(c, h.deps, "tasks.manage") {
			return
		}
		db := requireDB(c, h.deps)
		if db == nil {
			return
		}
		var task coremodel.Task
		err := applyOrgScope(db, c, h.deps).Where("expires_at IS NULL OR expires_at > ?", time.Now()).Where("uuid = ?", c.Param("id")).First(&task).Error
		if err == nil {
			err = runner.Action(c.Request.Context(), &task, action)
		}
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			response.ErrorNotFound(c, "task not found")
		case errors.Is(err, service.ErrRuntimeConflict):
			response.ErrorConflict(c, "action unavailable for current task state")
		case err != nil:
			response.ErrorInternal(c, "failed to update task")
		default:
			response.Success(c, taskDTO(&task))
		}
	}
}
