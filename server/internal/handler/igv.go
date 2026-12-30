package handler

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	octconfig "github.com/SchemaBio/Octopus/pkg/config"
	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/SchemaBio/Octopus/pkg/taskengine"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/SchemaBio/ZhiJi/server/internal/service"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (h *ResultHandler) RegisterIGV(results *gin.RouterGroup) {
	RegisterIGVRoutes(results, h.deps.Config.IGV, h.deps.Config.Task.ArchiveDir, func(c *gin.Context) map[string]interface{} {
		if c.Request.Method == http.MethodPost && strings.HasSuffix(c.FullPath(), "/snapshot") && !hasBusinessPermission(c, h.deps, "interpretation_reports.manage") {
			return nil
		}
		task, db := h.findTask(c)
		if task == nil {
			return nil
		}
		var art model.ResultArtifact
		err := db.Where("task_uuid = ? AND execution_attempt_id = ? AND kind = ?", task.UUID, taskAttemptID(task), "igv").First(&art).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return map[string]interface{}{}
		}
		var payload map[string]interface{}
		if err != nil || json.Unmarshal([]byte(art.PayloadJSON), &payload) != nil {
			response.ErrorInternal(c, "cannot load IGV session")
			return nil
		}
		addArchivedCNR(payload, h.deps.Config.Task.ArchiveDir, task.UUID, task.InternalID)
		filterBAM(payload, service.BAMDeadline(task, h.deps.Config.Storage.BAMRetentionDays), time.Now())
		return payload
	})
}

// Older imports only registered BAM and VCF. Restrict the fallback to this task's archived sample.
func addArchivedCNR(payload map[string]any, archive, uuid, sample string) {
	tracks, ok := payload["tracks"].([]any)
	if !ok || archive == "" || uuid == "" || sample == "" || filepath.Base(sample) != sample || payload["taskUuid"] != uuid {
		return
	}
	for _, item := range tracks {
		if track, ok := item.(map[string]any); ok && track["format"] == "cnr" {
			return
		}
	}
	path, err := taskengine.ResolveRegularFileInsideBase(filepath.Join(archive, uuid), uuid+".cnvkit.cnr")
	if err != nil {
		path, err = taskengine.ResolveRegularFileInsideBase(filepath.Join(archive, uuid), sample+".cnvkit.cnr")
	}
	if err == nil {
		payload["tracks"] = append(tracks, map[string]any{"id": "tumor-cnr", "name": "CNVkit CNR", "type": "cnv", "format": "cnr", "filePath": path})
	}
}

type igvTrack struct {
	ID, Name, Type, Format, MemberID, MemberRole, FilePath, IndexPath string
}

type igvSession struct {
	FusionVCF                             *igvTrack // Download only, never included in the viewer tracks.
	TaskUUID, ExecutionAttemptID, Version string
	Reference                             struct{ ID string }
	Tracks                                []igvTrack
}

func regular(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular() && st.Size() > 0
}

// RegisterIGVRoutes uses the same file whitelist for preview and authenticated tasks.
// Client requests use opaque track IDs and never supply a filesystem path.
func RegisterIGVRoutes(results *gin.RouterGroup, cfg octconfig.IGVConfig, archive string, load func(*gin.Context) map[string]interface{}) {
	route := func(c *gin.Context) {
		payload := load(c)
		if payload == nil {
			return
		}
		c.Header("Cache-Control", "private, no-store")
		var session igvSession
		raw, err := json.Marshal(payload)
		if err != nil || json.Unmarshal(raw, &session) != nil {
			response.ErrorInternal(c, "invalid IGV session")
			return
		}
		var fasta string
		switch session.Reference.ID {
		case "hg19":
			fasta = cfg.HG19.FASTAPath
		case "hg38":
			fasta = cfg.HG38.FASTAPath
		}
		base := "/v1/tasks/" + url.PathEscape(c.Param("id")) + "/results/igv"
		query := url.Values{"attempt": {session.ExecutionAttemptID}, "version": {session.Version}}
		endpoint := strings.TrimPrefix(c.FullPath(), results.BasePath()+"/igv")
		if endpoint == "" {
			ref := gin.H{"id": session.Reference.ID, "available": false}
			if regular(fasta) && regular(fasta+".fai") {
				ref["available"] = true
				ref["fastaURL"] = base + "/reference/fasta?" + query.Encode()
				ref["indexURL"] = base + "/reference/fai?" + query.Encode()
			}
			tracks := []gin.H{}
			available := false
			for _, t := range session.Tracks {
				live := regular(t.FilePath) && (t.IndexPath == "" || regular(t.IndexPath)) && (t.Format != "bam" || t.IndexPath != "")
				tracks = append(tracks, gin.H{
					"id":         t.ID,
					"name":       t.Name,
					"format":     t.Format,
					"type":       t.Type,
					"memberId":   t.MemberID,
					"memberRole": t.MemberRole,
					"available":  live,
					"hasIndex":   t.IndexPath != "",
				})
				available = available || live
			}
			response.Success(c, gin.H{
				"transport":          "api",
				"taskUuid":           session.TaskUUID,
				"executionAttemptId": session.ExecutionAttemptID,
				"version":            session.Version,
				"reference":          ref,
				"tracks":             tracks,
				"available":          available,
			})
			return
		}
		if session.Version == "" || session.ExecutionAttemptID == "" {
			if endpoint == "/snapshot" && c.Request.Method == "GET" {
				response.Success(c, gin.H{"available": false})
				return
			}
			response.ErrorNotFound(c, "no IGV session")
			return
		}
		switch endpoint {
		case "/snapshot":
			session.snapshot(c, archive, base, query)
		case "/urls":
			var req struct {
				Version  string
				TrackIDs []string
			}
			if c.ShouldBindJSON(&req) != nil || req.Version != session.Version {
				response.ErrorConflict(c, "IGV session changed")
				return
			}
			out := []gin.H{}
			for _, t := range session.Tracks {
				for _, id := range req.TrackIDs {
					if id != t.ID {
						continue
					}
					query.Set("trackId", id)
					link := base + "/file?" + query.Encode()
					item := gin.H{"id": id, "url": link + "&kind=data"}
					if t.IndexPath != "" {
						item["indexURL"] = link + "&kind=index"
					}
					out = append(out, item)
					break
				}
			}
			response.Success(c, gin.H{"transport": "api", "tracks": out, "expiresAt": time.Now().UTC().Add(time.Hour)})
		default:
			if c.Query("version") != session.Version || c.Query("attempt") != session.ExecutionAttemptID {
				response.ErrorConflict(c, "IGV session changed")
				return
			}
			var path string
			switch endpoint {
			case "/reference/fasta":
				path = fasta
			case "/reference/fai":
				if fasta != "" {
					path = fasta + ".fai"
				}
			case "/file":
				for _, t := range session.Tracks {
					if t.ID == c.Query("trackId") {
						if c.Query("kind") == "index" {
							path = t.IndexPath
						} else {
							path = t.FilePath
						}
						break
					}
				}
			}
			if !regular(path) {
				response.ErrorNotFound(c, "IGV file unavailable")
				return
			}
			c.Header("Content-Type", "application/octet-stream")
			c.File(path)
		}
	}
	for _, path := range []string{"/igv", "/igv/file", "/igv/reference/fasta", "/igv/reference/fai", "/igv/snapshot"} {
		results.GET(path, route)
	}
	results.POST("/igv/urls", route)
	results.POST("/igv/snapshot", route)
}

var locusPattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,64}:[1-9][0-9]{0,11}-[1-9][0-9]{0,11}$`)

const maxPNG = 8 << 20

func (s igvSession) snapshot(c *gin.Context, archive, base string, query url.Values) {
	locus := c.Query("locus")
	save := c.Request.Method == "POST"
	if save {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxPNG+65536)
		if c.Request.ParseMultipartForm(maxPNG+65536) != nil {
			response.ErrorBadRequest(c, "invalid snapshot upload")
			return
		}
		if c.PostForm("version") != s.Version {
			response.ErrorConflict(c, "IGV session changed")
			return
		}
		locus = c.PostForm("locus")
	}
	if !locusPattern.MatchString(locus) {
		response.ErrorBadRequest(c, "invalid locus")
		return
	}
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join([]string{s.TaskUUID, s.ExecutionAttemptID, s.Version, s.Reference.ID, locus}, "\x00"))))
	path := filepath.Join(archive, "igv-snapshots", key[:2], key+".png")
	if save {
		file, _, err := c.Request.FormFile("image")
		if err != nil {
			response.ErrorBadRequest(c, "image required")
			return
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, maxPNG+1))
		if err != nil || !validPNG(data) {
			response.ErrorBadRequest(c, "invalid or oversized PNG")
			return
		}
		if err := storeSnapshot(path, data); err != nil {
			response.ErrorInternal(c, "cannot store snapshot")
			return
		}
	}
	st, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		response.Success(c, gin.H{"available": false, "locus": locus})
		return
	}
	if err != nil || !st.Mode().IsRegular() {
		response.ErrorInternal(c, "cannot load snapshot")
		return
	}
	if !save && c.Query("image") == "1" {
		if c.Query("attempt") != s.ExecutionAttemptID || c.Query("version") != s.Version {
			response.ErrorConflict(c, "snapshot changed")
			return
		}
		c.Header("Content-Type", "image/png")
		c.Header("X-Content-Type-Options", "nosniff")
		c.File(path)
		return
	}
	query.Set("locus", locus)
	query.Set("image", "1")
	response.Success(c, gin.H{
		"transport": "api",
		"available": true,
		"url":       base + "/snapshot?" + query.Encode(),
		"locus":     locus,
		"reference": s.Reference.ID,
		"createdAt": st.ModTime().UTC(),
	})
}

func validPNG(data []byte) bool {
	if len(data) > maxPNG {
		return false
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > 16000000 {
		return false
	}
	_, err = png.Decode(bytes.NewReader(data))
	return err == nil
}

func storeSnapshot(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".snapshot-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(data)
	if err := f.Close(); err != nil {
		return err
	}
	if writeErr != nil {
		return writeErr
	}
	return publishArchive(f.Name(), path)
}

var publishMu sync.Mutex

func publishArchive(tmp, path string) error {
	// Keep readers away from partial files. Both names are in the same directory.
	publishMu.Lock()
	defer publishMu.Unlock()
	if regular(path) {
		return nil
	}
	return os.Rename(tmp, path)
}
