package handler

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

type reportMetric struct {
	Key   string  `json:"key"`
	Value float64 `json:"value"`
	Unit  string  `json:"unit"`
}
type reportQC struct {
	MemberID   string         `json:"memberId"`
	MemberRole string         `json:"memberRole"`
	Metrics    []reportMetric `json:"metrics"`
}

type reportSnapshot struct {
	QC         []reportQC          `json:"qc"`
	Task       string              `json:"task"`
	Attempt    string              `json:"attempt"`
	Reference  string              `json:"reference"`
	Pipeline   string              `json:"pipeline"`
	Template   string              `json:"template"`
	Tumor      string              `json:"tumor"`
	Normal     string              `json:"normal"`
	CancerType string              `json:"cancerType"`
	SampleType string              `json:"sampleType"`
	Variants   []map[string]string `json:"variants"`
}

// Use the same row identities as interpretation history, but only include
// currently focused rows from the active dataset. Never serialize file paths.
func snapshot(ctx context.Context, db *gorm.DB, t *coremodel.Task) (reportSnapshot, error) {
	s := reportSnapshot{QC: []reportQC{}, Task: t.UUID, Attempt: taskAttemptID(t), Tumor: t.InternalID, Pipeline: t.Pipeline, Template: t.Template, Variants: []map[string]string{}}
	var input struct {
		Normal string `json:"normal_sample_internal_id"`
	}
	_ = json.Unmarshal([]byte(t.InputJSON), &input)
	s.Normal = input.Normal
	if t.SampleID != "" {
		var sample model.Sample
		if err := db.Select("sample_type", "cancer_type").Where("uuid = ?", t.SampleID).Limit(1).Find(&sample).Error; err != nil {
			return s, err
		}
		s.CancerType, s.SampleType = sample.CancerType, sample.SampleType
	}
	scope := func() *gorm.DB { return db.Where("task_uuid = ? AND execution_attempt_id = ?", s.Task, s.Attempt) }
	var rows []model.ResultRowAdjustment
	if err := scope().Order("table_key, row_id").Find(&rows).Error; err != nil {
		return s, err
	}
	var datasets []model.ResultDataset
	if err := scope().Find(&datasets).Error; err != nil {
		return s, err
	}
	current := map[string]model.ResultDataset{}
	for _, d := range datasets {
		current[d.TableKey] = d
	}
	kinds := []string{"context"}
	type selection struct {
		row  model.ResultRowAdjustment
		note string
	}
	var selected []selection
	for _, a := range rows {
		var adj struct {
			Focused        bool
			Interpretation string
		}
		if err := json.Unmarshal([]byte(a.AdjustmentsJSON), &adj); err != nil {
			return s, err
		}
		if !adj.Focused {
			continue
		}
		if _, ok := current[a.TableKey]; !ok {
			kinds = append(kinds, a.TableKey)
		}
		selected = append(selected, selection{a, adj.Interpretation})
	}
	var artifacts []model.ResultArtifact
	if err := scope().Where("kind IN ?", kinds).Find(&artifacts).Error; err != nil {
		return s, err
	}
	sources := map[string]map[string]map[string]any{}
	for _, a := range artifacts {
		var data map[string]any
		if err := json.Unmarshal([]byte(a.PayloadJSON), &data); err != nil {
			return s, err
		}
		if a.Kind == "context" {
			s.Reference = HistoryReference(data)
			var context struct {
				QC []reportQC `json:"qc"`
			}
			if err := json.Unmarshal([]byte(a.PayloadJSON), &context); err != nil {
				return s, err
			}
			for _, member := range context.QC {
				if member.MemberRole != "tumor" && member.MemberRole != "normal" {
					continue
				}
				s.QC = append(s.QC, member)
				if member.MemberRole == "tumor" && s.Tumor == "" {
					s.Tumor = member.MemberID
				}
				if member.MemberRole == "normal" && s.Normal == "" {
					s.Normal = member.MemberID
				}
			}
			continue
		}
		current[a.Kind] = model.ResultDataset{DataVersion: a.DataVersion}
		sources[a.Kind] = HistorySources(data)
	}
	var entries []HistoryEntry
	for _, sel := range selected {
		a := sel.row
		d, ok := current[a.TableKey]
		if !ok || a.DatasetVersion != d.DataVersion {
			continue
		}
		entries = append(entries, HistoryEntry{Adjustment: a, Dataset: d, Source: sources[a.TableKey][a.RowID]})
		s.Variants = append(s.Variants, map[string]string{"table": a.TableKey, "id": a.RowID, "version": a.DatasetVersion, "adjustmentVersion": fmt.Sprint(a.Version), "dataset": d.ID, "interpretation": sel.note})
	}
	if err := readHistoryRows(ctx, entries); err != nil {
		return s, err
	}
	for i, e := range entries {
		if e.Source == nil {
			return s, errors.New("missing focused row")
		}
		fields, _, _ := historyFields(e.Adjustment.TableKey, s.Reference, e.Source)
		for k, v := range fields {
			if v != "" {
				s.Variants[i][k] = v
			}
		}
		for _, k := range []string{"HGVS_c", "HGVS_p", "Transcript"} {
			if v, ok := e.Source[k].(string); ok && v != "" {
				s.Variants[i][k] = v
			}
		}
	}
	return s, nil
}

