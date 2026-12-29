package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	octapp "github.com/SchemaBio/Octopus/pkg/app"
	cm "github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/middleware"
	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/SchemaBio/ZhiJi/server/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type dataHandler struct {
	deps       *octapp.CoreDeps
	processing *sync.Map
}

// The active request owns these counters. No per-chunk database writes.
type uploadStage struct {
	name  string
	bytes atomic.Int64
}

func (s *uploadStage) Write(p []byte) (int, error) {
	s.bytes.Add(int64(len(p)))
	return len(p), nil
}

func (h dataHandler) track(id, name string) (*uploadStage, func()) {
	stage := &uploadStage{name: name}
	h.processing.Store(id, stage)
	return stage, func() { h.processing.CompareAndDelete(id, stage) }
}

func RegisterDataRoutes(v1 *gin.RouterGroup, deps *octapp.CoreDeps, authMW gin.HandlerFunc) {
	h := dataHandler{deps: deps, processing: &sync.Map{}}
	api := v1.Group("", authMW, func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		if deps.Config == nil || deps.Config.IsSaaS() || deps.Config.Storage.Provider != "local" || deps.Config.Storage.LocalDir == "" {
			response.Error(c, http.StatusNotImplemented, "local storage is not enabled")
			c.Abort()
			return
		}
		if deps.DB == nil {
			response.Error(c, http.StatusServiceUnavailable, "database unavailable")
			c.Abort()
			return
		}
		if c.Request.Method == "GET" {
			return
		}
		perm := "data.manage"
		if strings.Contains(c.FullPath(), "/samples/") {
			perm = "samples.write"
		}
		if !hasBusinessPermission(c, deps, perm) {
			c.Abort()
			return
		}
		if !strings.Contains(c.FullPath(), "/upload/local/") {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
		}
	})
	api.GET("/data/config", h.config)
	api.GET("/data/assets", h.list)
	api.GET("/data/assets/:id", h.get)
	api.GET("/data/assets/:id/download", h.download)
	api.PUT("/data/assets/:id", h.update)
	api.DELETE("/data/assets/:id", h.remove)
	api.POST("/data/assets/:id/validate", h.validateBED)
	api.POST("/data/local-import", h.localImport)
	api.GET("/samples/:id/data-link", h.dataLink)
	api.PUT("/samples/:id/data-link", h.bindPair)
	api.DELETE("/samples/:id/matched-pair", h.clearPair)
	api.POST("/samples/:id/matched-pair/upload-job", h.bindPair)
	api.POST("/upload/jobs", h.create)
	api.DELETE("/upload/jobs/:job", h.cancelJob)
	api.GET("/upload/files/stats", h.stats)
	api.POST("/upload/files/:id/start", h.start)
	api.POST("/upload/files/:id/retry", h.start)
	api.POST("/upload/files/:id/complete", h.confirm)
	api.POST("/upload/local/:id", h.upload)
	api.POST("/upload/files/:id/multipart", h.initMultipart)
	api.POST("/upload/files/:id/multipart/:session/parts/presign", h.presign)
	api.PUT("/upload/local/:id/multipart/:session/:part", h.putPart)
	api.PUT("/upload/files/:id/multipart/:session/parts", h.recordPart)
	api.POST("/upload/files/:id/multipart/:session/complete", h.completeMultipart)
	api.DELETE("/upload/files/:id/multipart/:session", h.abortMultipart)
}

var (
	errAssetConflict = errors.New("file state changed, refresh and retry")
	errAssetBusy     = errors.New("asset is referenced by a task")
	errBadUpload     = errors.New("invalid upload")
)

type uploadError struct{ error }

func uploadFailure(c *gin.Context, err error) {
	var bad uploadError
	switch {
	case errors.As(err, &bad):
		response.ErrorBadRequest(c, bad.Error())
	case errors.Is(err, errBadUpload):
		response.ErrorBadRequest(c, err.Error())
	case errors.Is(err, gorm.ErrRecordNotFound):
		response.ErrorNotFound(c, "file, sample or session not found")
	case errors.Is(err, errAssetBusy), errors.Is(err, errAssetConflict):
		response.ErrorConflict(c, err.Error())
	default:
		response.ErrorInternal(c, "storage operation failed")
	}
}

