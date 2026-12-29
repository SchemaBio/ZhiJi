package handler

import (
	"errors"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	cm "github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/SchemaBio/ZhiJi/server/internal/service"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (h dataHandler) config(c *gin.Context) {
	response.Success(c, gin.H{
		"provider": "local", "download_allowed": true, "retention_days": h.deps.Config.Storage.RetentionDays, "temporary": false,
		"local_import_directory": h.importDir(), "max_file_size_bytes": h.maxSize(),
	})
}
func (h dataHandler) stats(c *gin.Context) {
	var totals struct {
		Total         int64 `json:"total"`
		TotalBytes    int64 `json:"total_bytes"`
		ReservedBytes int64 `json:"reserved_bytes"`
	}
	err := localAssets(h.db(c)).Select(`
    count(case when status='completed' then 1 end) AS total,
    coalesce(sum(case when status='completed' then file_size end),0) AS total_bytes,
    coalesce(sum(case when status IN ('pending','uploading') then file_size end),0) AS reserved_bytes`).Scan(&totals).Error
	if err != nil {
		uploadFailure(c, err)
		return
	}
	response.Success(c, totals)
}
func (h dataHandler) list(c *gin.Context) {
	page, size, offset := parsePagination(c)
	q := localAssets(h.db(c))
	if search := strings.ToLower(strings.TrimSpace(c.Query("search"))); search != "" {
		pattern := "%" + search + "%"
		q = q.Where("LOWER(file_name) LIKE ? OR LOWER(internal_id) LIKE ?", pattern, pattern)
	}
	for _, key := range []string{"status", "read_type", "reference_genome"} {
		if value := strings.TrimSpace(c.Query(key)); value != "" {
			q = q.Where(key+" = ?", value)
		}
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		uploadFailure(c, err)
		return
	}
	assets := []cm.DataAsset{}
	if err := q.Order("created_at DESC, id DESC").Offset(offset).Limit(size).Find(&assets).Error; err != nil {
		uploadFailure(c, err)
		return
	}
	response.SuccessList(c, assets, total, page, size)
}
func (h dataHandler) get(c *gin.Context) {
	if a, ok := h.asset(c); ok {
		if v, found := h.processing.Load(a.UUID); found && a.Status == cm.FileStatusUploading && a.FileSize > 0 {
			stage := v.(*uploadStage)
			response.Success(c, struct {
				cm.DataAsset
				Stage   string `json:"processing_stage"`
				Percent int64  `json:"processing_percent"`
			}{a, stage.name, min(99, stage.bytes.Load()*100/a.FileSize)})
			return
		}
		response.Success(c, a)
	}
}

func (h dataHandler) openAsset(a cm.DataAsset) (*os.File, error) {
	if (a.ExpiresAt != nil && !a.ExpiresAt.After(time.Now())) || !filepath.IsLocal(a.StorageKey) || a.Status != cm.FileStatusCompleted {
		return nil, errAssetConflict
	}
	f, err := os.OpenInRoot(h.root(), a.StorageKey)
	if err != nil {
		return nil, gorm.ErrRecordNotFound
	}
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() != a.FileSize {
		f.Close()
		return nil, errAssetConflict
	}
	return f, nil
}
func (h dataHandler) download(c *gin.Context) {
	a, ok := h.asset(c)
	if !ok {
		return
	}
	f, err := h.openAsset(a)
	if err != nil {
		uploadFailure(c, err)
		return
	}
	defer f.Close()
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": a.FileName}))
	c.Header("Content-Type", "application/octet-stream")
	c.Header("X-Content-Type-Options", "nosniff")
	http.ServeContent(c.Writer, c.Request, a.FileName, a.UpdatedAt, f)
}

func (h dataHandler) validateBED(c *gin.Context) {
	a, ok := h.asset(c)
	if !ok {
		return
	}
	if a.ReadType != cm.ReadTypeBed {
		response.ErrorBadRequest(c, "expected BED asset")
		return
	}
	f, err := h.openAsset(a)
	if err != nil {
		uploadFailure(c, err)
		return
	}
	defer f.Close()
	digest, validationErr := service.ValidateUpload(c.Request.Context(), f, a.FileName, a.ReadType)
	if validationErr == nil && a.ValidationSHA256 != "" && a.ValidationSHA256 != digest {
		validationErr = errors.New("stored file checksum changed")
	}
	a.ValidationStatus = "valid"
	a.ValidationCode = ""
	if validationErr != nil {
		a.ValidationStatus = "invalid"
		a.ValidationCode = "invalid_bed"
	} else {
		a.ValidationSHA256 = digest
	}
	result := h.db(c).Model(&a).Where("status = 'completed' AND updated_at = ?", a.UpdatedAt).
		Updates(map[string]any{"validation_status": a.ValidationStatus, "validation_code": a.ValidationCode, "validation_sha256": a.ValidationSHA256, "validated_at": gorm.Expr("CURRENT_TIMESTAMP")})
	if result.Error != nil {
		uploadFailure(c, result.Error)
		return
	}
	if result.RowsAffected == 0 {
		uploadFailure(c, errAssetConflict)
		return
	}
	h.get(c)
}

// Writers hold the same asset row lock used when a task attaches its inputs.
func ensureAssetUnused(tx *gorm.DB, a cm.DataAsset) error {
	var count int64
	if err := tx.Model(&cm.TaskDataAsset{}).Where("asset_id = ?", a.ID).Count(&count).Error; err != nil {
		return err
	}
	if count != 0 {
		return errAssetBusy
	}
	return nil
}

func (h dataHandler) update(c *gin.Context) {
	var req struct {
		InternalID *string `json:"internal_id"`
	}
	if c.ShouldBindJSON(&req) != nil || req.InternalID == nil {
		response.ErrorBadRequest(c, "expected internal_id")
		return
	}
	id := strings.TrimSpace(*req.InternalID)
	if len(id) > 100 || strings.ContainsAny(id, "\x00\r\n") {
		response.ErrorBadRequest(c, "invalid internal ID")
		return
	}
	err := h.db(c).Transaction(func(tx *gorm.DB) error {
		a, err := lookupAsset(tx, c.Param("id"), true)
		if err != nil {
			return err
		}
		if a.Status == cm.FileStatusUploading || a.ReadType == cm.ReadTypeBed {
			return errAssetConflict
		}
		if err := ensureAssetUnused(tx, a); err != nil {
			return err
		}
		return tx.Model(&a).Update("internal_id", id).Error
	})
	if err != nil {
		uploadFailure(c, err)
		return
	}
	h.get(c)
}

func (h dataHandler) remove(c *gin.Context)    { h.deleteAssets(c, false) }
func (h dataHandler) cancelJob(c *gin.Context) { h.deleteAssets(c, true) }
func (h dataHandler) deleteAssets(c *gin.Context, job bool) {
	pending := job || c.Query("pending_registration") == "true"
	var sessions []string
	var assets []cm.DataAsset
	err := h.db(c).Transaction(func(tx *gorm.DB) error {
		q := localAssets(tx).Clauses(clause.Locking{Strength: "UPDATE"})
		if job {
			files := tx.Model(&cm.UploadFile{}).Select("id").Where("job_uuid = ?", c.Param("job"))
			q = q.Where("upload_file_id IN (?) AND status <> 'completed'", files)
		} else {
			q = q.Where("uuid = ?", c.Param("id"))
		}
		if err := q.Order("id").Find(&assets).Error; err != nil {
			return err
		}
		if len(assets) == 0 {
			return gorm.ErrRecordNotFound
		}
		for i := range assets {
			a := &assets[i]
			if pending && (a.Status == cm.FileStatusCompleted || !uploadOwned(c, *a)) {
				return errAssetConflict
			}
			if err := ensureAssetUnused(tx, *a); err != nil {
				return err
			}
			var active []string
			if err := tx.Model(&cm.UploadMultipartSession{}).Where("file_uuid = ? AND status = 'active'", a.UUID).Pluck("uuid", &active).Error; err != nil {
				return err
			}
			if len(active) > 0 {
				if err := tx.Model(&cm.UploadMultipartSession{}).Where("uuid IN ?", active).Update("status", "aborted").Error; err != nil {
					return err
				}
				sessions = append(sessions, active...)
			}
			if err := updateUploadState(tx, a, cm.FileStatusDeleted); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		uploadFailure(c, err)
		return
	}
	for _, id := range sessions {
		h.cleanupSession(id)
	}
	// Only files copied into the managed store are owned by this service.
	for _, a := range assets {
		if a.Source == cm.DataAssetSourceScanner || !filepath.IsLocal(a.StorageKey) {
			continue
		}
		root, err := os.OpenRoot(h.root())
		if err == nil {
			err = root.Remove(a.StorageKey)
			root.Close()
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			uploadFailure(c, err)
			return
		}
	}
	response.Success(c, gin.H{"deleted": len(assets)})
}