func (s reportSnapshot) hash() string {
	b, _ := json.Marshal(s.wire())
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func validWorkbook(data []byte) bool {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) > 2048 || !bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		return false
	}
	var types, book, sheet bool
	budget := uint64(96 << 20)
	for _, part := range z.File {
		if part.UncompressedSize64 > budget || strings.Contains(strings.ToLower(part.Name), "vbaproject") {
			return false
		}
		budget -= part.UncompressedSize64
		switch part.Name {
		case "[Content_Types].xml":
			types = true
		case "xl/workbook.xml":
			book = true
		default:
			if strings.HasPrefix(part.Name, "xl/worksheets/") && strings.HasSuffix(part.Name, ".xml") {
				sheet = true
			}
		}
	}
	return types && book && sheet
}

func (s reportSnapshot) workbook() ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	if err := f.SetSheetName("Sheet1", "Somatic"); err != nil {
		return nil, err
	}
	if _, err := f.NewSheet("Variants"); err != nil {
		return nil, err
	}
	style, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Color: "FFFFFF"}, Fill: excelize.Fill{Type: "pattern", Color: []string{"155E75"}, Pattern: 1}})
	if err != nil {
		return nil, err
	}
	write := func(sheet string, row int, values ...string) error {
		for i, v := range values {
			cell, err := excelize.CoordinatesToCellName(i+1, row)
			if err != nil {
				return err
			}
			if len([]rune(v)) > 32767 {
				return errors.New("cell too long")
			}
			if err = f.SetCellStr(sheet, cell, v); err != nil {
				return err
			}
			if row == 1 {
				if err = f.SetCellStyle(sheet, cell, cell, style); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for i, v := range [][]string{{"ZhiJi", "Somatic · Focused findings"}, {"Task", s.Task}, {"Attempt", s.Attempt}, {"Workflow", s.Pipeline}, {"Template", s.Template}, {"Reference", s.Reference}, {"Tumor", s.Tumor}, {"Normal", s.Normal}, {"Cancer type", s.CancerType}, {"Sample type", s.SampleType}, {"Snapshot SHA-256", s.hash()}} {
		if err = write("Somatic", i+1, v...); err != nil {
			return nil, err
		}
	}
	if _, err := f.NewSheet("QC"); err != nil {
		return nil, err
	}
	if err = write("QC", 1, "Role", "Sample", "Metric", "Value", "Unit"); err != nil {
		return nil, err
	}
	n := 2
	for _, member := range s.QC {
		for _, metric := range member.Metrics {
			if err = write("QC", n, member.MemberRole, member.MemberID, metric.Key, fmt.Sprint(metric.Value), metric.Unit); err != nil {
				return nil, err
			}
			n++
		}
	}
	_ = f.SetColWidth("QC", "A", "E", 24)
	cols := strings.Fields("table gene chromosome position ref alt Transcript HGVS_c HGVS_p tumorVaf normalVaf classification startPosition endPosition event copies fraction loh gene5 gene3 exon5 exon3 breakpoint5 breakpoint3 frame status locus genotype gnomadAF interpretation id version")
	if err = write("Variants", 1, cols...); err != nil {
		return nil, err
	}
	for i, v := range s.Variants {
		values := make([]string, len(cols))
		for j, k := range cols {
			values[j] = v[k]
		}
		if err = write("Variants", i+2, values...); err != nil {
			return nil, err
		}
	}
	_ = f.SetColWidth("Somatic", "A", "A", 24)
	_ = f.SetColWidth("Somatic", "B", "B", 76)
	_ = f.SetColWidth("Variants", "A", "AC", 18)
	_ = f.SetColWidth("Variants", "AD", "AF", 56)
	_ = f.SetPanes("Variants", &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	b, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func (s reportSnapshot) wire() map[string]any {
	focused := []map[string]any{}
	datasets := []map[string]string{}
	seen := map[string]bool{}
	for _, row := range s.Variants {
		if !seen[row["table"]] {
			datasets = append(datasets, map[string]string{"id": row["dataset"], "table": row["table"], "version": row["version"]})
			seen[row["table"]] = true
		}
		original := map[string]string{}
		for k, v := range row {
			switch k {
			case "id", "version", "table", "dataset", "interpretation", "adjustmentVersion":
				continue
			}
			original[k] = v
		}
		version, _ := strconv.ParseUint(row["adjustmentVersion"], 10, 64)
		focused = append(focused, map[string]any{"table": row["table"], "row_id": row["id"], "dataset_version": row["version"], "adjustment_version": version, "original": original, "interpretation": map[string]any{"focused": true, "interpretation": row["interpretation"]}})
	}
	members := []map[string]string{}
	for _, m := range s.QC {
		members = append(members, map[string]string{"internalId": m.MemberID, "role": m.MemberRole})
	}
	return map[string]any{"qc": s.QC, "members": members, "contract": model.ReportContract, "task_uuid": s.Task, "attempt_id": s.Attempt, "reference": s.Reference, "pipeline": s.Pipeline, "template": s.Template, "tumor": s.Tumor, "normal": s.Normal, "cancer_type": s.CancerType, "sample_type": s.SampleType, "datasets": datasets, "focused_variants": focused}
}
