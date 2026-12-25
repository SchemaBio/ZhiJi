package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	octapp "github.com/SchemaBio/Octopus/pkg/app"
	"github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/middleware"
	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/SchemaBio/Octopus/pkg/resultengine"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/SchemaBio/ZhiJi/server/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ResultHandler serves somatic task result context, Parquet browser datasets,
// Octopus resultengine queries, oncology module tables, saved filter views,
// row overlays/audit history, and IGV tracks.
type ResultHandler struct {
	deps *octapp.CoreDeps
}

func NewResultHandler(deps *octapp.CoreDeps) *ResultHandler {
	return &ResultHandler{deps: deps}
}

func (h *ResultHandler) findTask(c *gin.Context) (*coremodel.Task, *gorm.DB) {
	db := requireDB(c, h.deps)
	if db == nil {
		return nil, nil
	}
	id := strings.TrimSpace(c.Param("id"))
	var task coremodel.Task
	if err := applyOrgScope(db, c, h.deps).Where("id = ? OR uuid = ?", id, id).First(&task).Error; err != nil {
		response.ErrorNotFound(c, "task not found")
		return nil, nil
	}
	return &task, db
}

func taskAttemptID(task *coremodel.Task) string {
	if task == nil {
		return ""
	}
	if strings.TrimSpace(task.ExecutionAttemptID) != "" {
		return task.ExecutionAttemptID
	}
	return task.UUID
}

// GetTaskSample returns the sample metadata associated with a task (if linked).
func (h *ResultHandler) GetTaskSample(c *gin.Context) {
	task, db := h.findTask(c)
	if task == nil {
		return
	}
	if strings.TrimSpace(task.SampleID) == "" {
		response.ErrorNotFound(c, "sample not linked to task")
		return
	}
	var sample model.Sample
	if err := applyOrgScope(db, c, h.deps).Where("uuid = ? OR internal_id = ?", task.SampleID, task.SampleID).First(&sample).Error; err != nil {
		response.ErrorNotFound(c, "sample not found")
		return
	}
	response.Success(c, sample)
}

