package service

import (
	"context"
	"errors"
	"log"
	"os"
	"strconv"
	"sync"
	"time"

	octapp "github.com/SchemaBio/Octopus/pkg/app"
	"github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Only new, explicitly managed tasks participate. In particular, importing a
// historical task or starting a server with old queued rows must not run WDL.
const runtimeOrigin = "zhiji"
const runtimeLease = 2 * time.Minute

var ErrRuntimeConflict = errors.New("unsupported action or task state has changed")

type Runtime struct {
	deps  *octapp.CoreDeps
	limit int
	wake  chan struct{}
}

func NewRuntime(deps *octapp.CoreDeps) *Runtime {
	limit := deps.Config.Task.MaxConcurrent
	if n, err := strconv.Atoi(os.Getenv("ZHIJI_MAX_CONCURRENT")); err == nil && n >= 1 && n <= 128 {
		limit = n
	}
	return &Runtime{deps: deps, limit: max(limit, 1), wake: make(chan struct{}, 1)}
}

func (r *Runtime) signal() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// Start returns a shutdown callback that also works if the HTTP listener
// cannot be opened and the parent context has not yet been cancelled.
func (r *Runtime) Start(parent context.Context) func() {
	if r.deps.Config.IsSaaS() || r.deps.DB == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(parent)
	var jobs sync.WaitGroup
	jobs.Add(2)
	go func() {
		defer jobs.Done()
		timer := time.NewTicker(2 * time.Second)
		defer timer.Stop()
		for ctx.Err() == nil {
			for i := 0; i < r.limit && ctx.Err() == nil; i++ {
				task, err := r.claim(ctx)
				if err != nil {
					if ctx.Err() == nil {
						log.Printf("somatic scheduler: %v", err)
					}
					break
				}
				if task == nil {
					break
				}
				jobs.Add(1)
				go func() {
					defer jobs.Done()
					defer r.signal()
					if task.Status == coremodel.TaskStatusCompleted {
						r.importResults(ctx, task)
					} else {
						r.execute(ctx, task)
					}
				}()
			}
			select {
			case <-timer.C:
			case <-r.wake:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		defer jobs.Done()
		timer := time.NewTicker(10 * time.Second)
		defer timer.Stop()
		for ctx.Err() == nil {
			if err := r.recoverAndCheck(ctx); err != nil && ctx.Err() == nil {
				log.Printf("somatic queue maintenance: %v", err)
			}
			select {
			case <-timer.C:
			case <-ctx.Done():
				return
			}
		}
	}()
	return func() { cancel(); jobs.Wait() }
}

func runtimeTasks(db *gorm.DB) *gorm.DB {
	return db.Model(&coremodel.Task{}).Where("origin = ? AND interpretation_completed_at IS NULL", runtimeOrigin).
		Where("executor IN ?", []coremodel.ExecutorType{coremodel.ExecutorLocal, coremodel.ExecutorSlurm, coremodel.ExecutorLSF})
}

func taskAttempt(db *gorm.DB, t *coremodel.Task) *gorm.DB {
	return runtimeTasks(db).Where("uuid = ? AND execution_attempt_id = ?", t.UUID, t.ExecutionAttemptID)
}

// Serialize admission across replicas, but never hold a connection or row
// lock over a workflow run. Imports consume the same bounded capacity.
func (r *Runtime) claim(ctx context.Context) (*coremodel.Task, error) {
	var claimed *coremodel.Task
	err := r.deps.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var locked bool
		if err := tx.Raw("SELECT pg_try_advisory_xact_lock(hashtext('zhiji.runtime.admission'))").Scan(&locked).Error; err != nil || !locked {
			return err
		}
		var active int64
		if err := runtimeTasks(tx).Where("status = ? OR (status = ? AND result_import_status = ?)", coremodel.TaskStatusRunning, coremodel.TaskStatusCompleted, coremodel.ResultImportStatusRunning).Count(&active).Error; err != nil || active >= int64(r.limit) {
			return err
		}
		var task coremodel.Task
		result := runtimeTasks(tx).Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("status = ? OR (status = ? AND result_import_status = ?)", coremodel.TaskStatusQueued, coremodel.TaskStatusCompleted, coremodel.ResultImportStatusPending).
			Order("created_at, id").Limit(1).Find(&task)
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		now := time.Now().UTC()
		patch := map[string]any{"phase_updated_at": now, "error": "", "execution_reason_code": ""}
		if task.Status == coremodel.TaskStatusCompleted {
			patch["execution_phase"] = "archiving"
			patch["result_import_status"] = coremodel.ResultImportStatusRunning
			patch["result_import_attempts"] = task.ResultImportAttempts + 1
			patch["result_import_started_at"] = now
			patch["result_import_error"] = ""
		} else {
			if task.ExecutionAttemptID == "" {
				patch["execution_attempt_id"] = uuid.NewString()
			}
			patch["status"] = coremodel.TaskStatusRunning
			patch["progress"] = 1
			patch["started_at"] = now
			patch["finished_at"] = nil
			patch["execution_phase"] = "dispatching"
		}
		if err := tx.Model(&task).Updates(patch).Error; err != nil {
			return err
		}
		claimed = &task
		return nil
	})
	return claimed, err
}

func (r *Runtime) Action(ctx context.Context, task *coremodel.Task, action string) error {
	if task == nil || task.UUID == "" || r.deps.Config.IsSaaS() {
		return ErrRuntimeConflict
	}
	var current coremodel.Task
	err := r.deps.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("uuid = ? AND external_org_id = ?", task.UUID, task.ExternalOrgID).First(&current).Error; err != nil {
			return err
		}
		if task.ExecutionAttemptID != current.ExecutionAttemptID {
			return ErrRuntimeConflict
		}
		patch, err := runtimeAction(current, action, time.Now().UTC())
		if err != nil {
			return err
		}
		if len(patch) == 0 {
			return nil
		}
		if err := tx.Model(&current).Updates(patch).Error; err != nil {
			return err
		}
		return tx.First(&current, "uuid = ?", task.UUID).Error
	})
	if err == nil {
		*task = current
		r.signal()
	}
	return err
}

