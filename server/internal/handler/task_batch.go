package handler

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/SchemaBio/ZhiJi/server/internal/workflow"
	"github.com/gin-gonic/gin"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

const maxBatchRows = 100
const workbookBytes = 2 << 20

type taskRow struct {
	Number   int    `json:"row_number"`
	Sample   string `json:"sample_identifier"`
	Normal   string `json:"normal_sample_identifier,omitempty"`
	Pipeline string `json:"pipeline_id"`
	Remark   string `json:"remark"`
	VCF      string `json:"vcf_asset_id,omitempty"`
	VCFName  string `json:"vcf_sample_name,omitempty"`
	BED      string `json:"bed_asset_id,omitempty"`
	Pedigree string `json:"pedigree_id"`
}

type taskPreview struct {
	taskRow
	SampleID     string               `json:"sample_id,omitempty"`
	InternalID   string               `json:"sample_internal_id,omitempty"`
	PipelineName string               `json:"pipeline_name,omitempty"`
	Version      string               `json:"pipeline_version,omitempty"`
	Template     string               `json:"template,omitempty"`
	Status       coremodel.TaskStatus `json:"status,omitempty"`
	Minutes      int                  `json:"estimated_minutes"`
	Valid        bool                 `json:"valid"`
	Errors       []string             `json:"errors"`
}

var taskHeaders = map[string]string{
	"样本id": "sample_identifier", "样本编号": "sample_identifier", "sample_id": "sample_identifier", "sample_identifier": "sample_identifier",
	"对照样本id": "normal_sample_identifier", "对照样本编号": "normal_sample_identifier", "normal_sample_id": "normal_sample_identifier", "normal_sample_identifier": "normal_sample_identifier",
	"流程id": "pipeline_id", "pipeline_id": "pipeline_id", "任务备注": "remark", "remark": "remark",
	"vcf文件id": "vcf_asset_id", "vcf_asset_id": "vcf_asset_id", "vcf样本名": "vcf_sample_name", "vcf_sample_name": "vcf_sample_name",
	"bed文件id": "bed_asset_id", "bed_asset_id": "bed_asset_id",
}

func readTaskRows(r io.Reader) ([]taskRow, error) {
	book, err := excelize.OpenReader(io.LimitReader(r, workbookBytes+1), excelize.Options{RawCellValue: true, UnzipSizeLimit: 16 << 20, UnzipXMLSizeLimit: 8 << 20})
	if err != nil {
		return nil, errors.New("invalid or oversized XLSX workbook")
	}
	defer book.Close()
	names := book.GetSheetList()
	if len(names) != 1 {
		return nil, errors.New("expected a single task sheet")
	}
	rows, err := book.Rows(names[0])
	if err != nil {
		return nil, errors.New("invalid worksheet")
	}
	defer rows.Close()
	var out []taskRow
	var columns []string
	for line := 1; rows.Next(); line++ {
		if line > maxBatchRows+1 {
			return nil, fmt.Errorf("maximum %d task rows", maxBatchRows)
		}
		cells, err := rows.Columns(excelize.Options{RawCellValue: true})
		if err != nil || len(cells) > len(taskHeaders) {
			return nil, fmt.Errorf("invalid row %d", line)
		}
		if line == 1 {
			seen := map[string]bool{}
			for _, value := range cells {
				key := taskHeaders[strings.ToLower(strings.TrimSpace(value))]
				if key == "" || seen[key] {
					return nil, errors.New("unknown or duplicate task column")
				}
				columns = append(columns, key)
				seen[key] = true
			}
			if !seen["sample_identifier"] || !seen["pipeline_id"] {
				return nil, errors.New("sample and pipeline columns are required")
			}
			continue
		}
		data := map[string]string{}
		for i, cell := range cells {
			if v := strings.TrimSpace(cell); v != "" {
				if i >= len(columns) || len(v) > 4096 {
					return nil, fmt.Errorf("invalid cell on row %d", line)
				}
				data[columns[i]] = v
			}
		}
		if len(data) == 0 {
			continue
		}
		out = append(out, taskRow{Number: line, Sample: data["sample_identifier"], Normal: data["normal_sample_identifier"], Pipeline: data["pipeline_id"], Remark: data["remark"], VCF: data["vcf_asset_id"], VCFName: data["vcf_sample_name"], BED: data["bed_asset_id"]})
	}
	if rows.Error() != nil || len(out) == 0 {
		return nil, errors.New("empty or unreadable task sheet")
	}
	return out, nil
}

