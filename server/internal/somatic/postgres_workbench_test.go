package somatic

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	octapp "github.com/SchemaBio/Octopus/pkg/app"
	"github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/database"
	"github.com/SchemaBio/ZhiJi/server/internal/config"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// Run against an isolated test database. All schema and fixture writes roll back.
func TestPostgresWorkbench(t *testing.T) {
	dsn := os.Getenv("ZHIJI_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("ZHIJI_TEST_POSTGRES_DSN unset")
	}
	cfg := config.Load()
	cfg.Database.DSN = dsn
	cfg.Task.ArchiveDir = t.TempDir()
	db, err := database.Open(cfg.Database, "release")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	t.Run("LocalExecution", func(t *testing.T) { testLocalExecution(t, dsn) })
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	schema := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := tx.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec("SET LOCAL search_path TO " + schema).Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.AutoMigrate(append(model.SomaticModels(), &coremodel.Task{}, &coremodel.DataAsset{})...); err != nil {
		t.Fatal(err)
	}
	id := uuid.NewString()
	task := coremodel.Task{UUID: id, ID: id, Name: "Test", Template: "tumor_single", InputJSON: "{}", Status: coremodel.TaskStatusPendingInterpretation, ResultImportStatus: coremodel.ResultImportStatusSuccess, ExecutionAttemptID: "a"}
	if err := tx.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	for kind, payload := range map[string]string{
		"context": `{"version":"v1","qc":[{"memberRole":"tumor","memberId":"T","metrics":[{"key":"totalReads","value":500,"unit":"reads"}]}],"reference":{"declaredId":"hg19"}}`,
		"hotspot": `{"datasetVersion":"v1","rows":[{"id":"row1","variant":{"gene":"Sample","chromosome":"1","position":33,"ref":"G","alt":"A"}}]}`,
	} {
		art := model.ResultArtifact{ID: uuid.NewString(), TaskUUID: id, ExecutionAttemptID: "a", Kind: kind, DataVersion: "v1", PayloadJSON: payload}
		if err := tx.Create(&art).Error; err != nil {
			t.Fatal(err)
		}
	}
	cfg.JWT.Secret = strings.Repeat("a", 32)
	t.Setenv("ZHIJI_REPORT_ENDPOINTS", "https://example.invalid/render")
	actor := uint(1)
	r := gin.New()
	deps := &octapp.CoreDeps{Config: cfg, DB: tx, AuthMiddleware: func(c *gin.Context) {
		c.Set("user_id", actor)
		c.Set("email", "test@example.com")
		c.Set("role", string(coremodel.SystemRoleSuperAdmin))
	}}
	if err := NewPlugin().RegisterRoutes(r, r.Group("/api/v1"), deps); err != nil {
		t.Fatal(err)
	}
	call := func(method, url, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1"+url, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s: %d %s", url, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	taskURL := "/tasks/" + id
	calls := 0
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		content := `{"summary":"review-draft","evidence":["depth=40"],"limitations":["unknown limit"]}`
		json.NewEncoder(w).Encode(gin.H{"choices": []gin.H{{"message": gin.H{"content": content}}}})
	}))
	defer provider.Close()
	t.Setenv("ZHIJI_AI_ENDPOINT", provider.URL)
	t.Setenv("ZHIJI_AI_KEY", "")
	t.Setenv("ZHIJI_AI_MODEL", "mock")
	t.Setenv("AI_ALLOW_PRIVATE_ENDPOINTS", "true")
	assessment := taskURL + "/results/assessment"
	input := `{"table":"hotspot","rowId":"row1","version":"v1","attemptId":"a","facts":{"depth":"40"},"generate":true}`
	read := strings.Replace(input, "true", "false", 1)
	call("POST", assessment, strings.Replace(input, `"a"`, `"old"`, 1), 409)
	call("POST", assessment, strings.Replace(input, "v1", "v0", 1), 409)
	call("POST", assessment, read, 200)
	if calls != 0 {
		t.Fatal("lookup generated a draft")
	}
	for _, body := range []string{input, read, input} {
		if !strings.Contains(call("POST", assessment, body, 200), "review-draft") {
			t.Fatal("draft unavailable")
		}
	}
	if calls != 1 || strings.Contains(call("POST", assessment, strings.Replace(read, "40", "45", 1), 200), "review-draft") {
		t.Fatal("incorrect draft reuse")
	}
	completion := taskURL + "/interpretation-completion"
	view := taskURL + "/results/tables/hotspot/views"
	focus := taskURL + "/results/rows/hotspot/row1/focus"
	edit := `{"attemptId":"a","datasetVersion":"v1","adjustments":{"focused":true}}`
	call("PUT", completion, `{"attemptId":"old","completed":true}`, 409)
	call("PUT", completion, `{"attemptId":"a","completed":true}`, 200)
	if !strings.Contains(call("GET", taskURL, "", 200), "test@example.com") {
		t.Fatal("actor not persisted")
	}
	call("PUT", focus, edit, 409)
	call("POST", assessment, strings.Replace(input, "40", "45", 1), 409)
	if calls != 1 {
		t.Fatal("locked task generated a draft")
	}
	call("DELETE", taskURL, "", 409)
	call("PUT", taskURL, `{"remark":"locked"}`, 409)
	call("POST", taskURL+"/results/import", `{"summaryPath":"unavailable"}`, 409)
	call("PUT", view, `{"name":"example","state":{},"expectedVersion":0}`, 200)
	call("POST", view, `{"name":"example","state":{},"expectedVersion":0}`, 409)
	call("POST", view, `{"name":"example","state":{},"expectedVersion":1}`, 200)
	call("PUT", completion, `{"attemptId":"a","completed":false}`, 200)
	call("PUT", focus, edit, 200)
	call("PUT", focus, edit, 409)
	body := call("GET", "/history/sync?table=hotspot", "", 200)
	var data struct {
		Data struct {
			Rows []struct {
				ID     string
				Fields map[string]string
			}
		}
	}
	if json.Unmarshal([]byte(body), &data) != nil || len(data.Data.Rows) != 1 || data.Data.Rows[0].Fields["gene"] != "Sample" {
		t.Fatal(body)
	}
	call("GET", "/history/focuses/"+data.Data.Rows[0].ID, "", 200)
	call("GET", "/dashboard/stats", "", 200)
	call("GET", "/tasks/stats", "", 200)
	call("GET", taskURL+"/progress", "", 200)
	call("GET", taskURL+"/logs", "", 200)
	call("POST", taskURL+"/downloads/prepare", "", 200)
	call("GET", taskURL+"/downloads/files/zip?attempt=a&version=v1", "", 200)

	preview := call("GET", taskURL+"/report-preview", "", 200)
	if !strings.Contains(preview, `"gene":"Sample"`) || !strings.Contains(preview, `"totalReads"`) {
		t.Fatal("focused row missing")
	}
	call("POST", "/report-templates", `{"name":"external","apiEndpoint":"https://untrusted.invalid","apiKey":"test-key","contractVersion":"report-snapshot-v2"}`, 400)
	svc := call("POST", "/report-templates", `{"name":"external","apiEndpoint":"https://example.invalid/render","apiKey":"test-key","contractVersion":"report-snapshot-v2"}`, 201)
	if strings.Contains(svc, "test-key") {
		t.Fatal("credential exposed")
	}
	var tmpl model.ReportTemplate
	if tx.First(&tmpl).Error != nil || bytes.Contains(tmpl.Credential, []byte("test-key")) {
		t.Fatal("invalid template credential")
	}
	tplURL := "/report-templates/" + tmpl.ID
	call("PUT", tplURL, `{"name":"stale","apiEndpoint":"https://example.invalid/render","expectedRevision":0,"contractVersion":"report-snapshot-v2"}`, 409)
	call("PUT", tplURL+"/status", `{"isActive":false}`, 200)
	call("DELETE", tplURL, "", 200)
	reports := taskURL + "/reports"
	req := `{"templateId":"somatic-workbook","clientRequestId":"one"}`
	workbook := call("POST", reports, req, 200)
	if !strings.HasPrefix(workbook, "PK") || call("POST", reports, req, 200) != workbook {
		t.Fatal("report replay")
	}
	var report model.Report
	if tx.First(&report).Error != nil {
		t.Fatal("missing report")
	}
	fileURL := reports + "/" + report.ID
	if call("GET", fileURL+"/download", "", 200) != workbook {
		t.Fatal("report mismatch")
	}
	call("PATCH", fileURL+"/status", `{"status":"PENDING_REVIEW"}`, 200)
	if !strings.Contains(call("GET", "/dashboard/stats", "", 200), `"pendingReports":1`) {
		t.Fatal("pending count")
	}
	call("PATCH", fileURL+"/status", `{"status":"APPROVED"}`, 403)
	actor = 2
	call("PATCH", fileURL+"/status", `{"status":"APPROVED"}`, 409)
	call("PUT", completion, `{"attemptId":"a","completed":true}`, 200)
	// Approval must compare the stored snapshot even when the same attempt is locked again.
	var adjusted model.ResultRowAdjustment
	if err := tx.First(&adjusted, "task_uuid = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	old := adjusted.AdjustmentsJSON
	if err := tx.Model(&adjusted).Update("adjustments_json", `{"focused":true,"interpretation":"changed"}`).Error; err != nil {
		t.Fatal(err)
	}
	call("PATCH", fileURL+"/status", `{"status":"APPROVED"}`, 409)
	if err := tx.Model(&adjusted).Update("adjustments_json", old).Error; err != nil {
		t.Fatal(err)
	}
	call("PATCH", fileURL+"/status", `{"status":"APPROVED"}`, 200)
	call("PATCH", fileURL+"/status", `{"status":"RELEASED"}`, 200)
	call("DELETE", fileURL, "", 409)
	for content, want := range map[string]int{workbook: 201, "bad": 400} {
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		file, err := writer.CreateFormFile("file", "test.xlsx")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = file.Write([]byte(content))
		_ = writer.Close()
		request := httptest.NewRequest("POST", "/api/v1"+reports+"/upload", &body)
		request.Header.Set("Content-Type", writer.FormDataContentType())
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, request)
		if rec.Code != want {
			t.Fatalf("upload: %d %s", rec.Code, rec.Body)
		}
	}
	if err := tx.Model(&task).Update("expires_at", time.Now().Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	call("GET", fileURL+"/download", "", 404)
	call("GET", taskURL+"/downloads/files/zip?attempt=a&version=v1", "", 404)
}
