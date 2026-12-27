package handler

import (
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/SchemaBio/Octopus/pkg/taskengine"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/SchemaBio/ZhiJi/server/internal/sepiida"
	"github.com/SchemaBio/ZhiJi/server/internal/service"
	"github.com/gin-gonic/gin"
)

func agentID(task *coremodel.Task) string {
	if task.Executor == coremodel.ExecutorCVM {
		return task.ExecutionAttemptID
	}
	return ""
}

// Polling never changes the persisted task lifecycle. Only expose fields used
// by the runtime UI, excluding internal storage paths and the outputs manifest.
func (h *ResultHandler) TaskProgress(c *gin.Context) {
	task, _ := h.findTask(c)
	if task == nil {
		return
	}
	c.Header("Cache-Control", "no-store")
	out := taskDTO(task)
	out["vm_status"] = task.VMStatus
	out["execution_reason_code"] = task.ExecutionReasonCode
	out["phase_updated_at"] = task.PhaseUpdatedAt
	out["result_import_attempts"] = task.ResultImportAttempts
	out["result_imported_at"] = task.ResultImportedAt
	if task.Origin == "zhiji" {
		if task.Status == coremodel.TaskStatusFailed {
			out["diagnostic_summary"] = taskDiagnostic(task.Error, "Workflow failed. Check the execution log.")
		}
		if task.ResultImportStatus == coremodel.ResultImportStatusFailed {
			out["result_import_error"] = taskDiagnostic(task.ResultImportError, "Import failed. Check the workflow summary and result files.")
		}
	}
	if h.deps.Sepiida != nil {
		wf, steps, err := h.deps.Sepiida.GetWorkflowWithTasks(task.UUID, agentID(task))
		if err != nil {
			out["sepiida_query_unavailable"] = !errors.Is(err, sepiida.ErrNotFound)
		} else if service.CurrentWorkflow(task, wf) {
			out["sepiida"] = gin.H{"id": wf.ID, "uuid": wf.UUID, "name": wf.Name, "status": wf.Status, "start_time": wf.StartTime, "end_time": wf.EndTime}
			items := make([]gin.H, 0, len(steps))
			for _, step := range steps {
				if step.WorkflowID != wf.ID {
					continue
				}
				items = append(items, gin.H{
					"id":          step.ID,
					"workflow_id": step.WorkflowID,
					"name":        step.Name,
					"job_name":    step.JobName,
					"status":      step.Status,
					"start_time":  step.StartTime,
					"end_time":    step.EndTime,
				})
			}
			out["tasks"] = items
		}
	}
	response.Success(c, out)
}

// Never return raw OS paths or database errors to the browser.
func taskDiagnostic(message, fallback string) string {
	if strings.ContainsAny(message, "/\\\r\n") || len(message) > 180 {
		return fallback
	}
	for _, prefix := range []string{
		"workflow summary ", "missing PairCancer.summary", "missing TumorOnlyCancer.summary",
		"invalid or unavailable workflow summary", "miniwdl: exit status", "workflow worker interrupted",
		"sample expired", "tumor identifier", "normal identifier", "asset expired", "missing workflow file",
		"read_1: multiple", "read_2: multiple", "normal_1: multiple", "normal_2: multiple",
	} {
		if strings.HasPrefix(message, prefix) {
			return message
		}
	}
	return fallback
}

func (h *ResultHandler) TaskLogs(c *gin.Context) {
	task, _ := h.findTask(c)
	if task == nil {
		return
	}
	c.Header("Cache-Control", "no-store")
	if task.Origin == "zhiji" {
		// A retry reuses the workflow UUID. Only read logs in this attempt.
		if filepath.IsLocal(task.UUID) && filepath.IsLocal(task.ExecutionAttemptID) {
			root := filepath.Join(h.deps.Config.Task.OutputDir, task.UUID, task.ExecutionAttemptID)
			for _, file := range []string{filepath.Join("_LAST", "workflow.log"), "runner.log"} {
				if content, err := taskengine.ReadTaskLogFile(root, file); err == nil && content != "" {
					response.Success(c, content)
					return
				}
			}
		}
		response.Success(c, "")
		return
	}
	if h.deps.Sepiida != nil {
		cfg := h.deps.Config.Sepiida
		entry, err := sepiida.NewLogClient(cfg.ServerURL, cfg.QueryKey).GetWorkflowLog(c.Request.Context(), task.UUID, agentID(task))
		if err == nil && entry.UUID == task.UUID {
			response.Success(c, entry.Content)
			return
		}
		if !errors.Is(err, sepiida.ErrNotFound) {
			response.Error(c, http.StatusBadGateway, "workflow logs unavailable")
			return
		}
	}
	if task.Executor != coremodel.ExecutorCVM && task.UUID != "" && filepath.IsLocal(task.UUID) {
		root := filepath.Join(h.deps.Config.Task.OutputDir, task.UUID)
		for _, path := range []string{task.LogPath, filepath.Join(root, "_LAST", "workflow.log")} {
			if path == "" {
				continue
			}
			if content, err := taskengine.ReadTaskLogFile(root, path); err == nil {
				response.Success(c, content)
				return
			}
		}
	}
	response.Success(c, "")
}

