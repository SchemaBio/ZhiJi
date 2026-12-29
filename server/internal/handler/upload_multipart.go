package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	cm "github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func partCount(s cm.UploadMultipartSession) int { return int((s.FileSize-1)/s.PartSize + 1) }
func partSize(s cm.UploadMultipartSession, n int) int64 {
	if n < 1 || n > partCount(s) {
		return 0
	}
	return min(s.PartSize, s.FileSize-int64(n-1)*s.PartSize)
}
func (h dataHandler) partDir(id string) string { return filepath.Join(h.root(), ".parts", id) }
func (h dataHandler) partPath(id string, n int) string {
	return filepath.Join(h.partDir(id), strconv.Itoa(n)+".part")
}
func (h dataHandler) cleanupSession(id string) {
	if parsed, err := uuid.Parse(id); err == nil && parsed.String() == id {
		_ = os.RemoveAll(h.partDir(id))
	}
}

func (h dataHandler) initMultipart(c *gin.Context) {
	a, ok := h.writable(c)
	if !ok {
		return
	}
	var s cm.UploadMultipartSession
	done := []int{}
	err := h.db(c).Transaction(func(tx *gorm.DB) error {
		locked, err := lookupAsset(tx, a.UUID, true)
		if err != nil {
			return err
		}
		if locked.Status != cm.FileStatusUploading {
			return errAssetConflict
		}
		err = tx.Where("file_uuid = ? AND status = 'active'", a.UUID).Take(&s).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			var f cm.UploadFile
			if err := tx.First(&f, *a.UploadFileID).Error; err != nil {
				return err
			}
			id := uuid.NewString()
			s = cm.UploadMultipartSession{UUID: id, UploadID: id, FileUUID: a.UUID, JobUUID: f.JobUUID, StorageKey: a.StorageKey, FileSize: a.FileSize, PartSize: cm.MultipartPartSizeBytes, Status: "active"}
			if partCount(s) > 10000 {
				return fmt.Errorf("%w: too many parts", errBadUpload)
			}
			return tx.Create(&s).Error
		}
		if err != nil {
			return err
		}
		return tx.Model(&cm.UploadMultipartPart{}).Where("session_uuid = ?", s.UUID).Order("part_number").Pluck("part_number", &done).Error
	})
	if err != nil {
		uploadFailure(c, err)
		return
	}
	response.Success(c, gin.H{"file_id": a.UUID, "session_id": s.UUID, "part_size": s.PartSize, "total_parts": partCount(s), "completed_parts": done})
}

func (h dataHandler) activeSession(c *gin.Context) (cm.DataAsset, cm.UploadMultipartSession, bool) {
	var s cm.UploadMultipartSession
	a, ok := h.writable(c)
	if !ok {
		return a, s, false
	}
	if a.Status != cm.FileStatusUploading {
		uploadFailure(c, errAssetConflict)
		return a, s, false
	}
	err := h.db(c).Where("uuid = ? AND file_uuid = ? AND status = 'active'", c.Param("session"), a.UUID).Take(&s).Error
	if err != nil {
		uploadFailure(c, err)
		return a, s, false
	}
	return a, s, true
}

func (h dataHandler) presign(c *gin.Context) {
	a, s, ok := h.activeSession(c)
	if !ok {
		return
	}
	var req struct {
		Numbers []int `json:"part_numbers"`
	}
	if c.ShouldBindJSON(&req) != nil || len(req.Numbers) == 0 || len(req.Numbers) > 100 {
		response.ErrorBadRequest(c, "invalid part numbers")
		return
	}
	parts := []gin.H{}
	for _, n := range req.Numbers {
		if partSize(s, n) == 0 {
			response.ErrorBadRequest(c, "part number out of range")
			return
		}
		// Local URLs require the same authenticated session as the rest of the API.
		parts = append(parts, gin.H{"part_number": n, "url": fmt.Sprintf("/v1/upload/local/%s/multipart/%s/%d", a.UUID, s.UUID, n)})
	}
	response.Success(c, gin.H{"session_id": s.UUID, "parts": parts})
}

