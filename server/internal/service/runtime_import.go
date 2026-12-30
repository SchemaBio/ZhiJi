package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/taskengine"
	"github.com/SchemaBio/ZhiJi/server/internal/workflow"
)

// All pointers, manifests and result files must belong to this attempt.
// Read metadata with a fixed upper bound even if MiniWDL produced a long log.
func readRuntimeJSON(dir, path string, out any) (string, error) {
	path, err := taskengine.ResolveRegularFileInsideBase(dir, ResolveHostPath(path))
	if err != nil {
		return "", err
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	const maxJSON = 4 << 20
	raw, err := io.ReadAll(io.LimitReader(file, maxJSON+1))
	if err != nil {
		return "", err
	}
	if len(raw) > maxJSON {
		return "", errors.New("workflow metadata exceeds 4 MiB")
	}
	return path, json.Unmarshal(raw, out)
}

// Archived inputs preserve the reference choice for tasks imported before this field existed.
func SingleCNVReference(archive, uuid, sample string) string {
	if archive == "" || uuid == "" || sample == "" {
		return "unknown"
	}
	var inputs struct {
		Prefix    string  `json:"TumorOnlyCancer.prefix"`
		Reference *string `json:"TumorOnlyCancer.cnvkit_reference"`
	}
	if _, err := readRuntimeJSON(filepath.Join(archive, uuid), "inputs.json", &inputs); err != nil || (inputs.Prefix != sample && inputs.Prefix != uuid) {
		return "unknown"
	}
	if inputs.Reference != nil && strings.TrimSpace(*inputs.Reference) != "" {
		return "external"
	}
	return "flat"
}

func summaryPath(dir, name string) (string, error) {
	for _, p := range []string{filepath.Join("_LAST", "outputs.json"), "outputs.json", "miniwdl.stdout.json"} {
		var outputs map[string]json.RawMessage
		path, err := readRuntimeJSON(dir, p, &outputs)
		if err != nil {
			continue
		}
		if raw, ok := outputs["outputs"]; ok {
			outputs = nil
			if json.Unmarshal(raw, &outputs) != nil {
				continue
			}
		}
		var summary string
		if json.Unmarshal(outputs[name+".summary"], &summary) != nil || summary == "" {
			continue
		}
		summary = ResolveHostPath(summary)
		if !filepath.IsAbs(summary) {
			summary = filepath.Join(filepath.Dir(path), summary)
		}
		return summary, nil
	}
	if path, err := taskengine.ResolveRegularFileInsideBase(dir, "summary.json"); err == nil {
		return path, nil
	}
	return "", fmt.Errorf("missing %s.summary in MiniWDL outputs", name)
}

// Normalize relative paths before calling the existing importer. Its input
// is a new immutable manifest, independent of the server's working directory.
func runtimeImportOptions(base string, task *coremodel.Task) (ImportOptions, error) {
	var opts ImportOptions
	entry, ok := workflow.Lookup(task.Pipeline)
	if !ok || entry.Planned {
		return opts, errors.New("unsupported workflow for import")
	}
	dir, err := runtimeDirectory(base, task, false)
	if err != nil {
		return opts, err
	}
	path, err := summaryPath(dir, entry.Workflow)
	if err != nil {
		return opts, err
	}
	var manifest SummaryManifest
	path, err = readRuntimeJSON(dir, path, &manifest)
	if err != nil {
		return opts, errors.New("invalid or unavailable workflow summary")
	}
	if manifest.Status != "Success" || manifest.Prefix == "" || (manifest.Prefix != task.UUID && manifest.Prefix != task.InternalID) {
		return opts, errors.New("workflow summary status or sample mismatch")
	}
	if (entry.Template == "tumor_single" && manifest.Pipeline != "Cancer_TumorOnly") || (entry.Template == "tumor_paired" && manifest.Pipeline != "Cancer_Pair") {
		return opts, errors.New("workflow summary pipeline mismatch")
	}
	if entry.Template == "tumor_paired" {
		var inputs map[string]any
		if _, err := readRuntimeJSON(dir, "inputs.json", &inputs); err != nil || manifest.Normal == "" || manifest.Normal != inputs[entry.Workflow+".normal"] {
			return opts, errors.New("workflow summary normal sample mismatch")
		}
	} else if manifest.Normal != "" {
		return opts, errors.New("unexpected normal sample in workflow summary")
	}
	if manifest.SNVVCF == "" && manifest.SNVAnnotated == "" {
		return opts, errors.New("workflow summary contains no SNV result")
	}
	// Re-encode the typed manifest to discard unknown keys and normalize tag
	// spelling before validating every file consumed by the importer.
	data, err := json.Marshal(manifest)
	if err != nil {
		return opts, err
	}
	var fields map[string]string
	if err := json.Unmarshal(data, &fields); err != nil {
		return opts, err
	}
	for key, value := range fields {
		switch key {
		case "prefix", "normal", "status", "pipeline", "version", "assembly", "bed":
			// BED is an input reference and may be outside the working tree.
			continue
		}
		filename := ResolveHostPath(value)
		if !filepath.IsAbs(filename) {
			filename = filepath.Join(filepath.Dir(path), filename)
		}
		resolved, err := taskengine.ResolveRegularFileInsideBase(dir, filename)
		if err != nil {
			return opts, fmt.Errorf("unsafe or unavailable workflow result: %s", key)
		}
		fields[key] = resolved
	}
	data, err = json.Marshal(fields)
	if err != nil {
		return opts, err
	}
	out, err := os.MkdirTemp(dir, "results-")
	if err != nil {
		return opts, err
	}
	normalized := filepath.Join(out, "summary.json")
	if err := os.WriteFile(normalized, data, 0600); err != nil {
		return opts, err
	}
	opts = ImportOptions{Automated: true, TaskUUID: task.UUID, AttemptID: task.ExecutionAttemptID, Assembly: entry.ReferenceGenome, SummaryPath: normalized, OutputDir: out}
	if manifest.Prefix == task.UUID {
		opts.tumorID = task.InternalID
		if entry.Template == "tumor_paired" {
			var labels struct {
				Normal string `json:"normal_sample_internal_id"`
			}
			if json.Unmarshal([]byte(task.InputJSON), &labels) == nil {
				opts.normalID = labels.Normal
			}
		}
	}
	return opts, nil
}

func (r *Runtime) importResults(ctx context.Context, task *coremodel.Task) {
	opts, err := runtimeImportOptions(r.deps.Config.Task.OutputDir, task)
	if err == nil {
		_, err = ImportSomaticSummary(ctx, r.deps.DB, opts)
	}
	if err == nil {
		return
	}
	finalize, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	patch := map[string]any{"phase_updated_at": time.Now().UTC(), "execution_phase": "terminal", "result_import_status": coremodel.ResultImportStatusFailed, "result_import_error": err.Error()}
	if ctx.Err() != nil {
		patch["execution_phase"] = "archiving"
		patch["result_import_status"] = coremodel.ResultImportStatusPending
		patch["result_import_error"] = ""
	}
	result := taskAttempt(r.deps.DB.WithContext(finalize), task).
		Where("status = ? AND result_import_status = ? AND result_import_attempts = ?", coremodel.TaskStatusCompleted, coremodel.ResultImportStatusRunning, task.ResultImportAttempts).
		Updates(patch)
	if result.Error != nil {
		log.Printf("cannot record import failure for %s: %v", task.UUID, result.Error)
	}
}