func (h *TaskHandler) Stats(c *gin.Context) {
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	c.Header("Cache-Control", "no-store")
	now := time.Now().UTC()
	day := now.Add(-24 * time.Hour)
	var rows []struct {
		Status                   coremodel.TaskStatus
		Count, Failures, Imports int64
	}
	err := applyOrgScope(db.Model(&coremodel.Task{}), c, h.deps).Where("expires_at IS NULL OR expires_at > ?", now).Select(`status, count(*) AS count,
    count(*) FILTER (WHERE status = 'failed' AND COALESCE(finished_at,updated_at) >= ?) AS failures,
    count(*) FILTER (WHERE result_import_status = 'failed' AND COALESCE(result_import_started_at,updated_at) >= ?) AS imports`, day, now.Add(-7*24*time.Hour)).Group("status").Scan(&rows).Error
	if err != nil {
		response.ErrorInternal(c, "task statistics unavailable")
		return
	}
	dist := map[coremodel.TaskStatus]int64{}
	var total, failures, imports int64
	for _, row := range rows {
		dist[row.Status] = row.Count
		total += row.Count
		failures += row.Failures
		imports += row.Imports
	}
	if strings.HasSuffix(c.FullPath(), "/dashboard/stats") {
		var samples int64
		if err := applyOrgScope(db.Model(&model.Sample{}), c, h.deps).Where("expires_at IS NULL OR expires_at > ?", now).Count(&samples).Error; err != nil {
			response.ErrorInternal(c, "sample statistics unavailable")
			return
		}
		var files struct{ Count, Bytes, Expiring int64 }
		if err := applyOrgScope(db.Model(&coremodel.DataAsset{}), c, h.deps).Where("status = ? AND (expires_at IS NULL OR expires_at > ?)", coremodel.FileStatusCompleted, now).
			Select("count(*) AS count, coalesce(sum(file_size),0) AS bytes, count(*) FILTER (WHERE expires_at <= ?) AS expiring", now.AddDate(0, 0, 7)).Scan(&files).Error; err != nil {
			response.ErrorInternal(c, "file statistics unavailable")
			return
		}
		stats := gin.H{
			"fileCount": files.Count, "fileBytes": files.Bytes, "expiringFiles": files.Expiring,
			"totalSamples":     samples,
			"pendingTasks":     dist[coremodel.TaskStatusQueued] + dist[coremodel.TaskStatusWaitingData],
			"waitingDataTasks": dist[coremodel.TaskStatusWaitingData],
			"completedTasks":   dist[coremodel.TaskStatusPendingInterpretation] + dist[coremodel.TaskStatusCompleted],
			"runningTasks":     dist[coremodel.TaskStatusRunning],
			"failedTasks":      dist[coremodel.TaskStatusFailed],
		}
		if !h.deps.Config.IsSaaS() {
			var pending int64
			live := db.Model(&coremodel.Task{}).Select("uuid").Where("(expires_at IS NULL OR expires_at > ?) AND COALESCE(NULLIF(execution_attempt_id,''),uuid) = reports.attempt", now)
			if err := db.Model(&model.Report{}).Where("status = ? AND task_uuid IN (?)", "PENDING_REVIEW", live).Count(&pending).Error; err != nil {
				response.ErrorInternal(c, "report statistics unavailable")
				return
			}
			stats["pendingReports"] = pending
		}
		response.Success(c, stats)
		return
	}
	response.Success(c, gin.H{
		"total_tasks":                  total,
		"running_tasks":                dist[coremodel.TaskStatusRunning],
		"status_distribution":          dist,
		"failed_last_24h":              failures,
		"result_import_failed_last_7d": imports,
		"window_start":                 day,
	})
}
