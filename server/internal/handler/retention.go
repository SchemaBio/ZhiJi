package handler

import (
	"context"
	"errors"
	"log"
	"os"
	"strings"
	"time"

	octapp "github.com/SchemaBio/Octopus/pkg/app"
	cm "github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/SchemaBio/ZhiJi/server/internal/service"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func filterBAM(payload map[string]any, deadline *time.Time, now time.Time) {
	if deadline == nil || payload == nil {
		return
	}
	payload["bamExpiresAt"] = deadline
	if now.Before(*deadline) {
		return
	}
	// Rebuild rather than editing paths so old track URLs cannot still be used.
	for name, v := range payload {
		if !strings.EqualFold(name, "tracks") {
			continue
		}
		tracks, _ := v.([]any)
		kept := []any{}
		for _, item := range tracks {
			track, ok := item.(map[string]any)
			if !ok {
				continue
			}
			id, _ := track["id"].(string)
			format, _ := track["format"].(string)
			if id == "snv-vcf" && strings.EqualFold(format, "vcf") {
				kept = append(kept, item)
			}
		}
		payload[name] = kept
	}
}

func StartRetention(parent context.Context, deps *octapp.CoreDeps) (func(), error) {
	cfg := deps.Config
	cleanData := os.Getenv("ZHIJI_LOCAL_UPLOAD_CLEANUP_ENABLED") == "true"
	cleanBAM := os.Getenv("ZHIJI_LOCAL_BAM_CLEANUP_ENABLED") == "true"
	if cfg.IsSaaS() || deps.DB == nil || (!cleanData && !cleanBAM) {
		return func() {}, nil
	}
	if !cfg.RetentionBackupPolicyVerified || cfg.Storage.Provider != "local" {
		return nil, errors.New("local cleanup requires local storage and RETENTION_BACKUP_POLICY_VERIFIED=true")
	}
	if cleanData && (cfg.Storage.LocalDir == "" || cfg.Storage.RetentionDays <= 0 || cfg.Storage.RetentionDays > 36500) {
		return nil, errors.New("local upload cleanup requires a managed directory and DATA_RETENTION_DAYS between 1 and 36500")
	}
	if cleanBAM && (cfg.Task.OutputDir == "" || cfg.Storage.BAMRetentionDays != 7) {
		return nil, errors.New("local BAM cleanup requires an output directory and BAM_RETENTION_DAYS=7")
	}
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for ctx.Err() == nil {
			now := time.Now().UTC()
			db := deps.DB.WithContext(ctx)
			if cleanData {
				if err := cleanupAssets(db, cfg.Storage.LocalDir, now); err != nil {
					log.Printf("asset retention: %v", err)
				}
			}
			if cleanBAM {
				if err := cleanupAlignments(db, cfg.Task.OutputDir, cfg.Storage.BAMRetentionDays, now); err != nil {
					log.Printf("alignment retention: %v", err)
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() { cancel(); <-done }, nil
}

func cleanupAlignments(db *gorm.DB, base string, days int, now time.Time) error {
	if days <= 0 || days > 36500 {
		return nil
	}
	var tasks []cm.Task
	q := db.Where("origin = ? AND result_import_status = ? AND COALESCE(result_imported_at,finished_at) <= ?", "zhiji", cm.ResultImportStatusSuccess, now.AddDate(0, 0, -days))
	return q.FindInBatches(&tasks, 100, func(_ *gorm.DB, _ int) error {
		for _, candidate := range tasks {
			err := db.Transaction(func(tx *gorm.DB) error {
				var task cm.Task
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&task, "uuid = ? AND execution_attempt_id = ?", candidate.UUID, candidate.ExecutionAttemptID).Error; err != nil {
					return err
				}
				var art model.ResultArtifact
				if err := tx.First(&art, "task_uuid = ? AND execution_attempt_id = ? AND kind = ?", task.UUID, task.ExecutionAttemptID, "igv").Error; err != nil {
					return err
				}
				return service.PurgeBAM(base, &task, days, now, art.PayloadJSON)
			})
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				log.Printf("BAM cleanup skipped for task %s: %v", candidate.UUID, err)
			}
		}
		return db.Statement.Context.Err()
	}).Error
}

func cleanupAssets(db *gorm.DB, base string, now time.Time) error {
	var assets []cm.DataAsset
	eligible := func(tx *gorm.DB) *gorm.DB {
		return tx.Where("provider = ? AND source IN ? AND expires_at <= ? AND status IN ?", cm.UploadProviderLocal, []cm.DataAssetSource{cm.DataAssetSourceUpload, cm.DataAssetSourceLocalImport}, now, []cm.FileStatus{cm.FileStatusCompleted, cm.FileStatusDeleting})
	}
	return eligible(db).FindInBatches(&assets, 100, func(_ *gorm.DB, _ int) error {
		for _, candidate := range assets {
			err := db.Transaction(func(tx *gorm.DB) error {
				var asset cm.DataAsset
				if err := eligible(tx).Clauses(clause.Locking{Strength: "UPDATE"}).First(&asset, candidate.ID).Error; err != nil {
					return err
				}
				if uuid.Validate(asset.UUID) != nil || asset.StorageKey != uploadKey(asset.UUID, service.UploadFileSpec{ReadType: asset.ReadType, FileName: asset.FileName}) {
					return errors.New("unexpected managed storage key")
				}
				if err := ensureAssetUnused(tx, asset); err != nil {
					return err
				}
				var linked int64
				if err := tx.Model(&model.Sample{}).Where("read1_asset_id = ? OR read2_asset_id = ?", asset.UUID, asset.UUID).Count(&linked).Error; err != nil {
					return err
				}
				if linked > 0 {
					return errAssetBusy
				}
				root, err := os.OpenRoot(base)
				if err != nil {
					return err
				}
				defer root.Close()
				info, err := root.Lstat(asset.StorageKey)
				if err == nil {
					if !info.Mode().IsRegular() || info.Size() != asset.FileSize {
						return errors.New("managed file changed")
					}
					err = root.Remove(asset.StorageKey)
				}
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					return err
				}
				return updateUploadState(tx, &asset, cm.FileStatusDeleted)
			})
			if err != nil && !errors.Is(err, errAssetBusy) && !errors.Is(err, gorm.ErrRecordNotFound) {
				log.Printf("asset cleanup skipped for %s: %v", candidate.UUID, err)
			}
		}
		return db.Statement.Context.Err()
	}).Error
}