func runtimeAction(task coremodel.Task, action string, now time.Time) (map[string]any, error) {
	if task.InterpretationCompletedAt != nil || task.Origin != runtimeOrigin || task.Executor == coremodel.ExecutorCVM || task.Executor == coremodel.ExecutorExample {
		return nil, ErrRuntimeConflict
	}
	p := map[string]any{"phase_updated_at": now}
	switch action {
	case "start":
		if task.Status == coremodel.TaskStatusQueued {
			return nil, nil
		}
		if task.Status != coremodel.TaskStatusWaitingData {
			return nil, ErrRuntimeConflict
		}
		p["status"] = coremodel.TaskStatusQueued
		p["execution_phase"] = "idle"
	case "stop":
		switch task.Status {
		case coremodel.TaskStatusRunning:
			// The owning process observes the committed phase and reaps its own
			// child before acknowledging cancellation. Never kill by a stale PID.
			p["execution_phase"] = "terminating"
		case coremodel.TaskStatusWaitingData, coremodel.TaskStatusQueued:
			p["status"] = coremodel.TaskStatusCancelled
			p["execution_phase"] = "terminal"
			p["finished_at"] = now
		default:
			return nil, ErrRuntimeConflict
		}
	case "retry":
		if task.Status != coremodel.TaskStatusFailed && task.Status != coremodel.TaskStatusCancelled {
			return nil, ErrRuntimeConflict
		}
		p["status"] = coremodel.TaskStatusQueued
		p["execution_phase"] = "idle"
		p["execution_reason_code"] = ""
		p["execution_attempt_id"] = uuid.NewString()
		p["result_import_status"] = coremodel.ResultImportStatusPending
		p["result_import_attempts"] = 0
		p["result_import_error"] = ""
		p["result_import_started_at"] = nil
		p["result_imported_at"] = nil
		p["retry_started_at"] = now
		p["started_at"] = nil
		p["finished_at"] = nil
		p["log_path"] = ""
		p["output_dir"] = ""
		p["error"] = ""
		p["PID"] = 0
		p["progress"] = 0
	case "import-retry":
		if task.Status != coremodel.TaskStatusCompleted || task.ResultImportStatus != coremodel.ResultImportStatusFailed {
			return nil, ErrRuntimeConflict
		}
		p["result_import_status"] = coremodel.ResultImportStatusPending
		p["result_import_error"] = ""
		p["execution_phase"] = "archiving"
		p["execution_reason_code"] = ""
	default:
		return nil, ErrRuntimeConflict
	}
	return p, nil
}

