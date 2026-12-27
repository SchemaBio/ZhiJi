package handler

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/SchemaBio/Octopus/pkg/resultengine"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/gin-gonic/gin"
)

// History is a read-only projection of existing adjustments. No second copy of
// clinical records is required and removed tasks disappear on the next sync.
type HistoryEntry struct {
	Task       gin.H
	Adjustment model.ResultRowAdjustment
	Events     []map[string]interface{}
	Dataset    model.ResultDataset
	Reference  string
	Source     map[string]interface{}
}

func (h *ResultHandler) History(c *gin.Context) {
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	var tasks []coremodel.Task
	if err := applyOrgScope(db.Model(&coremodel.Task{}), c, h.deps).
		Where("expires_at IS NULL OR expires_at > CURRENT_TIMESTAMP").Select("uuid,name,sample_id,internal_id,execution_attempt_id,pipeline,template,updated_at").
		Where("uuid IN (?)", db.Model(&model.ResultRowAdjustment{}).Select("task_uuid")).Find(&tasks).Error; err != nil {
		response.ErrorInternal(c, "history tasks unavailable")
		return
	}
	byTask := map[string]coremodel.Task{}
	ids := []string{}
	for _, task := range tasks {
		byTask[task.UUID] = task
		ids = append(ids, task.UUID)
	}
	q := db.Where("task_uuid IN ?", ids)
	if id := c.Param("focus"); id != "" {
		n, err := strconv.ParseUint(id, 10, 64)
		if err != nil {
			response.ErrorNotFound(c, "unknown focus")
			return
		}
		q = q.Where("id = ?", n)
	} else {
		q = q.Where("table_key = ?", c.Query("table"))
	}
	var adjs []model.ResultRowAdjustment
	if err := q.Find(&adjs).Error; err != nil {
		response.ErrorInternal(c, "history unavailable")
		return
	}
	entries := []HistoryEntry{}
	for _, a := range adjs {
		task := byTask[a.TaskUUID]
		if a.ExecutionAttemptID != taskAttemptID(&task) {
			continue
		}
		entries = append(entries, HistoryEntry{Adjustment: a, Task: gin.H{"uuid": task.UUID, "name": task.Name, "sampleId": task.SampleID, "internalId": task.InternalID, "currentAttempt": a.ExecutionAttemptID, "pipeline": task.Pipeline, "template": task.Template, "updatedAt": task.UpdatedAt}})
	}
	ServeHistory(c, entries, func(batch []HistoryEntry) error {
		groups := map[string][]int{}
		for i, e := range batch {
			groups[e.Adjustment.TaskUUID] = append(groups[e.Adjustment.TaskUUID], i)
		}
		for _, indices := range groups {
			a := batch[indices[0]].Adjustment
			args := []interface{}{a.TaskUUID, a.ExecutionAttemptID}
			const scope = "task_uuid = ? AND execution_attempt_id = ?"
			var arts []model.ResultArtifact
			if err := db.Where(scope, args...).Where("kind IN ?", []string{"context", a.TableKey}).Find(&arts).Error; err != nil {
				return err
			}
			var reference, artifactVersion string
			sources := map[string]map[string]interface{}{}
			for _, art := range arts {
				var data map[string]interface{}
				if err := json.Unmarshal([]byte(art.PayloadJSON), &data); err != nil {
					return err
				}
				if art.Kind == "context" {
					reference = HistoryReference(data)
				} else {
					artifactVersion = art.DataVersion
					sources = HistorySources(data)
				}
			}
			var ds model.ResultDataset
			if err := db.Where(scope, args...).Where("table_name = ?", a.TableKey).Limit(1).Find(&ds).Error; err != nil {
				return err
			}
			var events []model.ResultRowAdjustmentEvent
			rowIDs := []string{}
			lookup := map[string]int{}
			for _, i := range indices {
				row := &batch[i]
				row.Dataset = ds
				row.Reference = reference
				if artifactVersion == row.Adjustment.DatasetVersion {
					row.Source = sources[row.Adjustment.RowID]
				}
				rowIDs = append(rowIDs, row.Adjustment.RowID)
				lookup[row.Adjustment.RowID] = i
			}
			if err := db.Where(scope, args...).Where("table_key = ? AND row_id IN ?", a.TableKey, rowIDs).Order("created_at DESC").Find(&events).Error; err != nil {
				return err
			}
			for _, ev := range events {
				var before, after map[string]interface{}
				if json.Unmarshal([]byte(ev.BeforeJSON), &before) != nil || json.Unmarshal([]byte(ev.AfterJSON), &after) != nil {
					return fmt.Errorf("invalid audit event")
				}
				item := &batch[lookup[ev.RowID]]
				item.Events = append(item.Events, gin.H{
					"id":        ev.ID,
					"before":    before,
					"after":     after,
					"actor":     ev.Actor,
					"createdAt": ev.CreatedAt,
					"reason":    ev.Reason,
				})
			}
		}
		return nil
	})
}