// ImportSummary triggers local import of a schema-somatic summary.json for a task.
func (h *ResultHandler) ImportSummary(c *gin.Context) {
	task, db := h.findTask(c)
	if task == nil {
		return
	}
	var req struct {
		SummaryPath    string `json:"summaryPath"`
		OutputDir      string `json:"outputDir"`
		GencodeBedPath string `json:"gencodeBedPath"`
		Assembly       string `json:"assembly"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.SummaryPath) == "" {
		response.ErrorBadRequest(c, "summaryPath is required")
		return
	}
	rep, err := service.ImportSomaticSummary(c.Request.Context(), db, service.ImportOptions{
		TaskUUID:       task.UUID,
		SummaryPath:    req.SummaryPath,
		OutputDir:      req.OutputDir,
		GencodeBedPath: req.GencodeBedPath,
		Assembly:       req.Assembly,
		AttemptID:      taskAttemptID(task),
	})
	if err != nil {
		response.ErrorInternal(c, "somatic result import failed: "+err.Error())
		return
	}
	response.Success(c, rep)
}

// GetContext returns the attempt-scoped ResultContext enriched with live focused/reviewed counts.
func (h *ResultHandler) GetContext(c *gin.Context) {
	task, db := h.findTask(c)
	if task == nil {
		return
	}
	attemptID := taskAttemptID(task)
	var art model.ResultArtifact
	err := db.Where("task_uuid = ? AND execution_attempt_id = ? AND kind = ?", task.UUID, attemptID, "context").First(&art).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.Success(c, gin.H{
				"taskUuid":           task.UUID,
				"executionAttemptId": attemptID,
				"importStatus":       string(task.ResultImportStatus),
				"state":              "not_imported",
				"version":            "none",
				"reference":          gin.H{"declaredId": "hg19", "available": false},
				"members":            []interface{}{},
				"types":              gin.H{},
				"qc":                 []interface{}{},
				"permissions":        gin.H{"canReview": true, "canFocus": true},
			})
			return
		}
		response.ErrorInternal(c, "failed to load result context")
		return
	}
	var payload map[string]interface{}
	if err := json.Unmarshal([]byte(art.PayloadJSON), &payload); err != nil {
		response.ErrorInternal(c, "corrupt result context")
		return
	}

	// Overlay live focused/reviewed counts from result_row_adjustments
	var adjs []model.ResultRowAdjustment
	if db.Where("task_uuid = ? AND execution_attempt_id = ?", task.UUID, attemptID).Find(&adjs).Error == nil {
		focusedByTable := map[string]int{}
		reviewedByTable := map[string]int{}
		for _, adj := range adjs {
			var m map[string]interface{}
			if json.Unmarshal([]byte(adj.AdjustmentsJSON), &m) == nil {
				if v, ok := m["focused"].(bool); ok && v {
					focusedByTable[adj.TableKey]++
				}
				if v, ok := m["reviewed"].(bool); ok && v {
					reviewedByTable[adj.TableKey]++
				}
			}
		}
		if typesMap, ok := payload["types"].(map[string]interface{}); ok {
			for tableKey, raw := range typesMap {
				if entry, ok := raw.(map[string]interface{}); ok {
					entry["focused"] = focusedByTable[tableKey]
					entry["reviewed"] = reviewedByTable[tableKey]
				}
			}
		}
	}

	c.Header("Cache-Control", "no-store")
	response.Success(c, payload)
}

// GetQC returns the primary tumor sample QC summary.
func (h *ResultHandler) GetQC(c *gin.Context) {
	task, db := h.findTask(c)
	if task == nil {
		return
	}
	attemptID := taskAttemptID(task)
	var art model.ResultArtifact
	if err := db.Where("task_uuid = ? AND execution_attempt_id = ? AND kind = ?", task.UUID, attemptID, "context").First(&art).Error; err != nil {
		response.ErrorNotFound(c, "qc result not found")
		return
	}
	var ctxObj map[string]interface{}
	if json.Unmarshal([]byte(art.PayloadJSON), &ctxObj) != nil {
		response.ErrorInternal(c, "invalid qc context")
		return
	}
	qcArr, _ := ctxObj["qc"].([]interface{})
	if len(qcArr) == 0 {
		response.ErrorNotFound(c, "qc metrics not available")
		return
	}
	first, _ := qcArr[0].(map[string]interface{})
	out := map[string]interface{}{
		"predictedGender": first["predictedGender"],
	}
	if metrics, ok := first["metrics"].([]interface{}); ok {
		for _, m := range metrics {
			if mm, ok := m.(map[string]interface{}); ok {
				if k, ok := mm["key"].(string); ok {
					out[k] = mm["value"]
				}
			}
		}
	}
	response.Success(c, out)
}

// GetOncologyTab returns the OncologyResultTable JSON for a module tab (biomarkers, chemotherapy, hotspot, germline,
// and fallback JSON rows for Parquet-backed cnv-gene / cnv-exon / cnv-chrom / fusion).
func (h *ResultHandler) GetOncologyTab(c *gin.Context) {
	task, db := h.findTask(c)
	if task == nil {
		return
	}
	tab := strings.TrimSpace(c.Param("tab"))
	attemptID := taskAttemptID(task)

	// 1. Direct JSON artifact (biomarkers, chemotherapy, hotspot, germline)
	var art model.ResultArtifact
	if err := db.Where("task_uuid = ? AND execution_attempt_id = ? AND kind = ?", task.UUID, attemptID, tab).First(&art).Error; err == nil {
		var payload map[string]interface{}
		if json.Unmarshal([]byte(art.PayloadJSON), &payload) == nil {
			h.mergeAdjustmentsIntoOncologyRows(db, task.UUID, attemptID, tab, payload)
			c.Header("Cache-Control", "no-store")
			response.Success(c, payload)
			return
		}
	}

	// 2. Fallback: serve first page of Parquet dataset as OncologyResultTable
	var ds model.ResultDataset
	if err := db.Where("task_uuid = ? AND execution_attempt_id = ? AND table_name = ?", task.UUID, attemptID, tab).First(&ds).Error; err != nil {
		response.ErrorNotFound(c, "oncology result tab not found")
		return
	}
	if h.deps == nil || h.deps.ResultEngine == nil {
		response.Error(c, http.StatusServiceUnavailable, "result engine unavailable")
		return
	}
	overlays := h.loadEngineOverlays(db, task.UUID, attemptID, tab)
	res, err := h.deps.ResultEngine.Query(c.Request.Context(), resultengine.Request{
		Table:      tab,
		FilePath:   ds.FilePath,
		DatasetID:  ds.ID,
		ObjectHash: ds.ObjectSHA256,
		RowCount:   ds.RowCount,
		Offset:     0,
		Limit:      200,
		Overlays:   overlays,
	})
	if err != nil {
		response.ErrorInternal(c, "failed to read parquet table: "+err.Error())
		return
	}
	rows := make([]map[string]interface{}, 0, len(res.Items))
	for _, item := range res.Items {
		rowID := fmt.Sprint(item["__row_id"])
		vals := make(map[string]interface{}, len(item))
		for k, v := range item {
			if strings.HasPrefix(k, "__") || k == "file_row_number" {
				continue
			}
			vals[k] = v
		}
		adj, _ := item["__adjustments"].(map[string]interface{})
		focused, _ := adj["focused"].(bool)
		pinned, _ := adj["pinned"].(bool)
		rows = append(rows, map[string]interface{}{
			"id":                rowID,
			"values":            vals,
			"focused":           focused,
			"pinned":            pinned,
			"adjustmentVersion": item["__adjustment_version"],
		})
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, map[string]interface{}{
		"rows":           rows,
		"attemptId":      attemptID,
		"datasetVersion": ds.DataVersion,
		"total":          res.Total,
		"rowCount":       res.RowCount,
	})
}

func (h *ResultHandler) mergeAdjustmentsIntoOncologyRows(db *gorm.DB, taskUUID, attemptID, tab string, payload map[string]interface{}) {
	rawRows, ok := payload["rows"].([]interface{})
	if !ok || len(rawRows) == 0 {
		return
	}
	var adjs []model.ResultRowAdjustment
	if db.Where("task_uuid = ? AND execution_attempt_id = ? AND table_key = ?", taskUUID, attemptID, tab).Find(&adjs).Error != nil || len(adjs) == 0 {
		return
	}
	byID := make(map[string]model.ResultRowAdjustment, len(adjs))
	for _, a := range adjs {
		byID[a.RowID] = a
	}
	for _, raw := range rawRows {
		row, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		id, _ := row["id"].(string)
		adj, ok := byID[id]
		if !ok {
			continue
		}
		var m map[string]interface{}
		if json.Unmarshal([]byte(adj.AdjustmentsJSON), &m) == nil {
			if v, ok := m["focused"].(bool); ok {
				row["focused"] = v
			}
			if v, ok := m["pinned"].(bool); ok {
				row["pinned"] = v
			}
			row["adjustmentVersion"] = adj.Version
		}
	}
}

// GetBrowserDataset returns the DatasetInfo metadata for DuckDB-Wasm browser Parquet loading.
func (h *ResultHandler) GetBrowserDataset(c *gin.Context) {
	task, db := h.findTask(c)
	if task == nil {
		return
	}
	table := strings.TrimSpace(c.Param("table"))
	if h.deps != nil && h.deps.ResultEngine != nil {
		if err := h.deps.ResultEngine.Profile().ValidateTable(table); err != nil {
			response.ErrorBadRequest(c, "unsupported table")
			return
		}
	}
	attemptID := taskAttemptID(task)
	var ds model.ResultDataset
	if err := db.Where("task_uuid = ? AND execution_attempt_id = ? AND table_name = ?", task.UUID, attemptID, table).First(&ds).Error; err != nil {
		response.ErrorNotFound(c, "result parquet dataset not found")
		return
	}
	var cols []string
	_ = json.Unmarshal([]byte(ds.ColumnsJSON), &cols)
	var aliases map[string][]string
	_ = json.Unmarshal([]byte(ds.AliasesJSON), &aliases)
	if aliases == nil {
		aliases = map[string][]string{}
	}

	fileURL := fmt.Sprintf(
		"/v1/tasks/%s/results/tables/%s/browser/file?attemptId=%s&datasetVersion=%s",
		url.PathEscape(task.UUID),
		url.PathEscape(table),
		url.QueryEscape(attemptID),
		url.QueryEscape(ds.DataVersion),
	)
	c.Header("Cache-Control", "no-store")
	response.Success(c, gin.H{
		"transport": "api",
		"dataset": gin.H{
			"id":                         ds.ID,
			"executionAttemptId":         attemptID,
			"dataVersion":                ds.DataVersion,
			"objectSha256":               ds.ObjectSHA256,
			"rows":                       ds.RowCount,
			"expectedRows":               ds.RowCount,
			"filteredRows":               ds.FilteredRowCount,
			"automaticAssessmentProfile": "somatic-none",
		},
		"url":       fileURL,
		"expiresAt": time.Now().UTC().Add(1 * time.Hour).Format(time.RFC3339),
		"columns":   cols,
		"aliases":   aliases,
	})
}

// GetBrowserFile streams the immutable Parquet file for browser DuckDB-Wasm ingestion.
func (h *ResultHandler) GetBrowserFile(c *gin.Context) {
	task, db := h.findTask(c)
	if task == nil {
		return
	}
	table := strings.TrimSpace(c.Param("table"))
	attemptID := strings.TrimSpace(c.Query("attemptId"))
	datasetVersion := strings.TrimSpace(c.Query("datasetVersion"))
	if attemptID == "" {
		attemptID = taskAttemptID(task)
	}

	var ds model.ResultDataset
	if err := db.Where("task_uuid = ? AND execution_attempt_id = ? AND table_name = ?", task.UUID, attemptID, table).First(&ds).Error; err != nil {
		response.ErrorNotFound(c, "parquet dataset unavailable")
		return
	}
	if datasetVersion != "" && ds.DataVersion != datasetVersion {
		response.ErrorConflict(c, "result dataset changed; reload the dataset")
		return
	}
	if _, err := os.Stat(ds.FilePath); err != nil {
		response.ErrorNotFound(c, "local parquet file missing")
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Header("Content-Type", "application/vnd.apache.parquet")
	c.File(ds.FilePath)
}

// QueryParquet executes a server-side Parquet query via Octopus resultengine.
func (h *ResultHandler) QueryParquet(c *gin.Context) {
	task, db := h.findTask(c)
	if task == nil {
		return
	}
	if h.deps == nil || h.deps.ResultEngine == nil {
		response.Error(c, http.StatusServiceUnavailable, "result engine unavailable")
		return
	}
	table := strings.TrimSpace(c.Param("table"))
	attemptID := taskAttemptID(task)
	var ds model.ResultDataset
	if err := db.Where("task_uuid = ? AND execution_attempt_id = ? AND table_name = ?", task.UUID, attemptID, table).First(&ds).Error; err != nil {
		response.ErrorNotFound(c, "result parquet dataset not found")
		return
	}
	var req struct {
		Offset    int64                 `json:"offset"`
		Limit     int64                 `json:"limit"`
		Search    string                `json:"search"`
		Sort      string                `json:"sort"`
		Direction string                `json:"direction"`
		Filters   []resultengine.Filter `json:"filters"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorBadRequest(c, "invalid table query")
		return
	}
	if req.Limit <= 0 {
		req.Limit = 50
	}
	if req.Limit > 200 || req.Offset < 0 || len(req.Filters) > 40 || len(req.Search) > 256 {
		response.ErrorBadRequest(c, "table query exceeds limits")
		return
	}
	overlays := h.loadEngineOverlays(db, task.UUID, attemptID, table)
	res, err := h.deps.ResultEngine.Query(c.Request.Context(), resultengine.Request{
		Table:      table,
		FilePath:   ds.FilePath,
		DatasetID:  ds.ID,
		ObjectHash: ds.ObjectSHA256,
		RowCount:   ds.RowCount,
		Offset:     req.Offset,
		Limit:      req.Limit,
		Search:     req.Search,
		Sort:       req.Sort,
		Direction:  req.Direction,
		Filters:    req.Filters,
		Overlays:   overlays,
	})
	if err != nil {
		response.ErrorBadRequest(c, err.Error())
		return
	}
	response.Success(c, gin.H{
		"items":               res.Items,
		"total":               res.Total,
		"rowCount":            res.RowCount,
		"offset":              res.Offset,
		"limit":               res.Limit,
		"columns":             res.Columns,
		"columnTypes":         res.ColumnTypes,
		"fieldProfileVersion": res.FieldProfileVersion,
		"version":             ds.DataVersion,
		"attemptId":           attemptID,
	})
}

