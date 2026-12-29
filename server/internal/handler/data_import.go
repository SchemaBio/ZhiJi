package handler

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	cm "github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/middleware"
	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/SchemaBio/ZhiJi/server/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (h dataHandler) importDir() string {
	root := strings.TrimSpace(h.deps.Config.Storage.ScanLocalDir)
	if !filepath.IsAbs(root) || filepath.Dir(filepath.Clean(root)) == filepath.Clean(root) {
		return ""
	}
	return filepath.Clean(root)
}

// Read through an os.Root so directory traversal and symlink escapes are
// rejected at open time. Imported files are snapshots owned by the service.
func (h dataHandler) localImport(c *gin.Context) {
	root := h.importDir()
	if root == "" {
		response.ErrorForbidden(c, "local import is disabled")
		return
	}
	var req struct {
		InternalID string `json:"internal_id"`
		R1         string `json:"read1_path"`
		R2         string `json:"read2_path"`
		VCF        string `json:"vcf_path"`
	}
	if c.ShouldBindJSON(&req) != nil || strings.TrimSpace(req.InternalID) == "" {
		response.ErrorBadRequest(c, "expected sample identifier and input paths")
		return
	}
	spec := service.UploadSpec{InternalID: req.InternalID, FileType: cm.UploadFileTypeFastqPaired}
	paths := []string{req.R1, req.R2}
	reads := []cm.ReadType{cm.ReadTypeRead1, cm.ReadTypeRead2}
	if req.VCF != "" {
		if req.R1 != "" || req.R2 != "" {
			uploadFailure(c, errBadUpload)
			return
		}
		spec.FileType = cm.UploadFileTypeVCF
		paths = []string{req.VCF}
		reads = []cm.ReadType{cm.ReadTypeVCF}
	}
	var files []*os.File
	var first os.FileInfo
	for i, path := range paths {
		rel, err := filepath.Rel(root, path)
		if err != nil || !filepath.IsAbs(path) || !filepath.IsLocal(rel) {
			response.ErrorBadRequest(c, "path outside import directory")
			return
		}
		f, err := os.OpenInRoot(root, rel)
		if err != nil {
			response.ErrorBadRequest(c, "input file unavailable")
			return
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || first != nil && os.SameFile(first, info) {
			response.ErrorBadRequest(c, "expected distinct regular files")
			return
		}
		first = info
		files = append(files, f)
		spec.Files = append(spec.Files, service.UploadFileSpec{FileName: filepath.Base(path), ReadType: reads[i], FileSize: info.Size()})
	}
	if err := spec.Normalize(h.maxSize()); err != nil {
		response.ErrorBadRequest(c, err.Error())
		return
	}
	uid, _, _, _ := middleware.GetCurrentUser(c)
	assets := make([]cm.DataAsset, len(files))
	pair := uuid.NewString()
	var published []string
	committed := false
	defer func() {
		if !committed {
			for _, path := range published {
				os.Remove(path)
			}
		}
	}()
	for i, f := range files {
		file := spec.Files[i]
		id := uuid.NewString()
		a := cm.DataAsset{UUID: id, ExpiresAt: service.RetentionDeadline(time.Now(), h.deps.Config.Storage.RetentionDays), Provider: cm.UploadProviderLocal, Source: cm.DataAssetSourceLocalImport, Status: cm.FileStatusCompleted, StorageKey: uploadKey(id, file),
			FileName: file.FileName, ReadType: file.ReadType, FileSize: file.FileSize, CreatedBy: uid, InternalID: spec.InternalID}
		if len(files) == 2 {
			a.LocalImportPairID = &pair
		}
		staged, err := stageUpload(h.root(), f, file.FileSize)
		if err != nil {
			uploadFailure(c, err)
			return
		}
		defer os.Remove(staged)
		if err := h.validateStaged(c.Request.Context(), staged, &a); err != nil {
			uploadFailure(c, err)
			return
		}
		final := filepath.Join(h.root(), a.StorageKey)
		if err := os.Rename(staged, final); err != nil {
			uploadFailure(c, err)
			return
		}
		published = append(published, final)
		assets[i] = a
	}
	if err := h.db(c).Create(&assets).Error; err != nil {
		uploadFailure(c, err)
		return
	}
	committed = true
	response.SuccessCreated(c, assets)
}