func (h dataHandler) db(c *gin.Context) *gorm.DB { return h.deps.DB.WithContext(c.Request.Context()) }
func (h dataHandler) root() string               { return h.deps.Config.Storage.LocalDir }
func (h dataHandler) maxSize() int64 {
	mb := h.deps.Config.Storage.MaxSizeMB
	if mb <= 0 || int64(mb) > (1<<42-1) {
		return 0
	}
	return int64(mb) << 20
}
func localAssets(db *gorm.DB) *gorm.DB {
	return db.Model(&cm.DataAsset{}).Where("expires_at IS NULL OR expires_at > ?", time.Now()).Where("provider = ? AND status NOT IN ?", cm.UploadProviderLocal, []string{"deleted", "deleting"})
}
func lookupAsset(db *gorm.DB, id string, lock bool) (cm.DataAsset, error) {
	var a cm.DataAsset
	q := localAssets(db).Where("uuid = ?", id)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := q.First(&a).Error
	return a, err
}
func (h dataHandler) asset(c *gin.Context) (cm.DataAsset, bool) {
	a, err := lookupAsset(h.db(c), c.Param("id"), false)
	if err != nil {
		uploadFailure(c, err)
		return a, false
	}
	return a, true
}
func uploadOwned(c *gin.Context, a cm.DataAsset) bool {
	uid, _, role, ok := middleware.GetCurrentUser(c)
	return ok && (uid == a.CreatedBy || role == string(cm.SystemRoleSuperAdmin))
}
func (h dataHandler) writable(c *gin.Context) (cm.DataAsset, bool) {
	a, ok := h.asset(c)
	if !ok {
		return a, false
	}
	if !uploadOwned(c, a) {
		response.ErrorForbidden(c, "not the upload owner")
		return a, false
	}
	if a.Source != cm.DataAssetSourceUpload || a.Status == cm.FileStatusCompleted || a.UploadFileID == nil {
		uploadFailure(c, errAssetConflict)
		return a, false
	}
	return a, true
}

// Only server-generated names reach the filesystem. The client-provided basename
// is metadata, and storage paths are never included in data center responses.
func uploadKey(id string, spec service.UploadFileSpec) string {
	ext := ".fastq"
	switch spec.ReadType {
	case "bed":
		ext = ".bed"
	case "vcf":
		ext = ".vcf"
	}
	lower := strings.ToLower(spec.FileName)
	if strings.HasSuffix(lower, ".gz") {
		ext += ".gz"
	} else if strings.HasSuffix(lower, ".bgz") {
		ext += ".bgz"
	}
	return id + ext
}
func (h dataHandler) create(c *gin.Context) {
	var req service.UploadSpec
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ErrorBadRequest(c, "invalid upload request")
		return
	}
	db := h.db(c)
	if req.SampleID != "" {
		var sample model.Sample
		if err := db.Where("uuid = ?", req.SampleID).First(&sample).Error; err != nil {
			uploadFailure(c, err)
			return
		}
		if req.InternalID != "" && req.InternalID != sample.InternalID {
			response.ErrorBadRequest(c, "sample and internal ID disagree")
			return
		}
		req.InternalID = sample.InternalID
	}
	if err := req.Normalize(h.maxSize()); err != nil {
		response.ErrorBadRequest(c, err.Error())
		return
	}
	uid, _, _, _ := middleware.GetCurrentUser(c)
	job := cm.UploadJob{UUID: uuid.NewString(), UserID: uid, SampleID: req.SampleID, InternalID: req.InternalID, Name: req.Name, FileType: req.FileType, ReferenceGenome: req.Genome, Provider: cm.UploadProviderLocal, Status: cm.UploadJobStatusPending}
	var files []gin.H
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&job).Error; err != nil {
			return err
		}
		for _, spec := range req.Files {
			id := uuid.NewString()
			f := cm.UploadFile{UUID: id, JobID: job.ID, JobUUID: job.UUID, FileName: spec.FileName, StorageKey: uploadKey(id, spec), FileSize: spec.FileSize, ReadType: spec.ReadType, Status: cm.FileStatusPending}
			if err := tx.Create(&f).Error; err != nil {
				return err
			}
			a := cm.DataAsset{UUID: id, CreatedBy: uid, UploadFileID: &f.ID, Provider: job.Provider, StorageKey: f.StorageKey, FileName: f.FileName, InternalID: req.InternalID, FileSize: f.FileSize, ReadType: f.ReadType, ReferenceGenome: req.Genome, Status: f.Status, Source: cm.DataAssetSourceUpload}
			if len(req.Files) == 2 {
				a.LocalImportPairID = &job.UUID
			}
			if err := tx.Create(&a).Error; err != nil {
				return err
			}
			files = append(files, gin.H{"id": id, "file_name": f.FileName, "file_size": f.FileSize, "read_type": f.ReadType, "status": f.Status})
		}
		return nil
	})
	if err != nil {
		uploadFailure(c, err)
		return
	}
	response.SuccessCreated(c, gin.H{"id": job.UUID, "name": job.Name, "provider": job.Provider, "status": job.Status, "files": files})
}

