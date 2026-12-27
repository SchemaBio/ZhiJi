package handler

import (
	"bytes"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

func TestWorkbookEscapesInterpretedText(t *testing.T) {
	s := reportSnapshot{Tumor: "=1+1", Variants: []map[string]string{{"gene": "=1+1", "table": "cnv-gene", "copies": "6"}}}
	data, err := s.workbook()
	if err != nil || !validWorkbook(data) {
		t.Fatalf("invalid workbook %v", err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for sheet, cell := range map[string]string{"Somatic": "B7", "Variants": "B2"} {
		if value, err := f.GetCellValue(sheet, cell); err != nil || value != "=1+1" {
			t.Fatal("text lost")
		}
		if formula, err := f.GetCellFormula(sheet, cell); err != nil || formula != "" {
			t.Fatal("untrusted formula")
		}
	}
	hash := s.hash()
	s.Variants[0]["copies"] = "4"
	if s.hash() == hash {
		t.Fatal("snapshot did not change")
	}
}

func TestExpiredBAMIsHiddenBeforeCleanup(t *testing.T) {
	now := time.Now()
	payload := map[string]any{"tracks": []any{map[string]any{"id": "normal-bam", "format": "bam"}, map[string]any{"id": "snv-vcf", "format": "vcf"}}}
	filterBAM(payload, &now, now.Add(-time.Nanosecond))
	if len(payload["tracks"].([]any)) != 2 {
		t.Fatal("early expiry")
	}
	filterBAM(payload, &now, now)
	tracks := payload["tracks"].([]any)
	if len(tracks) != 1 || tracks[0].(map[string]any)["id"] != "snv-vcf" {
		t.Fatal("expired track still accessible")
	}
}
