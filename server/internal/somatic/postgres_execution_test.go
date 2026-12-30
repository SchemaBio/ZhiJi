package somatic

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	octapp "github.com/SchemaBio/Octopus/pkg/app"
	cm "github.com/SchemaBio/Octopus/pkg/coremodel"
	"github.com/SchemaBio/Octopus/pkg/database"
	"github.com/SchemaBio/ZhiJi/server/internal/config"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

// The child process exercises the runner's real argv, input file and result
// discovery contract without a container runtime or human sequencing data.
func TestMain(m *testing.M) {
	if os.Getenv("ZHIJI_FIXTURE_RUNNER") == "1" && len(os.Args) > 1 && os.Args[1] == "run" {
		if err := fixtureRunner(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	gin.SetMode(gin.TestMode)
	os.Exit(m.Run())
}
func fixtureRunner() error {
	args := os.Args
	dir := args[len(args)-1]
	data, err := os.ReadFile(args[len(args)-3])
	if err != nil {
		return err
	}
	var input map[string]any
	if err = json.Unmarshal(data, &input); err != nil {
		return err
	}
	workflow := "TumorOnlyCancer."
	roles := []string{"read_1", "read_2", "bed"}
	taskID := filepath.Base(filepath.Dir(dir))
	if input["PairCancer.normal"] == taskID+".normal" {
		workflow = "PairCancer."
		roles = append(roles, "normal_1", "normal_2")
	}
	for _, role := range roles {
		path, ok := input[workflow+role].(string)
		if !ok || !filepath.IsAbs(path) {
			return fmt.Errorf("missing %s", role)
		}
		if _, err = os.Stat(path); err != nil {
			return err
		}
	}
	if input[workflow+"prefix"] != taskID {
		return fmt.Errorf("bad sample")
	}
	vcf := "##fileformat=VCFv4.2\n#CHROM\tPOS\tID\tREF\tALT\tQUAL\tFILTER\tINFO\n1\t42\t.\tA\tT\t50\tPASS\t.\n"
	if err = os.WriteFile(filepath.Join(dir, "result.vcf"), []byte(vcf), 0600); err != nil {
		return err
	}
	if workflow == "PairCancer." {
		// Missing summary simulates a delayed results transfer.
		return nil
	}
	// MiniWDL normally prints an outputs object pointing to a generated file.
	if err := json.NewEncoder(os.Stdout).Encode(map[string]any{"outputs": map[string]string{"TumorOnlyCancer.summary": filepath.Join(dir, "generated.json")}}); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "generated.json"), []byte(`{"prefix":"`+taskID+`","pipeline":"Cancer_TumorOnly","status":"Success","snv_vcf":"result.vcf"}`), 0600)
}

