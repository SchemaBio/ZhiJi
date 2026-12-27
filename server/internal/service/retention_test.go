package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SchemaBio/Octopus/pkg/coremodel"
)

func TestPurgeRegisteredBAMOnly(t *testing.T) {
	base := t.TempDir()
	start := time.Date(2026, 1, 2, 11, 0, 0, 0, time.UTC)
	task := coremodel.Task{UUID: "task", ExecutionAttemptID: "active", Origin: runtimeOrigin, ResultImportedAt: &start, Status: coremodel.TaskStatusPendingInterpretation, ResultImportStatus: coremodel.ResultImportStatusSuccess}
	dir, err := runtimeDirectory(base, &task, true)
	if err != nil {
		t.Fatal(err)
	}
	bam := filepath.Join(dir, "result.bam")
	other := filepath.Join(dir, "unregistered.bam")
	external := filepath.Join(base, "external.bam")
	for _, f := range []string{bam, bam + ".bai", other, external} {
		if err := os.WriteFile(f, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	payload := func(path, index string) string {
		data, _ := json.Marshal(map[string]any{"tracks": []map[string]string{{"id": "tumor-bam", "format": "bam", "filePath": path, "indexPath": index}}})
		return string(data)
	}
	valid := payload(bam, bam+".bai")
	deadline := start.Add(24 * time.Hour)
	if BAMDeadline(&task, 0) != nil || !BAMDeadline(&task, 1).Equal(deadline) {
		t.Fatal("invalid retention")
	}
	if err := PurgeBAM(base, &task, 1, deadline.Add(-time.Second), valid); err != nil {
		t.Fatal(err)
	}
	if err := PurgeBAM(base, &task, 1, deadline, payload(external, "")); err == nil {
		t.Fatal("accepted external file")
	}
	if err := PurgeBAM(base, &task, 1, deadline, payload(bam, other)); err == nil {
		t.Fatal("accepted unrelated index")
	}
	task.Origin = "import"
	if err := PurgeBAM(base, &task, 1, deadline, valid); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bam); err != nil {
		t.Fatal(err)
	}
	task.Origin = runtimeOrigin
	for range 2 {
		if err := PurgeBAM(base, &task, 1, deadline, valid); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{bam, bam + ".bai"} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Fatal("registered file not removed")
		}
	}
	for _, f := range []string{other, external} {
		if _, err := os.Stat(f); err != nil {
			t.Fatal(err)
		}
	}
}
