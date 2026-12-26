package handler

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	octconfig "github.com/SchemaBio/Octopus/pkg/config"
	"github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/gin-gonic/gin"
)

func TestCompletion(t *testing.T) {
	task := coremodel.Task{UUID: "task", ExecutionAttemptID: "current", Status: coremodel.TaskStatusRunning}
	now := time.Now()
	if changeCompletion(&task, "current", true, "actor", now) == nil {
		t.Fatal("locked running task")
	}
	task.Status = coremodel.TaskStatusPendingInterpretation
	if changeCompletion(&task, "old", true, "actor", now) == nil {
		t.Fatal("accepted stale attempt")
	}
	if changeCompletion(&task, "current", true, "actor", now) != nil || task.InterpretationCompletedAt == nil {
		t.Fatal("cannot lock")
	}
	if changeCompletion(&task, "current", true, "other", now) != nil || task.InterpretationCompletedBy != "actor" {
		t.Fatal("lost actor")
	}
	if changeCompletion(&task, "old", false, "actor", now) == nil {
		t.Fatal("stale reopen")
	}
	if changeCompletion(&task, "current", false, "actor", now) != nil || task.InterpretationCompletedAt != nil || task.InterpretationCompletedBy != "" {
		t.Fatal("cannot reopen")
	}
}

func TestIGV(t *testing.T) {
	dir := t.TempDir()
	fasta := filepath.Join(dir, "ref.fa")
	for _, p := range []string{fasta, fasta + ".fai", fasta + ".bam", fasta + ".bai"} {
		if err := os.WriteFile(p, []byte("abcdef"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var cfg octconfig.IGVConfig
	cfg.HG38.FASTAPath = fasta
	r := gin.New()
	version := "v1"
	RegisterIGVRoutes(r.Group("/v1/tasks/:id/results"), cfg, dir, func(c *gin.Context) map[string]interface{} {
		return gin.H{"taskUuid": c.Param("id"), "executionAttemptId": "a", "version": version, "reference": gin.H{"id": "hg38"}, "tracks": []gin.H{{"id": "tumor", "format": "bam", "filePath": fasta + ".bam", "indexPath": fasta + ".bai"}}}
	})
	base := "/v1/tasks/test/results/igv"
	request := func(req *http.Request, status int) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s: %d %s", req.URL, rec.Code, rec.Body)
		}
		return rec
	}
	get := func(path string, code int) string {
		return request(httptest.NewRequest("GET", path, nil), code).Body.String()
	}
	session := get(base, 200)
	if bytes.Contains([]byte(session), []byte("filePath")) || !bytes.Contains([]byte(session), []byte("fastaURL")) {
		t.Fatal(session)
	}
	req := httptest.NewRequest("GET", base+"/reference/fasta?attempt=a&version=v1", nil)
	req.Header.Set("Range", "bytes=1-2")
	if request(req, 206).Body.String() != "bc" {
		t.Fatal("bad range")
	}
	get(base+"/file?attempt=a&version=v1&trackId=missing", 404)
	snap := base + "/snapshot?locus=chr1:1-100"
	if !bytes.Contains([]byte(get(snap, 200)), []byte("false")) {
		t.Fatal("expected empty snapshot")
	}
	post := func(version string, data []byte, code int) string {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		w.WriteField("version", version)
		w.WriteField("locus", "chr1:1-100")
		part, _ := w.CreateFormFile("image", "name.png")
		part.Write(data)
		w.Close()
		req := httptest.NewRequest("POST", base+"/snapshot", &body)
		req.Header.Set("Content-Type", w.FormDataContentType())
		return request(req, code).Body.String()
	}
	post("old", nil, 409)
	post("v1", []byte("bad"), 400)
	var img bytes.Buffer
	png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 5, 5)))
	var saved struct{ Data struct{ URL string } }
	if err := json.Unmarshal([]byte(post("v1", img.Bytes(), 200)), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Data.URL == "" || get(saved.Data.URL, 200) != img.String() {
		t.Fatal("snapshot did not round trip")
	}
	version = "v2"
	if !bytes.Contains([]byte(get(snap, 200)), []byte("false")) {
		t.Fatal("stale snapshot returned")
	}
}

func TestDownloadPackage(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "data.parquet")
	if err := os.WriteFile(data, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	src := &DownloadSource{"task", "a", map[string]model.ResultDataset{"fusion": {FilePath: data, DataVersion: "v1"}}, map[string]map[string]interface{}{
		"context": {"version": "v1"},
		"igv":     {"version": "v1", "tracks": []gin.H{{"id": "tumor-bam", "filePath": data, "format": "bam"}}},
	}}
	r := gin.New()
	RegisterDownloads(r.Group("/tasks"), dir, func(*gin.Context) *DownloadSource { return src })
	fetch := func(method, path string, status int) []byte {
		t.Helper()
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(method, "/tasks/task/downloads"+path, nil))
		if rec.Code != status {
			t.Fatalf("%s %d %s", path, rec.Code, rec.Body)
		}
		return rec.Body.Bytes()
	}
	cat := string(fetch("POST", "/prepare", 200))
	if strings.Contains(cat, "filePath") || !strings.Contains(cat, "ready") {
		t.Fatal(cat)
	}
	fetch("GET", "/files/fusion?attempt=old&version=v1", 409)
	fetch("GET", "/files/unknown?attempt=a&version=v1", 404)
	raw := fetch("GET", "/files/zip?attempt=a&version=v1", 200)
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if len(archive.File) != 2 || archive.File[0].Name != "context.json" || archive.File[1].Name != "fusion.parquet" {
		t.Fatal("unexpected package contents")
	}
	if err := buildPackage(t.Context(), filepath.Join(dir, "bad.zip"), []downloadFile{{Name: "bad", Size: 4, path: data, hash: "wrong"}}); err == nil {
		t.Fatal("accepted modified dataset")
	}
}