func HistoryReference(data map[string]interface{}) string {
	ref, _ := data["reference"].(map[string]interface{})
	id, _ := ref["declaredId"].(string)
	return id
}

func HistorySources(data map[string]interface{}) map[string]map[string]interface{} {
	sources := map[string]map[string]interface{}{}
	rows, _ := data["rows"].([]interface{})
	for _, item := range rows {
		row, _ := item.(map[string]interface{})
		values := map[string]interface{}{}
		for _, part := range []string{"values", "variant"} {
			obj, _ := row[part].(map[string]interface{})
			for k, v := range obj {
				values[k] = v
			}
		}
		sources[fmt.Sprint(row["id"])] = values
	}
	return sources
}

func historyTable(table string) bool {
	switch table {
	case "snv-indel", "cnv-gene", "fusion", "hotspot", "cnv-chrom", "germline":
		return true
	}
	return false
}

func ServeHistory(c *gin.Context, entries []HistoryEntry, hydrate func([]HistoryEntry) error) {
	c.Header("Cache-Control", "private, no-store")
	id, table := c.Param("focus"), c.Query("table")
	if id == "" && !historyTable(table) {
		response.ErrorBadRequest(c, "unsupported table")
		return
	}
	selected := make([]HistoryEntry, 0, len(entries))
	for _, e := range entries {
		a := e.Adjustment
		if !historyTable(a.TableKey) || (id != "" && id != fmt.Sprint(a.ID)) || (id == "" && table != a.TableKey) {
			continue
		}
		var changes map[string]interface{}
		if json.Unmarshal([]byte(a.AdjustmentsJSON), &changes) != nil {
			continue
		}
		if _, ok := changes["focused"].(bool); ok {
			selected = append(selected, e)
		}
	}
	sort.Slice(selected, func(i, j int) bool { return selected[i].Adjustment.ID < selected[j].Adjustment.ID })
	// The worker uses HTTP 410 to clear obsolete rows before a full refresh.
	digest := sha256.New()
	for _, e := range selected {
		a := e.Adjustment
		fmt.Fprintf(digest, "%d/%s/%s/%s/%d/%v;", a.ID, a.TaskUUID, a.ExecutionAttemptID, a.RowID, a.Version, e.Task["updatedAt"])
	}
	tag := fmt.Sprintf("%x", digest.Sum(nil))
	start := 0
	if cursor := c.Query("cursor"); id == "" && cursor != "" {
		prefix, n, _ := strings.Cut(cursor, ":")
		offset, err := strconv.Atoi(n)
		if prefix != tag || err != nil || offset < 0 || offset > len(selected) {
			response.Error(c, http.StatusGone, "history changed")
			return
		}
		start = offset
	}
	end := min(start+250, len(selected))
	batch := selected[start:end]
	if len(batch) > 0 {
		if hydrate != nil {
			if err := hydrate(batch); err != nil {
				response.ErrorInternal(c, "cannot load history")
				return
			}
		}
		if err := readHistoryRows(c.Request.Context(), batch); err != nil {
			response.ErrorInternal(c, "cannot load history data")
			return
		}
	}
	rows := []gin.H{}
	tasks := gin.H{}
	for _, e := range batch {
		row := e.historyRow()
		if row == nil {
			continue
		}
		if id != "" {
			response.Success(c, gin.H{"row": row, "events": e.Events})
			return
		}
		rows = append(rows, row)
		tasks[e.Adjustment.TaskUUID] = e.Task
	}
	if id != "" {
		response.ErrorNotFound(c, "focus not found")
		return
	}
	response.Success(c, gin.H{
		"scope":     table,
		"cursor":    fmt.Sprintf("%s:%d", tag, end),
		"watermark": len(selected),
		"complete":  end == len(selected),
		"rows":      rows,
		"tasks":     tasks,
	})
}

func readHistoryRows(ctx context.Context, entries []HistoryEntry) error {
	groups := map[string][]int{}
	for i, e := range entries {
		a, ds := e.Adjustment, e.Dataset
		if ds.FilePath == "" || ds.DataVersion != a.DatasetVersion || a.RowOrdinal == nil {
			continue
		}
		n := *a.RowOrdinal
		if n >= 0 && n < ds.RowCount && resultengine.RowID(ds.ID, ds.ObjectSHA256, n) == a.RowID {
			groups[ds.FilePath] = append(groups[ds.FilePath], i)
		}
	}
	for path, indices := range groups {
		ordinals := []int64{}
		for _, i := range indices {
			ordinals = append(ordinals, *entries[i].Adjustment.RowOrdinal)
		}
		reader, err := resultengine.Open(ctx, filepath.Dir(path), path)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if !regular(path) {
				continue
			}
			return err
		}
		rows, err := reader.ReadRowsByOrdinals(ordinals)
		reader.Close()
		if err != nil {
			return err
		}
		for _, i := range indices {
			entries[i].Source = rows[*entries[i].Adjustment.RowOrdinal]
		}
	}
	return nil
}