func (h dataHandler) putPart(c *gin.Context) {
	a, s, ok := h.activeSession(c)
	if !ok {
		return
	}
	n, err := strconv.Atoi(c.Param("part"))
	size := partSize(s, n)
	if err != nil || size == 0 {
		response.ErrorBadRequest(c, "part number out of range")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, size)
	digest := sha256.New()
	path, err := stageUpload(h.root(), io.TeeReader(c.Request.Body, digest), size)
	if err != nil {
		uploadFailure(c, err)
		return
	}
	defer os.Remove(path)
	etag := hex.EncodeToString(digest.Sum(nil))
	err = h.db(c).Transaction(func(tx *gorm.DB) error {
		// Serialize publication against concurrent retries, abort and completion.
		var active cm.UploadMultipartSession
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("uuid = ? AND file_uuid = ? AND status = 'active'", s.UUID, a.UUID).Take(&active).Error; err != nil {
			return err
		}
		var stored cm.UploadMultipartPart
		err := tx.Where("session_uuid = ? AND part_number = ?", s.UUID, n).Take(&stored).Error
		if err == nil {
			if stored.ETag != etag || stored.Size != size {
				return errAssetConflict
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err := os.MkdirAll(h.partDir(s.UUID), 0700); err != nil {
			return err
		}
		p := cm.UploadMultipartPart{SessionUUID: s.UUID, PartNumber: n, Size: size, ETag: etag}
		if err := tx.Create(&p).Error; err != nil {
			return err
		}
		return os.Rename(path, h.partPath(s.UUID, n))
	})
	if err != nil {
		uploadFailure(c, err)
		return
	}
	c.Header("ETag", strconv.Quote(etag))
	c.Header("Access-Control-Expose-Headers", "ETag")
	response.Success(c, gin.H{"etag": etag, "size": size})
}

func (h dataHandler) recordPart(c *gin.Context) {
	_, s, ok := h.activeSession(c)
	if !ok {
		return
	}
	var req cm.UploadMultipartPart
	if c.ShouldBindJSON(&req) != nil || req.Size <= 0 || req.Size != partSize(s, req.PartNumber) {
		response.ErrorBadRequest(c, "invalid part")
		return
	}
	var stored cm.UploadMultipartPart
	err := h.db(c).Where("session_uuid = ? AND part_number = ?", s.UUID, req.PartNumber).Take(&stored).Error
	if err != nil {
		uploadFailure(c, err)
		return
	}
	if stored.ETag != strings.Trim(req.ETag, "\"") || stored.Size != req.Size {
		uploadFailure(c, errAssetConflict)
		return
	}
	response.Success(c, stored)
}

func (h dataHandler) assemble(s cm.UploadMultipartSession, parts []cm.UploadMultipartPart) (string, error) {
	stage, done := h.track(s.FileUUID, "assembling")
	defer done()
	if len(parts) != partCount(s) {
		return "", fmt.Errorf("%w: missing parts", errBadUpload)
	}
	dst, err := os.CreateTemp(h.root(), ".upload-*")
	if err != nil {
		return "", err
	}
	success := false
	defer func() {
		if !success {
			dst.Close()
			os.Remove(dst.Name())
		}
	}()
	for i, p := range parts {
		if p.PartNumber != i+1 || p.Size != partSize(s, i+1) {
			return "", errBadUpload
		}
		f, err := os.Open(h.partPath(s.UUID, i+1))
		if err != nil {
			return "", err
		}
		sum := sha256.New()
		n, err := io.Copy(dst, io.TeeReader(io.LimitReader(f, p.Size+1), sum))
		f.Close()
		if err != nil {
			return "", err
		}
		if n != p.Size || p.ETag != hex.EncodeToString(sum.Sum(nil)) {
			return "", fmt.Errorf("%w: part checksum mismatch", errBadUpload)
		}
		stage.bytes.Add(n)
	}
	if err := dst.Close(); err != nil {
		return "", err
	}
	success = true
	return dst.Name(), nil
}

func (h dataHandler) completeMultipart(c *gin.Context) {
	a, s, ok := h.activeSession(c)
	if !ok {
		return
	}
	var parts []cm.UploadMultipartPart
	err := h.db(c).Where("session_uuid = ?", s.UUID).Order("part_number").Find(&parts).Error
	if err != nil {
		uploadFailure(c, err)
		return
	}
	if len(parts) != partCount(s) {
		response.ErrorBadRequest(c, "missing upload parts")
		return
	}
	path, err := h.assemble(s, parts)
	if err != nil {
		h.markFailed(c, a, s.UUID)
		h.cleanupSession(s.UUID)
		uploadFailure(c, err)
		return
	}
	h.publish(c, a, path, s.UUID)
}

func (h dataHandler) abortMultipart(c *gin.Context) {
	a, s, ok := h.activeSession(c)
	if !ok {
		return
	}
	err := h.db(c).Transaction(func(tx *gorm.DB) error {
		locked, err := lookupAsset(tx, a.UUID, true)
		if err != nil {
			return err
		}
		if locked.Status != cm.FileStatusUploading {
			return errAssetConflict
		}
		res := tx.Model(&s).Where("status = 'active'").Update("status", "aborted")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errAssetConflict
		}
		return updateUploadState(tx, &locked, cm.FileStatusFailed)
	})
	if err != nil {
		uploadFailure(c, err)
		return
	}
	h.cleanupSession(s.UUID)
	response.Success(c, gin.H{"id": a.UUID, "status": "failed"})
}
