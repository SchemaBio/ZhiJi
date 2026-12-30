package handler

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/SchemaBio/Octopus/pkg/taskengine"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/SchemaBio/ZhiJi/server/internal/service"
	"github.com/gin-gonic/gin"
)

// Only selected result JSON and registered source files are
// eligible. Never enumerate workflow directories or export the IGV manifest.
type DownloadSource struct {
	Task, Attempt string
	Artifacts     map[string]map[string]interface{}
}

func (h *ResultHandler) LoadDownloads(c *gin.Context) *DownloadSource {
	task, db := h.findTask(c)
	if task == nil {
		return nil
	}
	s := &DownloadSource{task.UUID, taskAttemptID(task), map[string]map[string]interface{}{}}
	var artifacts []model.ResultArtifact
	if db.Where("task_uuid = ? AND execution_attempt_id = ?", s.Task, s.Attempt).Find(&artifacts).Error != nil {
		response.ErrorInternal(c, "download catalog unavailable")
		return nil
	}
	for _, art := range artifacts {
		var data map[string]interface{}
		if json.Unmarshal([]byte(art.PayloadJSON), &data) != nil {
			response.ErrorInternal(c, "invalid result artifact")
			return nil
		}
		s.Artifacts[art.Kind] = data
	}
	addArchivedDownloads(s.Artifacts["igv"], h.deps.Config.Task.ArchiveDir, task.UUID, task.InternalID)
	filterBAM(s.Artifacts["igv"], service.BAMDeadline(task, h.deps.Config.Storage.BAMRetentionDays), time.Now())
	return s
}

// Older imports did not register SV files. Only allow known names in this task's archive.
func addArchivedDownloads(payload map[string]any, archive, uuid, sample string) {
	addArchivedCNR(payload, archive, uuid, sample)
	if archive == "" || uuid == "" || payload["taskUuid"] != uuid || payload["fusionVCF"] != nil {
		return
	}
	dir := filepath.Join(archive, uuid)
	for _, prefix := range []string{uuid, sample} {
		if prefix == "" || filepath.Base(prefix) != prefix {
			continue
		}
		name := prefix + ".sv.filtered.vcf.gz"
		path, err := taskengine.ResolveRegularFileInsideBase(dir, name)
		if err != nil {
			continue
		}
		index, _ := taskengine.ResolveRegularFileInsideBase(dir, name+".tbi")
		payload["fusionVCF"] = map[string]string{"filePath": path, "indexPath": index}
		return
	}
}

type downloadFile struct {
	ID             string `json:"id"`
	Name           string `json:"filename"`
	Size           int64  `json:"size_bytes"`
	path, hash     string
	content        []byte
	individualOnly bool
}

func (s *DownloadSource) files() ([]downloadFile, []string) {
	files := []downloadFile{}
	missing := []string{}
	version, _ := s.Artifacts["context"]["version"].(string)
	add := func(f downloadFile) {
		if f.path != "" {
			st, err := os.Stat(f.path)
			if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
				missing = append(missing, f.Name)
				return
			}
			f.Size = st.Size()
		} else if len(f.content) > 0 {
			f.Size = int64(len(f.content))
		} else {
			return
		}
		files = append(files, f)
	}
	for _, kind := range []string{"context", "biomarkers", "chemotherapy", "hotspot", "germline"} {
		if obj := s.Artifacts[kind]; obj != nil && (kind == "context" || obj["datasetVersion"] == version) {
			data, _ := json.Marshal(obj)
			add(downloadFile{ID: kind, Name: kind + ".json", content: data})
		}
	}
	var igv igvSession
	raw, _ := json.Marshal(s.Artifacts["igv"])
	if json.Unmarshal(raw, &igv) == nil && igv.Version == version {
		if igv.FusionVCF != nil {
			igv.Tracks = append(igv.Tracks, igvTrack{ID: "fusion-vcf", Format: "vcf", FilePath: igv.FusionVCF.FilePath, IndexPath: igv.FusionVCF.IndexPath})
		}
		for _, t := range igv.Tracks {
			switch t.ID {
			case "tumor-bam", "normal-bam", "snv-vcf", "fusion-vcf", "tumor-cnr":
			default:
				continue
			}
			for i, path := range []string{t.FilePath, t.IndexPath} {
				if path == "" || strings.EqualFold(filepath.Ext(path), ".parquet") {
					continue
				}
				id := t.ID
				if i == 1 {
					id += "-index"
				}
				add(downloadFile{ID: id, Name: filepath.Base(path), path: path, individualOnly: t.ID == "tumor-bam" || t.ID == "normal-bam"})
			}
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].ID < files[j].ID })
	return files, missing
}