func (row taskRow) request() createTaskRequest {
	return createTaskRequest{SampleID: row.Sample, NormalSampleID: row.Normal, PipelineID: row.Pipeline, Remark: row.Remark, VCFAssetID: row.VCF, VCFSampleName: row.VCFName, BedAssetID: row.BED}
}

func (h *TaskHandler) checkBatch(c *gin.Context, db *gorm.DB, rows []taskRow) ([]taskPreview, int, int) {
	previews := make([]taskPreview, len(rows))
	valid, total := 0, 0
	seen := map[int]bool{}
	for i, row := range rows {
		p := taskPreview{taskRow: row, Errors: []string{}}
		if row.Number < 1 || seen[row.Number] || row.Pedigree != "" {
			p.Errors = append(p.Errors, "invalid row number or unsupported pedigree")
		} else if task, _, err := h.prepareTask(c, db, row.request()); err != nil {
			p.Errors = append(p.Errors, submissionMessage(err))
		} else {
			entry, _ := workflow.Lookup(task.Pipeline)
			p.SampleID, p.InternalID = task.SampleID, task.InternalID
			p.Pipeline, p.PipelineName, p.Template, p.Version = entry.ID, entry.Name, task.Template, task.PipelineVersion
			p.Minutes, p.Status, p.Valid = task.EstimatedMinutes, task.Status, true
			valid++
			total += p.Minutes
		}
		seen[row.Number] = true
		previews[i] = p
	}
	return previews, valid, total
}

func (h *TaskHandler) PreviewBatch(c *gin.Context) {
	if !hasBusinessPermission(c, h.deps, "tasks.manage") {
		return
	}
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, workbookBytes+(64<<10))
	file, err := c.FormFile("file")
	if err != nil || file.Size > workbookBytes || !strings.EqualFold(filepath.Ext(file.Filename), ".xlsx") {
		response.ErrorBadRequest(c, "expected XLSX file up to 2 MiB")
		return
	}
	f, err := file.Open()
	if err != nil {
		response.ErrorBadRequest(c, "unable to open workbook")
		return
	}
	defer f.Close()
	rows, err := readTaskRows(f)
	if err != nil {
		response.ErrorBadRequest(c, err.Error())
		return
	}
	previews, valid, total := h.checkBatch(c, db, rows)
	response.Success(c, gin.H{"rows": previews, "total_rows": len(rows), "valid_rows": valid, "invalid_rows": len(rows) - valid, "total_estimated_minutes": total})
}

func (h *TaskHandler) CreateBatch(c *gin.Context) {
	if !hasBusinessPermission(c, h.deps, "tasks.manage") {
		return
	}
	db := requireDB(c, h.deps)
	if db == nil {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	var req struct {
		Rows []taskRow `json:"rows"`
	}
	if c.ShouldBindJSON(&req) != nil || len(req.Rows) == 0 || len(req.Rows) > maxBatchRows {
		response.ErrorBadRequest(c, "expected 1-100 task rows")
		return
	}
	previews, valid, _ := h.checkBatch(c, db, req.Rows)
	results := make([]gin.H, len(previews))
	failed, created := 0, 0
	for i, p := range previews {
		result := gin.H{"row_number": p.Number, "status": "skipped"}
		if !p.Valid {
			result["status"], result["error"] = "failed", strings.Join(p.Errors, ", ")
			failed++
		} else if valid == len(previews) && failed == 0 {
			task, err := h.createLocal(c, db, p.request())
			if err != nil {
				result["status"], result["error"] = "failed", submissionMessage(err)
				failed++
			} else {
				result["status"], result["task"] = "created", taskDTO(task)
				created++
			}
		}
		results[i] = result
	}
	response.Success(c, gin.H{"results": results, "created_count": created, "failed_count": failed, "skipped_count": len(results) - created - failed})
}
