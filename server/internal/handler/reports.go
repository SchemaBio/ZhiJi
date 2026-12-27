package handler

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/middleware"
	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func reportable(t *coremodel.Task) bool {
	return (t.Status == coremodel.TaskStatusPendingInterpretation || t.Status == coremodel.TaskStatusCompleted) &&
		(t.ResultImportStatus == "" || t.ResultImportStatus == coremodel.ResultImportStatusSuccess) && (t.ExpiresAt == nil || t.ExpiresAt.After(time.Now()))
}
func (h *ResultHandler) reportTask(c *gin.Context) (*coremodel.Task, *gorm.DB) {
	t, db := h.findTask(c)
	if t != nil && !reportable(t) {
		response.ErrorConflict(c, "results not available")
		return nil, nil
	}
	return t, db
}

func (h *ResultHandler) previewReport(c *gin.Context) {
	t, db := h.reportTask(c)
	if t == nil {
		return
	}
	s, err := snapshot(c.Request.Context(), db, t)
	if err != nil {
		response.ErrorInternal(c, "report snapshot unavailable")
		return
	}
	response.Success(c, s)
}

func reportScope(db *gorm.DB, t *coremodel.Task) *gorm.DB {
	return db.Where("task_uuid = ? AND attempt = ?", t.UUID, taskAttemptID(t))
}

func (h *ResultHandler) listReports(c *gin.Context) {
	t, db := h.reportTask(c)
	if t == nil {
		return
	}
	q := reportScope(db, t).Omit("body")
	if strings.HasSuffix(c.FullPath(), "/report-generations") {
		q = q.Where("template_id <> ''")
	} else {
		q = q.Where("state = 'ready'")
	}
	rows := []model.Report{}
	if q.Order("created_at DESC").Find(&rows).Error != nil {
		response.ErrorInternal(c, "reports unavailable")
		return
	}
	response.Success(c, rows)
}

func sendReport(c *gin.Context, r *model.Report) {
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": r.FileName}))
	c.Data(http.StatusOK, r.ContentType, r.Body)
}
func (h *ResultHandler) reportDownload(c *gin.Context) {
	t, db := h.reportTask(c)
	if t == nil {
		return
	}
	var r model.Report
	if reportScope(db, t).Where("state = 'ready'").First(&r, "id = ?", c.Param("report")).Error != nil {
		response.ErrorNotFound(c, "report not found")
		return
	}
	sendReport(c, &r)
}

func (h *ResultHandler) render(c *gin.Context, t model.ReportTemplate, s reportSnapshot, id string) ([]byte, string, string, error) {
	if t.ID == localTemplate {
		data, err := s.workbook()
		if len(data) > maxReportSize {
			err = errors.New("workbook too large")
		}
		return data, spreadsheetMIME, ".xlsx", err
	}
	body, err := json.Marshal(gin.H{"contract_version": t.Contract, "request_id": id, "task_uuid": s.Task, "report_name": t.Name, "report_snapshot": s.wire(), "report_snapshot_sha256": s.hash()})
	if err != nil {
		return nil, "", "", err
	}
	resp, err := h.callRenderer(c, t, "", id, body)
	if err != nil {
		return nil, "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, "", "", errors.New("report service unavailable")
	}
	return reportBytes(resp.Body)
}

func (h *ResultHandler) generateReport(c *gin.Context) {
	var in struct{ TemplateID, ClientRequestID string }
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.ClientRequestID) == "" || len(in.ClientRequestID) > 128 {
		response.ErrorBadRequest(c, "invalid report request")
		return
	}
	task, db := h.reportTask(c)
	if task == nil {
		return
	}
	t := model.ReportTemplate{ID: localTemplate, Contract: model.ReportContract, Revision: 1}
	if in.TemplateID != localTemplate {
		t = model.ReportTemplate{}
		if h.ownedTemplates(c).Where("active = true").First(&t, "id = ?", in.TemplateID).Error != nil {
			response.ErrorNotFound(c, "unknown template")
			return
		}
	}
	user, _, _, _ := middleware.GetCurrentUser(c)
	s, err := snapshot(c.Request.Context(), db, task)
	if err != nil {
		response.ErrorInternal(c, "report snapshot unavailable")
		return
	}
	r := model.Report{ID: uuid.NewString(), TaskUUID: s.Task, Attempt: s.Attempt, CreatedBy: user, RequestID: in.ClientRequestID, State: "generating", Status: "DRAFT", TemplateID: t.ID, TemplateRevision: t.Revision, Contract: t.Contract, SnapshotHash: s.hash()}
	res := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&r)
	if res.Error != nil {
		response.ErrorInternal(c, "cannot start report")
		return
	}
	if res.RowsAffected == 0 {
		var prior model.Report
		if reportScope(db, task).Where("created_by = ? AND request_id = ?", user, r.RequestID).First(&prior).Error != nil || prior.TemplateID != t.ID || prior.TemplateRevision != t.Revision || prior.SnapshotHash != r.SnapshotHash || prior.State != "ready" {
			response.ErrorConflict(c, "report request already used")
			return
		}
		sendReport(c, &prior)
		return
	}
	data, kind, ext, err := h.render(c, t, s, r.ID)
	if err == nil {
		r.State, r.Body, r.ContentType, r.FileName = "ready", data, kind, "somatic-"+r.ID+ext
		err = storeReport(db, &r)
	}
	if err != nil {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 3*time.Second)
		defer cancel()
		db.WithContext(ctx).Model(&r).Where("state = 'generating'").Updates(map[string]any{"state": "failed", "error_code": "REPORT_GENERATION_FAILED"})
		response.ErrorInternal(c, "cannot generate report")
		return
	}
	sendReport(c, &r)
}