func (e HistoryEntry) historyRow() gin.H {
	a := e.Adjustment
	var state map[string]interface{}
	_ = json.Unmarshal([]byte(a.AdjustmentsJSON), &state)
	focused, _ := state["focused"].(bool)
	var first, last, actor interface{}
	for _, ev := range e.Events {
		before, _ := ev["before"].(map[string]interface{})
		after, _ := ev["after"].(map[string]interface{})
		if after["focused"] == true && before["focused"] != true {
			first = ev["createdAt"]
			if last == nil {
				last = first
				actor = ev["actor"]
			}
		}
	}
	if first == nil {
		if !focused {
			return nil
		}
		first = a.UpdatedAt
		last = first
		actor = a.UpdatedBy
	}
	fields, key, known := historyFields(a.TableKey, e.Reference, e.Source)
	if !known {
		key = fmt.Sprintf("source/%d", a.ID)
	}
	return gin.H{
		"id":                    fmt.Sprint(a.ID),
		"table":                 a.TableKey,
		"revision":              a.Version,
		"taskUuid":              a.TaskUUID,
		"attemptId":             a.ExecutionAttemptID,
		"datasetId":             e.Dataset.ID,
		"datasetVersion":        a.DatasetVersion,
		"rowId":                 a.RowID,
		"groupKey":              key,
		"reference":             e.Reference,
		"identityKnown":         known,
		"fields":                fields,
		"focused":               focused,
		"classification":        fields["classification"],
		"focusedClassification": fields["classification"],
		"firstFocusedAt":        first,
		"lastFocusedAt":         last,
		"focusedBy":             actor,
		"updatedAt":             a.UpdatedAt,
		"adjustmentVersion":     a.Version,
		"currentSource":         e.Source != nil,
	}
}

func historyFields(table, reference string, source map[string]interface{}) (map[string]string, string, bool) {
	get := func(keys ...string) string {
		for _, k := range keys {
			if v := source[k]; v != nil && fmt.Sprint(v) != "" {
				return fmt.Sprint(v)
			}
		}
		return ""
	}
	f := map[string]string{
		"chromosome": get("Chromosome", "chromosome"), "position": get("Position", "position"), "gene": get("Gene", "gene"),
		"ref": get("Ref", "ref"), "alt": get("Alt", "alt"), "classification": get("classification", "ClinVar_Sig"),
		"normalVaf": get("normalVaf", "Normal_AF"), "tumorVaf": get("tumorVaf", "Tumor_AF"), "genotype": get("genotype", "Genotype"), "gnomadAF": get("GnomAD_AF"),
		"status": get("status"), "locus": get("locus"),
	}
	keys := []string{"chromosome", "position", "ref", "alt"}
	switch table {
	case "cnv-chrom", "cnv-gene":
		f["startPosition"] = get("Start")
		f["endPosition"] = get("End")
		f["event"] = get("Raw_Call", "Event")
		f["copies"] = get("Copies", "CN_Exact")
		f["fraction"] = get("Fraction")
		f["loh"] = get("LOH_State")
		keys = []string{"chromosome", "startPosition", "endPosition", "event"}
		if table == "cnv-gene" {
			keys = append(keys, "gene")
		}
	case "fusion":
		f["gene5"] = get("Gene_A")
		f["gene3"] = get("Gene_B")
		f["exon5"] = get("Exon_A")
		f["exon3"] = get("Exon_B")
		f["frame"] = get("Reading_Frame")
		for _, end := range []string{"A", "B"} {
			name := "breakpoint5"
			if end == "B" {
				name = "breakpoint3"
			}
			if get("Chrom_"+end) != "" && get("Pos_"+end) != "" {
				f[name] = get("Chrom_"+end) + ":" + get("Pos_"+end)
			}
		}
		keys = []string{"gene5", "gene3", "breakpoint5", "breakpoint3"}
	}
	parts := []string{table, reference}
	known := reference != ""
	for _, k := range keys {
		parts = append(parts, f[k])
		known = known && f[k] != "" && f[k] != "."
	}
	raw, _ := json.Marshal(parts)
	return f, fmt.Sprintf("%x", sha256.Sum256(raw)), known
}
