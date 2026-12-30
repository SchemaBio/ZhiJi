package handler

import (
	"archive/zip"
	"bytes"
	"encoding/json"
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
	data := filepath.Join(dir, "sample.bam")
	if err := os.WriteFile(data, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	src := &DownloadSource{"task", "a", map[string]map[string]interface{}{
		"context": {"version": "v1"},
		"igv":     {"version": "v1", "tracks": []gin.H{{"id": "tumor-bam", "filePath": data, "format": "bam"}}},
	}}
	taskDir := filepath.Join(dir, "task")
	if err := os.Mkdir(taskDir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"sample.sv.filtered.vcf.gz", "sample.sv.filtered.vcf.gz.tbi", "sample.cnvkit.cnr", "fusion.parquet"} {
		if err := os.WriteFile(filepath.Join(taskDir, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	igv := src.Artifacts["igv"]
	igv["taskUuid"] = "task"
	igv["tracks"] = []any{map[string]any{"id": "tumor-bam", "filePath": data, "format": "bam"}}
	addArchivedDownloads(igv, dir, "task", "sample")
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
	if strings.Contains(cat, "filePath") || strings.Contains(cat, ".parquet") || !strings.Contains(cat, "ready") || !strings.Contains(cat, "task-task-results.zip") {
		t.Fatal(cat)
	}
	fetch("GET", "/files/fusion?attempt=old&version=v1", 409)
	fetch("GET", "/files/fusion?attempt=a&version=v1", 404)
	for _, id := range []string{"fusion-vcf", "fusion-vcf-index", "tumor-cnr"} {
		fetch("GET", "/files/"+id+"?attempt=a&version=v1", 200)
	}
	fetch("GET", "/files/unknown?attempt=a&version=v1", 404)
	raw := fetch("GET", "/files/zip?attempt=a&version=v1", 200)
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if len(archive.File) != 4 || archive.File[0].Name != "context.json" || archive.File[1].Name != "sample.sv.filtered.vcf.gz" || archive.File[2].Name != "sample.sv.filtered.vcf.gz.tbi" || archive.File[3].Name != "sample.cnvkit.cnr" {
		t.Fatal("unexpected package contents")
	}
	if err := buildPackage(t.Context(), filepath.Join(dir, "bad.zip"), []downloadFile{{Name: "bad", Size: 4, path: data, hash: "wrong"}}); err == nil {
		t.Fatal("accepted modified dataset")
	}
}

func TestOriginalDownloadNames(t *testing.T) {
	dir := t.TempDir()
	for _, prefix := range []string{"202411", "d95ce05b-8a38-4274-90c7-1298706a638a"} {
		tracks := []gin.H{}
		want := map[string]string{}
		for _, spec := range []struct{ id, suffix, index string }{{"tumor-bam", ".markdup.bam", ".bai"}, {"normal-bam", ".normal.markdup.bam", ".bai"}, {"snv-vcf", ".filtered.vcf.gz", ".tbi"}} {
			name := prefix + spec.suffix
			path := filepath.Join(dir, name)
			for _, file := range []string{path, path + spec.index} {
				if err := os.WriteFile(file, []byte("data"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			tracks = append(tracks, gin.H{"id": spec.id, "filePath": path, "indexPath": path + spec.index})
			want[spec.id] = name
			want[spec.id+"-index"] = name + spec.index
		}
		src := DownloadSource{Artifacts: map[string]map[string]any{"context": {"version": "v1"}, "igv": {"version": "v1", "tracks": tracks}}}
		files, _ := src.files()
		for _, file := range files {
			if file.ID == "context" {
				continue
			}
			if file.Name != want[file.ID] {
				t.Fatalf("unexpected download %s: %s", file.ID, file.Name)
			}
			delete(want, file.ID)
		}
		if len(want) != 0 {
			t.Fatal(want)
		}
	}
}