func RegisterDownloads(tasks *gin.RouterGroup, archive string, load func(*gin.Context) *DownloadSource) {
	serve := func(c *gin.Context) {
		src := load(c)
		if src == nil {
			return
		}
		version, _ := src.Artifacts["context"]["version"].(string)
		if version == "" {
			response.ErrorNotFound(c, "results not imported")
			return
		}
		files, missing := src.files()
		key := sha256.Sum256([]byte("vcf-cnr-v3/" + src.Task + "/" + src.Attempt + "/" + version))
		path := filepath.Join(archive, "result-packages", fmt.Sprintf("%x.zip", key))
		c.Header("Cache-Control", "private, no-store")
		if c.Request.Method == "POST" && !regular(path) {
			if err := buildPackage(c.Request.Context(), path, files); err != nil {
				response.ErrorInternal(c, "cannot prepare result package")
				return
			}
		}
		catalog := gin.H{"bam_expires_at": src.Artifacts["igv"]["bamExpiresAt"], "attempt_id": src.Attempt, "version": version, "zip_status": "idle", "files": files, "bams": []downloadFile{}, "missing": missing}
		if st, err := os.Stat(path); err == nil && st.Mode().IsRegular() {
			item := downloadFile{ID: "zip", Name: "task-" + src.Task + "-results.zip", path: path, Size: st.Size()}
			catalog["zip_status"] = "ready"
			catalog["zip"] = item
			files = append(files, item)
		}
		id := c.Param("file")
		if id == "" {
			response.Success(c, catalog)
			return
		}
		if src.Attempt != c.Query("attempt") || version != c.Query("version") {
			response.ErrorConflict(c, "results changed")
			return
		}
		for _, item := range files {
			if item.ID != id {
				continue
			}
			c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": item.Name}))
			c.Header("Content-Type", "application/octet-stream")
			c.Header("X-Content-Type-Options", "nosniff")
			if item.path != "" {
				c.File(item.path)
			} else {
				c.Data(200, "application/octet-stream", item.content)
			}
			return
		}
		response.ErrorNotFound(c, "file unavailable")
	}
	tasks.GET("/:id/downloads", serve)
	tasks.POST("/:id/downloads/prepare", serve)
	tasks.GET("/:id/downloads/files/:file", serve)
}

func buildPackage(ctx context.Context, path string, files []downloadFile) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".package-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	zw := zip.NewWriter(f)
	for _, item := range files {
		if item.individualOnly {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if strings.ContainsAny(item.Name, "/\\:") {
			return errors.New("invalid filename")
		}
		entry, err := zw.Create(item.Name)
		if err != nil {
			return err
		}
		if err := writeDownload(ctx, entry, item); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return publishArchive(f.Name(), path)
}

func writeDownload(ctx context.Context, dst io.Writer, item downloadFile) error {
	var r io.Reader = bytes.NewReader(item.content)
	if item.path != "" {
		src, err := os.Open(item.path)
		if err != nil {
			return err
		}
		defer src.Close()
		r = src
	}
	h := sha256.New()
	if item.hash != "" {
		dst = io.MultiWriter(dst, h)
	}
	for remain := item.Size; remain > 0; {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := io.CopyN(dst, r, min(remain, 1<<20))
		if err != nil {
			return err
		}
		remain -= n
	}
	if item.hash != "" && fmt.Sprintf("%x", h.Sum(nil)) != item.hash {
		return errors.New("dataset changed")
	}
	return nil
}