func (h *ResultHandler) loadEngineOverlays(db *gorm.DB, taskUUID, attemptID, table string) []resultengine.Overlay {
	var rows []model.ResultRowAdjustment
	if db.Where("task_uuid = ? AND execution_attempt_id = ? AND table_key = ?", taskUUID, attemptID, table).Find(&rows).Error != nil {
		return nil
	}
	out := make([]resultengine.Overlay, 0, len(rows))
	for _, r := range rows {
		var payload map[string]interface{}
		_ = json.Unmarshal([]byte(r.AdjustmentsJSON), &payload)
		out = append(out, resultengine.Overlay{
			RowID:   r.RowID,
			Payload: payload,
			Version: r.Version,
		})
	}
	return out
}

// GetBrowserAdjustments returns incremental row overlay deltas for DuckDB-Wasm sync.
func (h *ResultHandler) GetBrowserAdjustments(c *gin.Context) {
	task, db := h.findTask(c)
	if task == nil {
		return
	}
	table := strings.TrimSpace(c.Param("table"))
	attemptID := firstNonEmpty(c.Query("attemptId"), taskAttemptID(task))
	datasetVersion := strings.TrimSpace(c.Query("datasetVersion"))

	if datasetVersion != "" {
		var ds model.ResultDataset
		if err := db.Where("task_uuid = ? AND execution_attempt_id = ? AND table_name = ?", task.UUID, attemptID, table).First(&ds).Error; err == nil {
			if ds.DataVersion != datasetVersion {
				response.ErrorConflict(c, "result dataset changed; reload the dataset")
				return
			}
		}
	}

	q := db.Where("task_uuid = ? AND execution_attempt_id = ? AND table_key = ?", task.UUID, attemptID, table)
	if rawSince := strings.TrimSpace(c.Query("since")); rawSince != "" {
		since, err := strconv.ParseUint(rawSince, 10, 64)
		if err != nil {
			response.ErrorBadRequest(c, "invalid since cursor")
			return
		}
		q = q.Where("revision > ?", since)
	}
	var rows []model.ResultRowAdjustment
	if err := q.Order("revision ASC").Find(&rows).Error; err != nil {
		response.ErrorInternal(c, "failed to load adjustments")
		return
	}
	var maxRev uint64
	if rawSince := strings.TrimSpace(c.Query("since")); rawSince != "" {
		maxRev, _ = strconv.ParseUint(rawSince, 10, 64)
	}
	items := make([]gin.H, 0, len(rows))
	for _, r := range rows {
		if r.Revision > maxRev {
			maxRev = r.Revision
		}
		var payload map[string]interface{}
		_ = json.Unmarshal([]byte(r.AdjustmentsJSON), &payload)
		items = append(items, gin.H{
			"rowId":       r.RowID,
			"version":     r.Version,
			"adjustments": payload,
		})
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, gin.H{
		"revision": maxRev,
		"items":    items,
	})
}

