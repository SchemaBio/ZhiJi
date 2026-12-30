package service

import (
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	cm "github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/sepiida"
)

func TestLocalUploadValidation(t *testing.T) {
	const good = "@r\nAC\n+\n!!\n"
	const header = "##fileformat=VCFv4.2\n#CHROM\tPOS\tID\tREF\tALT\tQUAL\tFILTER\tINFO\n"
	var zipped bytes.Buffer
	gz := gzip.NewWriter(&zipped)
	if _, err := gz.Write([]byte(good)); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, body string
		read       cm.ReadType
		valid      bool
	}{
		{"S1_R1.fastq.gz", zipped.String(), "read1", true},
		{"truncated.fastq.gz", zipped.String()[:zipped.Len()-2], "read1", false},
		{"wrong.fastq.gz", good, "read1", false},
		{"unpaired.fq", "@r\nAC\n+\n!\n", "read1", false},
		{"region.bed", "chr1\t1\t3\n", "bed", true},
		{"empty.bed", "chr1\t3\t3\n", "bed", false},
		{"variants.vcf", header + "1\t42\t.\tA\tT\t50\tPASS\t.\n", "vcf", true},
		{"broken.vcf", header + "1\t42\n", "vcf", false},
	} {
		digest, err := ValidateUpload(t.Context(), strings.NewReader(tc.body), tc.name, tc.read)
		if tc.valid != (err == nil) || tc.valid && len(digest) != 64 {
			t.Errorf("%s: digest %q err %v", tc.name, digest, err)
		}
	}
}

func TestRuntimeStateGuards(t *testing.T) {
	now := time.Now()
	task := cm.Task{Origin: "zhiji", Status: cm.TaskStatusRunning, Executor: cm.ExecutorLocal, ExecutionAttemptID: "attempt"}
	patch, err := runtimeAction(task, "stop", now)
	if err != nil || patch["execution_phase"] != "terminating" {
		t.Fatal(patch, err)
	}
	if runtimeFinish("terminating", nil, now)["status"] != cm.TaskStatusCancelled {
		t.Fatal("stop lost to process exit")
	}
	if runtimeFinish("running", ErrWaitingData, now)["status"] != cm.TaskStatusWaitingData {
		t.Fatal("missing data must wait")
	}
	if _, err := runtimeAction(task, "retry", now); !errors.Is(err, ErrRuntimeConflict) {
		t.Fatal("retry accepted while active")
	}
	task.Status = cm.TaskStatusFailed
	task.InterpretationCompletedAt = &now
	if _, err := runtimeAction(task, "retry", now); !errors.Is(err, ErrRuntimeConflict) {
		t.Fatal("retry accepted while locked")
	}
	task.InterpretationCompletedAt = nil
	task.Origin = ""
	if _, err := runtimeAction(task, "retry", now); !errors.Is(err, ErrRuntimeConflict) {
		t.Fatal("adopted historical task")
	}
}

func TestProgressBelongsToCurrentAttempt(t *testing.T) {
	task := cm.Task{Origin: "zhiji", UUID: "task", ExecutionAttemptID: "attempt"}
	wf := sepiida.Workflow{ID: "wf", UUID: task.UUID, OutputDir: "/output/task/old/run"}
	steps := []sepiida.Task{{WorkflowID: "wf", Status: sepiida.StatusSuccess}, {WorkflowID: "wf"}, {WorkflowID: "other", Status: sepiida.StatusSuccess}}
	if runtimeProgress(&task, &wf, steps) != 0 {
		t.Fatal("accepted previous attempt")
	}
	wf.OutputDir = "/output/task/attempt/run"
	if progress := runtimeProgress(&task, &wf, steps); progress != 49 {
		t.Fatalf("progress %d", progress)
	}
}

func TestRejectCrossAttemptFiles(t *testing.T) {
	root := t.TempDir()
	task := cm.Task{UUID: "task", ExecutionAttemptID: "attempt", InternalID: "T1", Pipeline: "builtin-tumor-single-hg38"}
	dir, err := runtimeDirectory(root, &task, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = runtimeDirectory(root, &task, true); err == nil {
		t.Fatal("reused output directory")
	}
	if err = os.WriteFile(filepath.Join(dir, "..", "other.vcf"), []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	manifest := `{"prefix":"T1","pipeline":"Cancer_TumorOnly","status":"Success","snv_vcf":"../other.vcf"}`
	if err = os.WriteFile(filepath.Join(dir, "summary.json"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = runtimeImportOptions(root, &task); err == nil || !strings.Contains(err.Error(), "snv_vcf") {
		t.Fatalf("expected out-of-attempt file rejection, got %v", err)
	}
}

func TestRuntimeOutputPrefixes(t *testing.T) {
	const id = "d95ce05b-8a38-4274-90c7-1298706a638a"
	for _, prefix := range []string{id, "T1", "unrelated"} {
		t.Run(prefix, func(t *testing.T) {
			root := t.TempDir()
			task := cm.Task{UUID: id, ExecutionAttemptID: "attempt", InternalID: "T1", Pipeline: "builtin-tumor-single-hg38"}
			dir, err := runtimeDirectory(root, &task, true)
			if err != nil {
				t.Fatal(err)
			}
			for name, data := range map[string]string{
				"summary.json": `{"prefix":"` + prefix + `","pipeline":"Cancer_TumorOnly","status":"Success","snv_vcf":"result.vcf"}`,
				"result.vcf":   "fixture",
				"inputs.json":  `{"TumorOnlyCancer.prefix":"` + prefix + `"}`,
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			opts, err := runtimeImportOptions(root, &task)
			if prefix == "unrelated" {
				if err == nil {
					t.Fatal("accepted unrelated prefix")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if prefix == id && opts.tumorID != "T1" {
				t.Fatal("lost sample label")
			}

		})
	}
}