func (h *ResultHandler) uploadReport(c *gin.Context) {
	t, db := h.reportTask(c)
	if t == nil {
		return
	}
	file, _, err := c.Request.FormFile("file")
	if err != nil {
		response.ErrorBadRequest(c, "file required, up to 12 MiB")
		return
	}
	defer file.Close()
	data, kind, ext, err := reportBytes(file)
	if err != nil {
		response.ErrorBadRequest(c, err.Error())
		return
	}
	s, err := snapshot(c.Request.Context(), db, t)
	if err != nil {
		response.ErrorInternal(c, "report snapshot unavailable")
		return
	}
	user, _, _, _ := middleware.GetCurrentUser(c)
	id := uuid.NewString()
	r := model.Report{ID: id, RequestID: id, CreatedBy: user, TaskUUID: s.Task, Attempt: s.Attempt, Status: "DRAFT", State: "ready", Body: data, ContentType: kind, FileName: "uploaded-" + id + ext, SnapshotHash: s.hash()}
	if storeReport(db, &r) != nil {
		response.ErrorConflict(c, "cannot archive report")
		return
	}
	response.SuccessCreated(c, r)
}

func lockReportTask(tx *gorm.DB, r *model.Report) (*coremodel.Task, error) {
	var t coremodel.Task
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&t, "uuid = ?", r.TaskUUID).Error; err != nil {
		return nil, err
	}
	if !reportable(&t) || taskAttemptID(&t) != r.Attempt {
		return nil, errors.New("inactive result")
	}
	return &t, nil
}
func storeReport(db *gorm.DB, r *model.Report) error {
	return db.Transaction(func(tx *gorm.DB) error {
		t, err := lockReportTask(tx, r)
		if err != nil {
			return err
		}
		latest, err := snapshot(tx.Statement.Context, tx, t)
		if err != nil || latest.hash() != r.SnapshotHash {
			return errors.New("snapshot changed")
		}
		if r.TemplateID == "" {
			return tx.Create(r).Error
		}
		res := tx.Model(r).Where("state = 'generating'").Select("state", "body", "content_type", "file_name", "updated_at").Updates(r)
		if res.Error != nil || res.RowsAffected != 1 {
			return errors.New("generation not found")
		}
		return nil
	})
}

func (h *ResultHandler) reviewReport(c *gin.Context) {
	task, db := h.reportTask(c)
	if task == nil {
		return
	}
	var in struct{ Status string }
	remove := c.Request.Method == http.MethodDelete
	if !remove && c.ShouldBindJSON(&in) != nil {
		response.ErrorBadRequest(c, "status required")
		return
	}
	user, _, _, _ := middleware.GetCurrentUser(c)
	var r model.Report
	if reportScope(db, task).Where("state = 'ready'").Omit("body").First(&r, "id = ?", c.Param("report")).Error != nil {
		response.ErrorNotFound(c, "report not found")
		return
	}
	if in.Status == "APPROVED" && r.CreatedBy == user {
		response.ErrorForbidden(c, "independent review required")
		return
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		t, err := lockReportTask(tx, &r)
		if err != nil {
			return err
		}
		q := tx.Model(&r).Where("status = ?", r.Status)
		var res *gorm.DB
		switch {
		case remove && r.Status == "DRAFT" && r.CreatedBy == user:
			res = q.Delete(&r)
		case !remove && ((r.Status == "DRAFT" && in.Status == "PENDING_REVIEW") || (r.Status == "PENDING_REVIEW" && in.Status == "DRAFT")):
			res = q.Update("status", in.Status)
		case !remove && t.InterpretationCompletedAt != nil && ((r.Status == "PENDING_REVIEW" && in.Status == "APPROVED") || (r.Status == "APPROVED" && in.Status == "RELEASED")):
			latest, err := snapshot(c.Request.Context(), tx, t)
			if err != nil || latest.hash() != r.SnapshotHash {
				return errors.New("snapshot changed")
			}
			updates := map[string]any{"status": in.Status}
			if in.Status == "APPROVED" {
				updates["reviewed_by"] = user
			}
			res = q.Updates(updates)
		default:
			return errors.New("invalid transition")
		}
		if res.Error != nil || res.RowsAffected != 1 {
			return errors.New("report changed")
		}
		return nil
	})
	if err != nil {
		response.ErrorConflict(c, "check report status, snapshot and interpretation lock")
		return
	}
	response.Success(c, gin.H{"id": r.ID, "status": in.Status})
}
