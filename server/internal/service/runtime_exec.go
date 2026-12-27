package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/pathsafe"
	"github.com/SchemaBio/Octopus/pkg/sepiida"
	"github.com/SchemaBio/Octopus/pkg/taskengine"
	"gorm.io/gorm"
)

// A retry always gets a fresh working directory. Existing task/attempt
// directories may never redirect the worker to another task via a symlink.
func runtimeDirectory(base string, task *coremodel.Task, create bool) (string, error) {
	if strings.TrimSpace(base) == "" {
		return "", errors.New("workflow output directory is required")
	}
	if create {
		if err := os.MkdirAll(base, 0700); err != nil {
			return "", err
		}
	}
	dir, err := pathsafe.RealPath(base)
	if err != nil {
		return "", err
	}
	for i, name := range []string{task.UUID, task.ExecutionAttemptID} {
		if !filepath.IsLocal(name) || name == "." || strings.ContainsAny(name, `/\:`) {
			return "", errors.New("invalid workflow identifier")
		}
		dir = filepath.Join(dir, name)
		if create {
			if err := os.Mkdir(dir, 0700); err != nil && (i == 1 || !os.IsExist(err)) {
				return "", err
			}
		}
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("unsafe or unavailable workflow directory")
		}
	}
	return dir, nil
}

// Sepiida discovers UUID/_LAST. MiniWDL writes its own _LAST one level deeper
// so that each execution attempt, including its outputs.json, stays isolated.
func publishAttempt(dir string) error {
	root := filepath.Dir(dir)
	f, err := os.CreateTemp(root, ".last-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(filepath.Join(filepath.Base(dir), "_LAST"))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(root, "_LAST"))
}

func (r *Runtime) runWorkflow(parent context.Context, task *coremodel.Task) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	entry, inputs, err := ResolveTaskInputs(ctx, r.deps, task)
	if err != nil {
		return err
	}
	cfg := r.deps.Config
	wdl, configFile, err := ResolveWorkflowPaths(cfg, entry, task.Executor)
	if err != nil {
		return err
	}
	dir, err := runtimeDirectory(cfg.Task.OutputDir, task, true)
	if err != nil {
		return err
	}
	body, err := json.Marshal(inputs)
	if err != nil {
		return err
	}
	inputPath := filepath.Join(dir, "inputs.json")
	if err := os.WriteFile(inputPath, body, 0600); err != nil {
		return err
	}
	stdout, err := os.OpenFile(filepath.Join(dir, "miniwdl.stdout.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer stdout.Close()
	stderr, err := os.OpenFile(filepath.Join(dir, "runner.log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer stderr.Close()
	cmd := exec.CommandContext(ctx, taskengine.LocalExecutorPath(cfg, task.Executor), "run", wdl, "-p", filepath.Dir(wdl), "--cfg", configFile, "-i", inputPath, "-d", dir)
	cmd.Dir = filepath.Dir(wdl)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	prepareRuntimeProcess(cmd)
	if err := r.recordRun(ctx, task, map[string]any{"output_dir": dir, "log_path": stderr.Name(), "config_file": configFile}); err != nil {
		return err
	}
	var client *sepiida.Client
	if cfg.Sepiida.Enabled && cfg.Sepiida.ServerURL != "" {
		if err := publishAttempt(dir); err != nil {
			log.Printf("cannot publish workflow %s to Sepiida: %v", task.UUID, err)
		}
		client = sepiida.NewClient(cfg.Sepiida.ServerURL, cfg.Sepiida.QueryKey)
		client.SetTimeout(2 * time.Second)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("launch miniwdl: %w", err)
	}
	if engine := r.deps.TaskEngine; engine != nil {
		engine.Processes().Register(task.UUID, cmd)
		defer engine.Processes().Unregister(task.UUID)
	}
	if err := r.recordRun(ctx, task, map[string]any{"PID": cmd.Process.Pid, "execution_phase": "running", "progress": 2}); err != nil {
		cancel()
		_ = cmd.Wait()
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	lastBeat := time.Now()
	nextProgress := lastBeat
	for {
		select {
		case err := <-done:
			if parent.Err() != nil {
				return parent.Err()
			}
			if err != nil {
				return fmt.Errorf("miniwdl: %w", err)
			}
			return nil
		case <-tick.C:
			updates := map[string]any{}
			if client != nil && !time.Now().Before(nextProgress) {
				nextProgress = time.Now().Add(10 * time.Second)
				wf, steps, err := client.GetWorkflowWithTasks(task.UUID)
				if err == nil {
					if n := runtimeProgress(task, wf, steps); n > 0 {
						updates["progress"] = gorm.Expr("GREATEST(progress, ?)", n)
					}
				}
			}
			// Stop on loss of ownership, explicit cancellation or a sustained
			// database outage, before another worker may expire this lease.
			err := r.recordRun(ctx, task, updates)
			if err == nil {
				lastBeat = time.Now()
				continue
			}
			if errors.Is(err, ErrRuntimeConflict) || ctx.Err() != nil || time.Since(lastBeat) > runtimeLease/2 {
				cancel()
				_ = <-done
				return err
			}
		}
	}
}

func (r *Runtime) recordRun(parent context.Context, task *coremodel.Task, updates map[string]any) error {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	updates["phase_updated_at"] = time.Now().UTC()
	result := taskAttempt(r.deps.DB.WithContext(ctx), task).
		Where("status = ? AND execution_phase <> ?", coremodel.TaskStatusRunning, "terminating").Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrRuntimeConflict
	}
	return nil
}

// CurrentWorkflow rejects stale Sepiida records after retrying a task UUID.
func CurrentWorkflow(task *coremodel.Task, wf *sepiida.Workflow) bool {
	if wf == nil || wf.UUID != task.UUID {
		return false
	}
	if task.Origin != runtimeOrigin {
		return true
	}
	path := "/" + strings.ReplaceAll(wf.OutputDir, `\`, "/") + "/"
	return task.ExecutionAttemptID != "" && strings.Contains(path, "/"+task.UUID+"/"+task.ExecutionAttemptID+"/")
}

func runtimeProgress(task *coremodel.Task, wf *sepiida.Workflow, steps []sepiida.Task) int {
	if !CurrentWorkflow(task, wf) || wf.ID == "" {
		return 0
	}
	finished, total := 0, 0
	for _, s := range steps {
		if s.WorkflowID != wf.ID {
			continue
		}
		total++
		if s.Status == sepiida.StatusSuccess {
			finished++
		}
	}
	if total == 0 {
		return 0
	}
	return 2 + 94*finished/total
}