// An expired process lease is not permission to start a duplicate analysis.
// Abandoned runs are marked failed for explicit retry. A finished workflow can
// resume its idempotent import without rerunning miniwdl.
func (r *Runtime) recoverAndCheck(ctx context.Context) error {
	db := r.deps.DB.WithContext(ctx)
	err := db.Transaction(func(tx *gorm.DB) error {
		var stale []coremodel.Task
		if err := runtimeTasks(tx).Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("status = ? OR (status = ? AND result_import_status = ?)", coremodel.TaskStatusRunning, coremodel.TaskStatusCompleted, coremodel.ResultImportStatusRunning).
			Where("COALESCE(phase_updated_at,updated_at) < ?", time.Now().UTC().Add(-runtimeLease)).Limit(100).Find(&stale).Error; err != nil {
			return err
		}
		for _, t := range stale {
			var patch map[string]any
			if t.Status == coremodel.TaskStatusCompleted {
				patch = map[string]any{"result_import_status": coremodel.ResultImportStatusPending, "phase_updated_at": time.Now().UTC()}
			} else {
				patch = runtimeFinish(t.ExecutionPhase, errors.New("workflow worker interrupted; verify the executor before retrying"), time.Now().UTC())
			}
			if err := tx.Model(&t).Updates(patch).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	var waiting []coremodel.Task
	if err := runtimeTasks(db).Where("status = ?", coremodel.TaskStatusWaitingData).Order("created_at").Find(&waiting).Error; err != nil {
		return err
	}
	for i := range waiting {
		t := &waiting[i]
		_, assets, err := ResolveTaskAssets(ctx, r.deps, t)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, ErrWaitingData) {
			continue
		}
		patch := map[string]any{"status": coremodel.TaskStatusQueued, "execution_phase": "idle", "phase_updated_at": time.Now().UTC()}
		if err != nil {
			patch = runtimeFinish("idle", err, time.Now().UTC())
		}
		// Do not attach newly arrived files after cancellation, retry or deletion.
		ready := err == nil
		if err := db.Transaction(func(tx *gorm.DB) error {
			res := taskAttempt(tx, t).Where("status = ?", coremodel.TaskStatusWaitingData).Updates(patch)
			if res.Error != nil || res.RowsAffected == 0 || !ready {
				return res.Error
			}
			return BindTaskAssets(tx, t, assets)
		}); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			log.Printf("cannot refresh task %s: %v", t.UUID, err)
			continue
		}
		if ready {
			r.signal()
		}
	}
	return nil
}

func runtimeFinish(phase string, err error, now time.Time) map[string]any {
	p := map[string]any{"PID": 0, "finished_at": now, "execution_phase": "terminal", "phase_updated_at": now}
	switch {
	case phase == "terminating":
		p["status"] = coremodel.TaskStatusCancelled
	case errors.Is(err, ErrWaitingData):
		p["status"] = coremodel.TaskStatusWaitingData
		p["started_at"] = nil
		p["finished_at"] = nil
		p["progress"] = 0
		p["execution_phase"] = "idle"
	case err != nil:
		p["status"] = coremodel.TaskStatusFailed
		p["error"] = err.Error()
	default:
		p["status"] = coremodel.TaskStatusCompleted
		p["result_import_status"] = coremodel.ResultImportStatusPending
		p["progress"] = 99
		p["execution_phase"] = "archiving"
	}
	return p
}

func (r *Runtime) execute(ctx context.Context, task *coremodel.Task) {
	err := r.runWorkflow(ctx, task)
	// Once process exit is observed, persist it even during graceful shutdown.
	finalize, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	saveErr := r.deps.DB.WithContext(finalize).Transaction(func(tx *gorm.DB) error {
		var current coremodel.Task
		if err := taskAttempt(tx, task).Clauses(clause.Locking{Strength: "UPDATE"}).Where("status = ?", coremodel.TaskStatusRunning).First(&current).Error; err != nil {
			return err
		}
		return tx.Model(&current).Updates(runtimeFinish(current.ExecutionPhase, err, time.Now().UTC())).Error
	})
	if saveErr != nil {
		log.Printf("cannot finalize workflow %s: %v", task.UUID, saveErr)
	}
}
