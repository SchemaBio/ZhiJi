package somatic

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SchemaBio/Octopus/pkg/resultengine"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/parquet-go/parquet-go"
)

func TestPreviewWorkbench(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "snv.parquet")
	type testRow struct {
		Chromosome string
		Position   int64
		Ref        string
		Alt        string
		Gene       string
	}
	if err := parquet.WriteFile(path, []testRow{{"chr1", 100, "A", "T", "Example"}}); err != nil {
		t.Fatal(err)
	}
	ds := model.ResultDataset{ID: "dataset", DataVersion: "v1", RowCount: 1, ObjectSHA256: "hash", FilePath: path, ExecutionAttemptID: "test", TaskUUID: "test"}
	store := &previewStore{
		tasks: map[string]*previewTaskBundle{"test": {Task: map[string]interface{}{"attempt_id": "test"}, Datasets: map[string]model.ResultDataset{"snv-indel": ds}, Artifacts: map[string]map[string]interface{}{"context": {"version": "v1", "reference": map[string]interface{}{"declaredId": "hg38"}}}}},
		adjs:  map[string]map[string]*previewRowAdj{}, revs: map[string]uint64{}, views: map[string][]*previewSavedView{},
	}
	r := previewRouter(store, dir, "http://localhost:3002", time.Now().String())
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
	task := "/tasks/test"
	completion := task + "/interpretation-completion"
	view := task + "/results/tables/snv-indel/views"
	focus := task + "/results/rows/snv-indel/" + resultengine.RowID("dataset", "hash", 0) + "/focus"
	edit := `{"attemptId":"test","datasetVersion":"v1","rowOrdinal":0,"adjustments":{"focused":true}}`
	call("PUT", completion, `{"attemptId":"old","completed":true}`, 409)
	call("PUT", completion, `{"attemptId":"test","completed":true}`, 200)
	call("PUT", focus, edit, 409)
	call("PUT", view, `{"name":"example","expectedVersion":0,"state":{}}`, 200)
	call("POST", view, `{"name":"example","expectedVersion":0,"state":{}}`, 409)
	call("POST", view, `{"name":"example","expectedVersion":1,"state":{}}`, 200)
	call("PUT", completion, `{"attemptId":"test","completed":false}`, 200)
	call("PUT", focus, edit, 200)
	call("PUT", focus, edit, 409)
	syncURL := "/history/sync?table=snv-indel"
	body := call("GET", syncURL, "", 200)
	var result struct {
		Data struct {
			Cursor string
			Rows   []struct{ Fields map[string]string }
		}
	}
	if json.Unmarshal([]byte(body), &result) != nil || len(result.Data.Rows) != 1 || result.Data.Rows[0].Fields["gene"] != "Example" {
		t.Fatal(body)
	}
	call("GET", "/history/focuses/1", "", 200)
	cursor := syncURL + "&cursor=" + result.Data.Cursor
	if !strings.Contains(call("GET", cursor, "", 200), `"rows":[]`) {
		t.Fatal("duplicate history page")
	}
	call("PUT", focus, `{"expectedVersion":1,"attemptId":"test","datasetVersion":"v1","adjustments":{"focused":false}}`, 200)
	call("GET", cursor, "", 410)
	if !strings.Contains(call("GET", syncURL, "", 200), `"focused":false`) {
		t.Fatal("withdrawal missing")
	}
	call("POST", task+"/downloads/prepare", "", 200) // internal Parquet files are not exported
}