// Call with the asset row locked. Locking the parent job serializes R1/R2
// transitions while the file transfers themselves stay parallel.
func updateUploadState(tx *gorm.DB, a *cm.DataAsset, next cm.FileStatus) error {
	a.Status = next
	if err := tx.Save(a).Error; err != nil {
		return err
	}
	if a.UploadFileID == nil {
		return nil
	}
	var f cm.UploadFile
	if err := tx.First(&f, *a.UploadFileID).Error; err != nil {
		return err
	}
	var job cm.UploadJob
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&job, f.JobID).Error; err != nil {
		return err
	}
	if err := tx.Model(&f).Update("status", next).Error; err != nil {
		return err
	}
	var files []cm.UploadFile
	if err := tx.Where("job_id = ?", f.JobID).Find(&files).Error; err != nil {
		return err
	}
	status := cm.UploadJobStatusDeleted
	for _, file := range files {
		switch file.Status {
		case cm.FileStatusFailed:
			status = cm.UploadJobStatusFailed
		case cm.FileStatusPending, cm.FileStatusUploading:
			if status != cm.UploadJobStatusFailed {
				status = cm.UploadJobStatusUploading
			}
		case cm.FileStatusCompleted:
			if status == cm.UploadJobStatusDeleted {
				status = cm.UploadJobStatusCompleted
			}
		}
	}
	return tx.Model(&job).Update("status", status).Error
}
func (h dataHandler) start(c *gin.Context) {
	a, ok := h.writable(c)
	if !ok {
		return
	}
	err := h.db(c).Transaction(func(tx *gorm.DB) error {
		locked, err := lookupAsset(tx, a.UUID, true)
		if err != nil {
			return err
		}
		if locked.Status == "completed" {
			return errAssetConflict
		}
		locked.ValidationStatus = "pending"
		locked.ValidationCode = ""
		return updateUploadState(tx, &locked, cm.FileStatusUploading)
	})
	if err != nil {
		uploadFailure(c, err)
		return
	}
	response.Success(c, gin.H{"id": a.UUID, "status": "uploading"})
}
func (h dataHandler) confirm(c *gin.Context) {
	a, ok := h.asset(c)
	if !ok {
		return
	}
	if a.Status != "completed" {
		uploadFailure(c, errAssetConflict)
		return
	}
	response.Success(c, a)
}