func testLocalExecution(t *testing.T, dsn string) {
	t.Setenv("ZHIJI_FIXTURE_RUNNER", "1")
	t.Setenv("ZHIJI_RUNTIME_PROFILE", "16C")
	t.Setenv("ZHIJI_MAX_CONCURRENT", "1")
	cfg := config.Load()
	cfg.Database.DSN = dsn
	cfg.Sepiida.Enabled = false
	cfg.Task.DefaultExecutor = "local"
	cfg.Task.OutputDir = t.TempDir()
	cfg.Task.TemplateDir = t.TempDir()
	cfg.Task.ReferenceDir = t.TempDir()
	cfg.Storage.LocalDir = t.TempDir()
	cfg.Storage.Provider = "local"
	cfg.Storage.RetentionDays = 30
	cfg.RetentionBackupPolicyVerified = true
	cfg.Storage.BAMRetentionDays = 7
	t.Setenv("ZHIJI_LOCAL_UPLOAD_CLEANUP_ENABLED", "true")
	t.Setenv("ZHIJI_LOCAL_BAM_CLEANUP_ENABLED", "true")
	cfg.Storage.ScanLocalDir = t.TempDir()
	cfg.IGV.HG38.FASTAPath = ""
	exe, err := os.Executable()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(err)
	cfg.Task.MiniWDLPath = exe
	db, err := database.Open(cfg.Database, "release")
	must(err)
	pool, err := db.DB()
	must(err)
	defer pool.Close()
	// Workers commit independently. Use a dedicated connection and a private
	// schema, and never fall back to an existing table on the search path.
	pool.SetMaxOpenConns(1)
	schema := "execution_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	must(db.Exec("CREATE SCHEMA " + schema).Error)
	defer func() { must(db.Exec("DROP SCHEMA " + schema + " CASCADE").Error) }()
	must(db.Exec("SET search_path TO " + schema).Error)
	must(db.AutoMigrate(append(model.SomaticModels(), &cm.Task{}, &cm.UploadJob{}, &cm.UploadFile{}, &cm.UploadMultipartSession{}, &cm.UploadMultipartPart{}, &cm.DataAsset{}, &cm.TaskDataAsset{})...))
	for _, name := range []string{"conf/local.cfg", "conf/runtime.16C.json", "main_tumor_only.wdl", "main_pair.wdl"} {
		path := filepath.Join(cfg.Task.TemplateDir, name)
		must(os.MkdirAll(filepath.Dir(path), 0700))
		must(os.WriteFile(path, []byte("{}"), 0600))
	}
	for _, name := range []string{"vep", "schema_bundle"} {
		must(os.MkdirAll(filepath.Join(cfg.Task.ReferenceDir, name), 0700))
	}
	for _, suffix := range []string{"", ".fai"} {
		must(os.WriteFile(filepath.Join(cfg.Task.ReferenceDir, "Homo_sapiens.GRCh38.dna.primary_assembly.fa"+suffix), []byte("fixture"), 0600))
	}
	r := gin.New()
	actor := uint(1)
	deps := &octapp.CoreDeps{DB: db, Config: cfg, AuthMiddleware: func(c *gin.Context) {
		c.Set("user_id", actor)
		c.Set("email", "test@example.com")
		c.Set("role", string(cm.SystemRoleSuperAdmin))
	}}
	plugin := NewPlugin()
	must(plugin.RegisterRoutes(r, r.Group("/api/v1"), deps))
	request := func(method, path, content string, body io.Reader, status int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1"+path, body)
		req.Header.Set("Content-Type", content)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s got %d want %d %s", method, path, rec.Code, status, rec.Body)
		}
		var response struct{ Data json.RawMessage }
		must(json.Unmarshal(rec.Body.Bytes(), &response))
		return response.Data
	}
	call := func(method, path, raw string, status int) []byte {
		t.Helper()
		return request(method, path, "application/json", strings.NewReader(raw), status)
	}
	upload := func(path, name string, data []byte) []byte {
		t.Helper()
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		part, err := w.CreateFormFile("file", name)
		must(err)
		_, err = part.Write(data)
		must(err)
		must(w.Close())
		return request("POST", path, w.FormDataContentType(), &buf, 200)
	}
	var sample struct{ ID string }
	must(json.Unmarshal(call("POST", "/samples", `{"internal_id":"T1"}`, 201), &sample))
	call("POST", "/samples", `{"internal_id":"N1"}`, 201)
	var list model.GeneList
	payload := `{"name":"Panel","genes":["a"," A ","b"],"description":"old"}`
	must(json.Unmarshal(call("POST", "/gene-lists", payload, 201), &list))
	if list.ID == "" || strings.Join(list.Genes, ",") != "A,B" || list.Revision != 1 {
		t.Fatalf("gene list %+v", list)
	}
	call("POST", "/gene-lists", payload, 409)
	path := "/gene-lists/" + list.ID
	actor = 2
	call("GET", path, "", 404)
	call("DELETE", path, "", 404)
	if !bytes.Contains(call("GET", "/gene-lists", "", 200), []byte(`"total":0`)) {
		t.Fatal("foreign list visible")
	}
	actor = 1
	edit := `{"expected_revision":1,"name":"Edited","genes":["C"]}`
	must(json.Unmarshal(call("PUT", path, edit, 200), &list))
	if list.Revision != 2 || list.Description != "" || strings.Join(list.Genes, ",") != "C" {
		t.Fatalf("edit %+v", list)
	}
	call("PUT", path, edit, 409)
	if !bytes.Contains(call("GET", "/gene-lists?search=edit&page_size=1", "", 200), []byte(`"genes":["C"]`)) {
		t.Fatal("gene list not saved")
	}
	call("DELETE", path, "", 200)
	call("GET", path, "", 404)
	for _, file := range []string{"hg38_reference.cnvkit.cnn", "Gencode.GRCh38.cnvkit.target.bed"} {
		must(os.WriteFile(filepath.Join(cfg.Task.ReferenceDir, "schema_bundle", file), []byte("fixture"), 0600))
	}
	var refs []struct {
		Status  string
		Missing []string `json:"missing_files"`
	}
	must(json.Unmarshal(call("GET", "/cnv-baselines", "", 200), &refs))
	if len(refs) != 2 || len(refs[0].Missing) != 2 || refs[1].Status != "completed" {
		t.Fatalf("baseline inventory %+v", refs)
	}
	var preset struct{ ID, Version string }
	base := `"base_pipeline_id":"builtin-tumor-single-hg38","name":"Test preset"`
	must(json.Unmarshal(call("POST", "/pipelines", "{"+base+"}", 201), &preset))
	if preset.ID == "" || preset.Version != "v1" || !bytes.Contains(call("GET", "/pipelines", "", 200), []byte(preset.ID)) {
		t.Fatal("missing preset")
	}
	const noBED = `{"sampleId":"T1","pipelineId":"builtin-tumor-single-hg38"}`
	call("POST", "/tasks/estimate", noBED, 400)
	call("POST", "/tasks", noBED, 400)
	call("POST", "/tasks", `{"sampleId":"T1","pipelineId":"builtin-tumor-paired-hg38","normal_sample_id":"N1"}`, 400)
	var bedJob struct{ Files []struct{ ID string } }
	must(json.Unmarshal(call("POST", "/upload/jobs", `{"file_type":"bed","reference_genome":"GRCh38","files":[{"file_name":"target.bed","read_type":"bed","file_size":7}]}`, 201), &bedJob))
	bedID := bedJob.Files[0].ID
	call("POST", "/upload/files/"+bedID+"/start", "{}", 200)
	upload("/upload/local/"+bedID, "target.bed", []byte("1\t1\t20\n"))
	custom := fmt.Sprintf(`{"sampleId":"T1","pipelineId":%q,"template":"tumor_single","bed_asset_id":%q}`, preset.ID, bedID)
	call("POST", "/tasks/estimate", custom, 200)
	call("POST", "/tasks/estimate", strings.Replace(custom, "{", `{"pipelineVersion":"v0",`, 1), 400)
	var saved struct{ ID string }
	must(json.Unmarshal(call("POST", "/tasks", custom, 201), &saved))
	call("PUT", "/pipelines/"+preset.ID, "{"+base+`,"status":"inactive","version":"v1"}`, 200)
	call("POST", "/tasks/estimate", custom, 400)
	call("DELETE", "/pipelines/"+preset.ID, "", 200)
	if !bytes.Contains(call("GET", "/tasks/"+saved.ID, "", 200), []byte(preset.ID)) {
		t.Fatal("pipeline snapshot lost")
	}
	call("POST", "/tasks/"+saved.ID+"/stop", "{}", 200)
	call("DELETE", "/tasks/"+saved.ID, "", 200)
	input := fmt.Sprintf(`{"sampleId":"T1","pipelineId":"builtin-tumor-single-hg38","inputs":{"read_1":"/arbitrary","prefix":"ignored","bed_asset_id":%q}}`, bedID)
	call("POST", "/tasks/estimate", input, 200)
	call("POST", "/tasks", `{"sampleId":"T1","pipelineId":"builtin-tumor-paired-hg38","normal_sample_id":"T1"}`, 400)
	var task struct {
		ID, Status string
		Attempt    string `json:"attempt_id"`
	}
	must(json.Unmarshal(call("POST", "/tasks", input, 201), &task))
	if task.Status != "waiting_for_data" || task.Attempt == "" {
		t.Fatalf("task %+v", task)
	}
	url := "/tasks/" + task.ID
	call("POST", url+"/results/import/retry", "{}", 409)
	call("POST", url+"/stop", "{}", 200)
	old := task.Attempt
	must(json.Unmarshal(call("POST", url+"/retry", "{}", 200), &task))
	if task.Status != "queued" || task.Attempt == old {
		t.Fatalf("retry %+v", task)
	}
	call("POST", url+"/stop", "{}", 200)
	call("DELETE", url, "", 200)
	must(json.Unmarshal(call("POST", "/tasks", input, 201), &task))
	url = "/tasks/" + task.ID

	book := excelize.NewFile()
	defer book.Close()
	must(book.SetSheetRow("Sheet1", "A1", &[]string{"样本ID", "流程ID", "对照样本ID", "BED文件ID"}))
	must(book.SetSheetRow("Sheet1", "A2", &[]string{"T1", "builtin-tumor-paired-hg38", "N1", bedID}))
	buf, err := book.WriteToBuffer()
	must(err)
	preview := upload("/tasks/batch/preview", "batch.xlsx", buf.Bytes())
	if !bytes.Contains(preview, []byte(`"valid_rows":1`)) {
		t.Fatal(string(preview))
	}
	invalid := call("POST", "/tasks/batch", fmt.Sprintf(`{"rows":[{"row_number":2,"sample_identifier":"T1","pipeline_id":"builtin-tumor-single-hg38","bed_asset_id":%q},{"row_number":3,"sample_identifier":"T1","pipeline_id":"builtin-tumor-single-hg38"}]}`, bedID), 200)
	if !bytes.Contains(invalid, []byte(`"skipped_count":1`)) {
		t.Fatal(string(invalid))
	}
	batch := call("POST", "/tasks/batch", string(preview), 200)
	if !bytes.Contains(batch, []byte(`"created_count":1`)) {
		t.Fatal(string(batch))
	}
	const fastq = "@r\nAC\n+\n!!\n"
	var job struct {
		ID    string
		Files []struct{ ID string }
	}
	must(json.Unmarshal(call("POST", "/upload/jobs", `{"file_type":"fastq_paired","internal_id":"T1","files":[{"file_name":"T1_R1.fastq","read_type":"read1","file_size":11},{"file_name":"T1_R2.fastq","read_type":"read2","file_size":11}]}`, 201), &job))
	if len(job.Files) != 2 {
		t.Fatal("missing files")
	}
	for i, file := range job.Files {
		base := "/upload/files/" + file.ID
		call("POST", base+"/start", "{}", 200)
		if i == 0 {
			upload("/upload/local/"+file.ID, "T1_R1.fastq", []byte(fastq))
			continue
		}
		var session struct {
			ID string `json:"session_id"`
		}
		must(json.Unmarshal(call("POST", base+"/multipart", "{}", 200), &session))
		parts := base + "/multipart/" + session.ID
		call("POST", parts+"/parts/presign", `{"part_numbers":[1]}`, 200)
		data := request("PUT", "/upload/local/"+file.ID+"/multipart/"+session.ID+"/1", "application/octet-stream", strings.NewReader(fastq), 200)
		var part struct{ ETag string }
		must(json.Unmarshal(data, &part))
		call("PUT", parts+"/parts", fmt.Sprintf(`{"part_number":1,"size":11,"etag":"%s"}`, part.ETag), 200)
		resume := call("POST", base+"/multipart", "{}", 200)
		if !bytes.Contains(resume, []byte(`"completed_parts":[1]`)) {
			t.Fatal(string(resume))
		}
		call("POST", parts+"/complete", "{}", 200)
	}
	sampleURL := "/samples/" + sample.ID
	if got := call("GET", sampleURL, "", 200); !bytes.Contains(got, []byte(`"match_status":"matched"`)) {
		t.Fatal(string(got))
	}
	call("DELETE", sampleURL+"/matched-pair", "", 200)
	call("POST", sampleURL+"/matched-pair/upload-job", fmt.Sprintf(`{"upload_job_id":"%s"}`, job.ID), 200)
	call("GET", sampleURL+"/data-link", "", 200)
	call("POST", "/data/local-import", `{"internal_id":"bad","vcf_path":"../outside.vcf"}`, 400)
	var paired struct {
		Results []struct{ Task struct{ ID string } }
	}
	must(json.Unmarshal(batch, &paired))
	pairID := paired.Results[0].Task.ID
	r1 := filepath.Join(cfg.Storage.ScanLocalDir, "N1_R1.fastq")
	r2 := filepath.Join(cfg.Storage.ScanLocalDir, "N1_R2.fastq")
	must(os.WriteFile(r1, []byte(fastq), 0600))
	must(os.WriteFile(r2, []byte(fastq), 0600))
	normalInput, err := json.Marshal(gin.H{"internal_id": "N1", "read1_path": r1, "read2_path": r2})
	must(err)
	call("POST", "/data/local-import", string(normalInput), 201)
	var live cm.DataAsset
	must(db.First(&live, "uuid = ?", job.Files[0].ID).Error)
	if live.ExpiresAt == nil || !live.ExpiresAt.After(time.Now().AddDate(0, 0, 29)) {
		t.Fatal("upload retention not applied")
	}
	past := time.Now().Add(-time.Hour)
	var paths []string
	for i := 0; i < 2; i++ {
		id := uuid.NewString()
		asset := cm.DataAsset{UUID: id, Provider: cm.UploadProviderLocal, Source: cm.DataAssetSourceLocalImport, Status: cm.FileStatusCompleted, FileName: "fixture.bed", StorageKey: id + ".bed", FileSize: 7, ReadType: "bed", ExpiresAt: &past}
		must(db.Create(&asset).Error)
		path := filepath.Join(cfg.Storage.LocalDir, asset.StorageKey)
		must(os.WriteFile(path, []byte("fixture"), 0600))
		paths = append(paths, path)
		if i == 1 {
			must(db.Create(&cm.TaskDataAsset{AssetID: asset.ID, TaskUUID: uuid.NewString(), InputRole: "bed"}).Error)
		}
		call("GET", "/data/assets/"+id+"/download", "", 404)
	}
	cleanups, err := plugin.StartWorkers(t.Context(), deps)
	must(err)
	for _, cleanup := range cleanups {
		defer cleanup()
	}
	waitForRun := func(id string) cm.Task {
		t.Helper()
		var result cm.Task
		deadline := time.Now().Add(22 * time.Second)
		for time.Now().Before(deadline) {
			result = cm.Task{}
			must(db.Where("uuid = ?", id).First(&result).Error)
			if result.Status == cm.TaskStatusPendingInterpretation || result.Status == cm.TaskStatusFailed || result.ResultImportStatus == cm.ResultImportStatusFailed {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		return result
	}
	result := waitForRun(task.ID)
	if result.Status != cm.TaskStatusPendingInterpretation || result.ResultImportStatus != cm.ResultImportStatusSuccess || result.ExecutionPhase != "terminal" {
		t.Fatalf("execution %s %s %s %s %s", result.Status, result.ExecutionPhase, result.ResultImportStatus, result.Error, result.ResultImportError)
	}
	call("GET", url+"/results/context", "", 200)
	call("GET", url+"/sample", "", 200)
	call("GET", url+"/progress", "", 200)
	call("GET", url+"/logs", "", 200)
	var ds int64
	must(db.Model(&model.ResultDataset{}).Where("task_uuid = ? AND execution_attempt_id = ?", task.ID, task.Attempt).Count(&ds).Error)
	if ds < 1 {
		t.Fatal("missing imported dataset")
	}
	call("DELETE", "/data/assets/"+job.Files[0].ID, "", 409)
	if _, err := os.Stat(paths[0]); !os.IsNotExist(err) {
		t.Fatal("expired upload not cleaned")
	}
	for _, path := range []string{paths[1], r1, r2} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal("referenced asset or external original removed")
		}
	}
	failed := waitForRun(pairID)
	if failed.Status != cm.TaskStatusCompleted || failed.ResultImportStatus != cm.ResultImportStatusFailed {
		t.Fatalf("expected import failure, got %s/%s %s", failed.Status, failed.ResultImportStatus, failed.Error)
	}
	manifest := `{"prefix":"` + pairID + `","normal":"` + pairID + `.normal","pipeline":"Cancer_Pair","status":"Success","snv_vcf":"result.vcf"}`
	must(os.WriteFile(filepath.Join(failed.OutputDir, "summary.json"), []byte(manifest), 0600))
	call("POST", "/tasks/"+pairID+"/results/import/retry", "{}", 200)
	retried := waitForRun(pairID)
	if retried.Status != cm.TaskStatusPendingInterpretation || retried.ExecutionAttemptID != failed.ExecutionAttemptID || retried.ResultImportAttempts != 2 {
		t.Fatalf("retry %s %s %s", retried.Status, retried.Error, retried.ResultImportError)
	}
	var count int64
	must(db.Model(&cm.TaskDataAsset{}).Where("task_uuid = ?", pairID).Count(&count).Error)
	if count != 5 {
		t.Fatalf("paired task bound %d inputs, expected 4 reads and a BED", count)
	}
	call("GET", "/tasks/"+pairID+"/results/context", "", 200)
}