// GetRowAdjustment fetches the current saved overlay for a single row.
func (h *ResultHandler) GetRowAdjustment(c *gin.Context) {
	task, db := h.findTask(c)
	if task == nil {
		return
	}
	table := strings.TrimSpace(c.Param("table"))
	rowID := strings.TrimSpace(c.Param("rowId"))
	attemptID := taskAttemptID(task)
	var adj model.ResultRowAdjustment
	err := db.Where("task_uuid = ? AND execution_attempt_id = ? AND table_key = ? AND row_id = ?", task.UUID, attemptID, table, rowID).First(&adj).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		response.Success(c, gin.H{"rowId": rowID, "version": 0, "adjustments": gin.H{}})
		return
	}
	if err != nil {
		response.ErrorInternal(c, "failed to fetch row adjustment")
		return
	}
	var payload map[string]interface{}
	_ = json.Unmarshal([]byte(adj.AdjustmentsJSON), &payload)
	response.Success(c, gin.H{"rowId": rowID, "version": adj.Version, "adjustments": payload})
}

// SaveRowAdjustment persists an optimistic-locked overlay edit and records an audit event.
func (h *ResultHandler) SaveRowAdjustment(c *gin.Context) {
	task, db := h.findTask(c)
	if task == nil {
		return
	}
	_, email, _, ok := middleware.GetCurrentUser(c)
	if !ok {
		response.ErrorUnauthorized(c, "Unauthorized")
		return
	}
	table := strings.TrimSpace(c.Param("table"))
	rowID := strings.TrimSpace(c.Param("rowId"))
	if rowID == "" {
		response.ErrorBadRequest(c, "rowId is required")
		return
	}
	var req struct {
		ExpectedVersion uint64                 `json:"expectedVersion"`
		AttemptID       string                 `json:"attemptId"`
		DatasetVersion  string                 `json:"datasetVersion"`
		RowOrdinal      *int64                 `json:"rowOrdinal"`
		Adjustments     map[string]interface{} `json:"adjustments"`
		Reason          string                 `json:"reason"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Adjustments == nil {
		response.ErrorBadRequest(c, "invalid adjustment payload")
		return
	}
	if strings.HasSuffix(c.FullPath(), "/focus") {
		if len(req.Adjustments) != 1 {
			response.ErrorBadRequest(c, "focus endpoint only accepts focused field")
			return
		}
		if _, ok := req.Adjustments["focused"].(bool); !ok {
			response.ErrorBadRequest(c, "focused must be boolean")
			return
		}
	}
	attemptID := firstNonEmpty(req.AttemptID, taskAttemptID(task))

	var saved model.ResultRowAdjustment
	var merged map[string]interface{}
	err := db.Transaction(func(tx *gorm.DB) error {
		var current model.ResultRowAdjustment
		err := tx.Where("task_uuid = ? AND execution_attempt_id = ? AND table_key = ? AND row_id = ?", task.UUID, attemptID, table, rowID).First(&current).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if current.Version != req.ExpectedVersion {
			return errConflict
		}
		beforeMap := map[string]interface{}{}
		if current.AdjustmentsJSON != "" {
			_ = json.Unmarshal([]byte(current.AdjustmentsJSON), &beforeMap)
		}
		merged = make(map[string]interface{}, len(beforeMap)+len(req.Adjustments))
		for k, v := range beforeMap {
			merged[k] = v
		}
		for k, v := range req.Adjustments {
			merged[k] = v
		}
		afterBytes, err := json.Marshal(merged)
		if err != nil {
			return err
		}
		beforeBytes, _ := json.Marshal(beforeMap)

		var maxRev uint64
		tx.Model(&model.ResultRowAdjustment{}).
			Where("task_uuid = ? AND execution_attempt_id = ? AND table_key = ?", task.UUID, attemptID, table).
			Select("COALESCE(MAX(revision), 0)").Scan(&maxRev)

		nextVer := current.Version + 1
		nextRev := maxRev + 1
		if current.ID == 0 {
			saved = model.ResultRowAdjustment{
				TaskUUID:           task.UUID,
				ExecutionAttemptID: attemptID,
				DatasetVersion:     req.DatasetVersion,
				TableKey:           table,
				RowID:              rowID,
				RowOrdinal:         req.RowOrdinal,
				Version:            nextVer,
				Revision:           nextRev,
				AdjustmentsJSON:    string(afterBytes),
				UpdatedBy:          email,
			}
			if err := tx.Create(&saved).Error; err != nil {
				return err
			}
		} else {
			res := tx.Model(&model.ResultRowAdjustment{}).
				Where("id = ? AND version = ?", current.ID, req.ExpectedVersion).
				Updates(map[string]interface{}{
					"version":          nextVer,
					"revision":         nextRev,
					"adjustments_json": string(afterBytes),
					"updated_by":       email,
					"updated_at":       time.Now().UTC(),
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return errConflict
			}
			saved = current
			saved.Version = nextVer
			saved.Revision = nextRev
			saved.AdjustmentsJSON = string(afterBytes)
		}

		ev := model.ResultRowAdjustmentEvent{
			ID:                 uuid.NewString(),
			TaskUUID:           task.UUID,
			ExecutionAttemptID: attemptID,
			TableKey:           table,
			RowID:              rowID,
			BeforeJSON:         string(beforeBytes),
			AfterJSON:          string(afterBytes),
			Reason:             strings.TrimSpace(req.Reason),
			Actor:              email,
		}
		return tx.Create(&ev).Error
	})
	if errors.Is(err, errConflict) {
		response.ErrorConflict(c, "row adjustment version conflict; refresh and retry")
		return
	}
	if err != nil {
		response.ErrorInternal(c, "failed to save row adjustment")
		return
	}
	response.Success(c, gin.H{
		"adjustment": gin.H{
			"rowId":       rowID,
			"version":     saved.Version,
			"revision":    saved.Revision,
			"adjustments": merged,
		},
	})
}

var errConflict = errors.New("conflict")

// GetRowHistory returns audit events for a single row.
func (h *ResultHandler) GetRowHistory(c *gin.Context) {
	task, db := h.findTask(c)
	if task == nil {
		return
	}
	table := strings.TrimSpace(c.Param("table"))
	rowID := strings.TrimSpace(c.Param("rowId"))
	attemptID := taskAttemptID(task)
	var events []model.ResultRowAdjustmentEvent
	if err := db.Where("task_uuid = ? AND execution_attempt_id = ? AND table_key = ? AND row_id = ?", task.UUID, attemptID, table, rowID).
		Order("created_at DESC").Find(&events).Error; err != nil {
		response.ErrorInternal(c, "failed to load row history")
		return
	}
	out := make([]gin.H, 0, len(events))
	for _, ev := range events {
		var before, after map[string]interface{}
		_ = json.Unmarshal([]byte(ev.BeforeJSON), &before)
		_ = json.Unmarshal([]byte(ev.AfterJSON), &after)
		out = append(out, gin.H{
			"id":        ev.ID,
			"before":    before,
			"after":     after,
			"reason":    ev.Reason,
			"actor":     ev.Actor,
			"createdAt": ev.CreatedAt,
		})
	}
	response.Success(c, out)
}

// ListSavedViews lists personal/org filter views for a table.
func (h *ResultHandler) ListSavedViews(c *gin.Context) {
	task, db := h.findTask(c)
	if task == nil {
		return
	}
	uid, _, _, ok := middleware.GetCurrentUser(c)
	if !ok {
		response.ErrorUnauthorized(c, "Unauthorized")
		return
	}
	table := strings.TrimSpace(c.Param("table"))
	if h.deps != nil && h.deps.ResultEngine != nil {
		if err := h.deps.ResultEngine.Profile().ValidateTable(table); err != nil {
			response.ErrorBadRequest(c, "invalid result table")
			return
		}
	}
	var rows []model.ResultSavedView
	if err := db.Where("task_uuid = ? AND table_key = ? AND (user_id = ? OR scope = 'org')", task.UUID, table, uid).
		Order("updated_at DESC").Find(&rows).Error; err != nil {
		response.ErrorInternal(c, "failed to load saved views")
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, rows)
}

// SaveView creates or updates a personal/org filter view for a table.
func (h *ResultHandler) SaveView(c *gin.Context) {
	task, db := h.findTask(c)
	if task == nil {
		return
	}
	uid, _, _, ok := middleware.GetCurrentUser(c)
	if !ok {
		response.ErrorUnauthorized(c, "Unauthorized")
		return
	}
	table := strings.TrimSpace(c.Param("table"))
	if h.deps != nil && h.deps.ResultEngine != nil {
		if err := h.deps.ResultEngine.Profile().ValidateTable(table); err != nil {
			response.ErrorBadRequest(c, "invalid result table")
			return
		}
	}
	var req struct {
		Name            string          `json:"name"`
		Scope           string          `json:"scope"`
		State           json.RawMessage `json:"state"`
		ExpectedVersion uint64          `json:"expectedVersion"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Name) == "" || len(req.Name) > 80 || len(req.State) == 0 || len(req.State) > 65536 {
		response.ErrorBadRequest(c, "invalid saved view")
		return
	}
	name := strings.TrimSpace(req.Name)
	scope := "personal"
	if strings.EqualFold(req.Scope, "org") {
		scope = "org"
	}
	orgID, _ := middleware.GetCurrentOrg(c)
	var saved model.ResultSavedView
	err := db.Transaction(func(tx *gorm.DB) error {
		var current model.ResultSavedView
		err := tx.Where("tenant_id = ? AND task_uuid = ? AND user_id = ? AND table_key = ? AND name = ?", orgID, task.UUID, uid, table, name).First(&current).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if current.ID != "" && req.ExpectedVersion > 0 && current.Version != req.ExpectedVersion {
			return errConflict
		}
		if current.ID == "" {
			saved = model.ResultSavedView{
				ID:        uuid.NewString(),
				TenantID:  orgID,
				TaskUUID:  task.UUID,
				UserID:    uid,
				TableKey:  table,
				Name:      name,
				Scope:     scope,
				Version:   1,
				StateJSON: string(req.State),
			}
			return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&saved).Error
		}
		saved = current
		saved.Version++
		saved.Scope = scope
		saved.StateJSON = string(req.State)
		saved.UpdatedAt = time.Now().UTC()
		return tx.Save(&saved).Error
	})
	if errors.Is(err, errConflict) {
		response.ErrorConflict(c, "saved view conflict; refresh and retry")
		return
	}
	if err != nil {
		response.ErrorInternal(c, "failed to save view")
		return
	}
	response.Success(c, saved)
}

