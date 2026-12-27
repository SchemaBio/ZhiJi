package handler

import (
	"strings"
	"testing"

	"github.com/SchemaBio/ZhiJi/server/internal/workflow"
	"github.com/xuri/excelize/v2"
)

func TestBatchSheetValidation(t *testing.T) {
	for _, tc := range []struct {
		header []string
		rows   int
		valid  bool
	}{
		{[]string{"样本ID", "流程ID", "对照样本ID"}, 1, true},
		{[]string{"sample_identifier", "pipeline_id", "normal_sample_identifier"}, 100, true},
		{[]string{"样本ID", "流程ID", "sample_id"}, 1, false},
		{[]string{"样本ID", "流程ID", "家系ID"}, 1, false},
		{[]string{"样本ID", "流程ID", "对照样本ID"}, 101, false},
	} {
		f := excelize.NewFile()
		if err := f.SetSheetRow("Sheet1", "A1", &tc.header); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < tc.rows; i++ {
			addr, _ := excelize.CoordinatesToCellName(1, i+2)
			if err := f.SetSheetRow("Sheet1", addr, &[]string{"001", "builtin-tumor-paired-hg38", "002"}); err != nil {
				t.Fatal(err)
			}
		}
		data, err := f.WriteToBuffer()
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
		rows, err := readTaskRows(data)
		if (err == nil) != tc.valid {
			t.Fatalf("%v got %v", tc, err)
		}
		if tc.valid && (len(rows) != tc.rows || rows[0].Number != 2 || rows[0].Sample != "001" || rows[0].Normal != "002") {
			t.Fatalf("invalid preview %v", rows)
		}
	}
	if _, err := readTaskRows(strings.NewReader("invalid")); err == nil {
		t.Fatal("expected invalid workbook")
	}
}

func TestSubmissionUsesOnlyAssetIdentifiers(t *testing.T) {
	entry, _ := workflow.Lookup("builtin-tumor-single-hg38")
	req := createTaskRequest{Inputs: map[string]any{"read_1": "/untrusted", "runtime_config": "untrusted", "bed_asset_id": "asset", "prefix": "ignored"}}
	opts, err := submissionOptions(req, entry)
	if err != nil || len(opts) != 1 || opts["bed_asset_id"] != "asset" {
		t.Fatal(opts, err)
	}
	req.NormalSampleID = "N1"
	if _, err = submissionOptions(req, entry); err == nil {
		t.Fatal("normal sample accepted by single workflow")
	}
}