func stageUpload(root string, src io.Reader, size int64) (string, error) {
	if size <= 0 || size >= 1<<62 {
		return "", errBadUpload
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(root, ".upload-*")
	if err != nil {
		return "", err
	}
	n, err := io.Copy(f, io.LimitReader(src, size+1))
	closeErr := f.Close()
	if err != nil || closeErr != nil || n != size {
		os.Remove(f.Name())
		if closeErr != nil {
			return "", closeErr
		}
		return "", fmt.Errorf("%w: upload size differs from declaration", errBadUpload)
	}
	return f.Name(), nil
}
func (h dataHandler) validateStaged(ctx context.Context, path string, a *cm.DataAsset) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	stage, done := h.track(a.UUID, "validating")
	defer done()
	digest, err := service.ValidateUpload(ctx, io.TeeReader(f, stage), a.FileName, a.ReadType)
	if err != nil {
		return uploadError{err}
	}
	now := time.Now().UTC()
	a.ValidationStatus = "valid"
	a.ValidationCode = ""
	a.ValidatedAt = &now
	a.ValidationSHA256 = digest
	return nil
}
func (h dataHandler) markFailed(c *gin.Context, a cm.DataAsset, session string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 10*time.Second)
	defer cancel()
	_ = h.deps.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		locked, err := lookupAsset(tx, a.UUID, true)
		if err != nil {
			return err
		}
		if locked.Status != "uploading" || !locked.UpdatedAt.Equal(a.UpdatedAt) {
			return nil
		}
		if session != "" {
			res := tx.Model(&cm.UploadMultipartSession{}).Where("uuid = ? AND status = 'active'", session).Update("status", "failed")
			if res.Error != nil || res.RowsAffected == 0 {
				return res.Error
			}
		}
		locked.ValidationStatus = "invalid"
		locked.ValidationCode = "upload_failed"
		return updateUploadState(tx, &locked, cm.FileStatusFailed)
	})
}
func (h dataHandler) publish(c *gin.Context, a cm.DataAsset, path, session string) {
	defer os.Remove(path)
	if err := h.validateStaged(c.Request.Context(), path, &a); err != nil {
		h.markFailed(c, a, session)
		if session != "" {
			h.cleanupSession(session)
		}
		uploadFailure(c, err)
		return
	}
	err := h.db(c).Transaction(func(tx *gorm.DB) error {
		locked, err := lookupAsset(tx, a.UUID, true)
		if err != nil {
			return err
		}
		if locked.Status != "uploading" || !locked.UpdatedAt.Equal(a.UpdatedAt) {
			return errAssetConflict
		}
		if session != "" {
			res := tx.Model(&cm.UploadMultipartSession{}).Where("uuid = ? AND file_uuid = ? AND status = 'active'", session, a.UUID).Updates(map[string]interface{}{"status": "completed", "completed_at": time.Now().UTC()})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return errAssetConflict
			}
		} else {
			var n int64
			if err := tx.Model(&cm.UploadMultipartSession{}).Where("file_uuid = ? AND status = 'active'", a.UUID).Count(&n).Error; err != nil {
				return err
			}
			if n != 0 {
				return errAssetConflict
			}
		}
		a.ExpiresAt = service.RetentionDeadline(time.Now(), h.deps.Config.Storage.RetentionDays)
		if err := updateUploadState(tx, &a, cm.FileStatusCompleted); err != nil {
			return err
		}
		return os.Rename(path, filepath.Join(h.root(), a.StorageKey))
	})
	if err != nil {
		uploadFailure(c, err)
		return
	}
	if session != "" {
		h.cleanupSession(session)
	}
	response.Success(c, a)
}
func (h dataHandler) upload(c *gin.Context) {
	a, ok := h.writable(c)
	if !ok {
		return
	}
	if a.Status != "uploading" {
		uploadFailure(c, errAssetConflict)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, a.FileSize+1<<20)
	reader, err := c.Request.MultipartReader()
	if err != nil {
		response.ErrorBadRequest(c, "expected multipart file")
		return
	}
	part, err := reader.NextPart()
	if err != nil || part.FormName() != "file" {
		response.ErrorBadRequest(c, "expected file")
		return
	}
	staged, err := stageUpload(h.root(), part, a.FileSize)
	if err != nil {
		h.markFailed(c, a, "")
		uploadFailure(c, err)
		return
	}
	h.publish(c, a, staged, "")
}