// DeleteSavedView deletes a saved filter view owned by the current user.
func (h *ResultHandler) DeleteSavedView(c *gin.Context) {
	task, db := h.findTask(c)
	if task == nil {
		return
	}
	uid, _, _, ok := middleware.GetCurrentUser(c)
	if !ok {
		response.ErrorUnauthorized(c, "Unauthorized")
		return
	}
	viewID := strings.TrimSpace(c.Param("viewId"))
	res := db.Where("id = ? AND task_uuid = ? AND user_id = ?", viewID, task.UUID, uid).Delete(&model.ResultSavedView{})
	if res.Error != nil {
		response.ErrorInternal(c, "failed to delete saved view")
		return
	}
	if res.RowsAffected == 0 {
		response.ErrorNotFound(c, "saved view not found")
		return
	}
	response.Success(c, gin.H{"deleted": true})
}

// GetIGVSession returns the IGV session descriptor for the task.
func (h *ResultHandler) GetIGVSession(c *gin.Context) {
	task, db := h.findTask(c)
	if task == nil {
		return
	}
	attemptID := taskAttemptID(task)
	var art model.ResultArtifact
	if err := db.Where("task_uuid = ? AND execution_attempt_id = ? AND kind = ?", task.UUID, attemptID, "igv").First(&art).Error; err != nil {
		response.Success(c, gin.H{
			"transport":          "api",
			"taskUuid":           task.UUID,
			"executionAttemptId": attemptID,
			"version":            "none",
			"available":          false,
			"reason":             "IGV tracks not imported",
			"reference":          gin.H{"available": false},
			"tracks":             []interface{}{},
		})
		return
	}
	var payload map[string]interface{}
	_ = json.Unmarshal([]byte(art.PayloadJSON), &payload)
	// Strip host file paths before returning descriptor
	if tracks, ok := payload["tracks"].([]interface{}); ok {
		clean := make([]map[string]interface{}, 0, len(tracks))
		for _, t := range tracks {
			if tm, ok := t.(map[string]interface{}); ok {
				cp := make(map[string]interface{}, len(tm))
				for k, v := range tm {
					if k == "filePath" || k == "indexPath" {
						continue
					}
					cp[k] = v
				}
				clean = append(clean, cp)
			}
		}
		payload["tracks"] = clean
	}
	response.Success(c, payload)
}

// GetIGVTrackURLs returns API-proxied URLs for requested IGV tracks.
func (h *ResultHandler) GetIGVTrackURLs(c *gin.Context) {
	task, db := h.findTask(c)
	if task == nil {
		return
	}
	var req struct {
		Version  string   `json:"version"`
		TrackIDs []string `json:"trackIds"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorBadRequest(c, "invalid igv track request")
		return
	}
	attemptID := taskAttemptID(task)
	var art model.ResultArtifact
	if err := db.Where("task_uuid = ? AND execution_attempt_id = ? AND kind = ?", task.UUID, attemptID, "igv").First(&art).Error; err != nil {
		response.ErrorNotFound(c, "igv session not found")
		return
	}
	var payload map[string]interface{}
	_ = json.Unmarshal([]byte(art.PayloadJSON), &payload)
	wanted := map[string]bool{}
	for _, id := range req.TrackIDs {
		wanted[id] = true
	}
	out := make([]gin.H, 0)
	if tracks, ok := payload["tracks"].([]interface{}); ok {
		for _, t := range tracks {
			tm, ok := t.(map[string]interface{})
			if !ok {
				continue
			}
			id, _ := tm["id"].(string)
			if len(wanted) > 0 && !wanted[id] {
				continue
			}
			baseURL := fmt.Sprintf("/v1/tasks/%s/results/igv/file?trackId=%s&kind=data", url.PathEscape(task.UUID), url.QueryEscape(id))
			entry := gin.H{"id": id, "url": baseURL}
			if hasIdx, _ := tm["hasIndex"].(bool); hasIdx {
				entry["indexURL"] = fmt.Sprintf("/v1/tasks/%s/results/igv/file?trackId=%s&kind=index", url.PathEscape(task.UUID), url.QueryEscape(id))
			}
			out = append(out, entry)
		}
	}
	response.Success(c, gin.H{
		"transport": "api",
		"tracks":    out,
		"expiresAt": time.Now().UTC().Add(1 * time.Hour).Format(time.RFC3339),
	})
}

// ServeIGVFile serves Range-capable BAM/BAI/VCF files for IGV.js.
func (h *ResultHandler) ServeIGVFile(c *gin.Context) {
	task, db := h.findTask(c)
	if task == nil {
		return
	}
	trackID := strings.TrimSpace(c.Query("trackId"))
	kind := firstNonEmpty(c.Query("kind"), "data")
	attemptID := taskAttemptID(task)
	var art model.ResultArtifact
	if err := db.Where("task_uuid = ? AND execution_attempt_id = ? AND kind = ?", task.UUID, attemptID, "igv").First(&art).Error; err != nil {
		response.ErrorNotFound(c, "igv session not found")
		return
	}
	var payload map[string]interface{}
	_ = json.Unmarshal([]byte(art.PayloadJSON), &payload)
	var targetPath string
	if tracks, ok := payload["tracks"].([]interface{}); ok {
		for _, t := range tracks {
			tm, ok := t.(map[string]interface{})
			if !ok || fmt.Sprint(tm["id"]) != trackID {
				continue
			}
			if kind == "index" {
				targetPath, _ = tm["indexPath"].(string)
			} else {
				targetPath, _ = tm["filePath"].(string)
			}
			break
		}
	}
	if targetPath == "" {
		response.ErrorNotFound(c, "igv track file not found")
		return
	}
	f, err := os.Open(targetPath)
	if err != nil {
		response.ErrorNotFound(c, "igv file inaccessible")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		response.ErrorInternal(c, "stat failed")
		return
	}
	http.ServeContent(c.Writer, c.Request, filepath.Base(targetPath), st.ModTime(), f)
}

// GetIGVSnapshot returns unavailable status when no snapshot is stored yet.
func (h *ResultHandler) GetIGVSnapshot(c *gin.Context) {
	if task, _ := h.findTask(c); task == nil {
		return
	}
	response.Success(c, gin.H{"available": false, "locus": c.Query("locus")})
}
