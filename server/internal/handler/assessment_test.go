package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAssessmentProvider(t *testing.T) {
	t.Setenv("AI_ALLOW_PRIVATE_ENDPOINTS", "true")
	in := assessmentInput{Locale: "es-419", Table: "fusion", RowID: "private-row", AttemptID: "private-attempt", Facts: map[string]string{"splitReads": "0", "gene5": "example"}}
	if !in.valid() {
		t.Fatal("rejected fusion")
	}
	in.Facts["sampleId"] = "private"
	if in.valid() {
		t.Fatal("accepted sample ID")
	}
	delete(in.Facts, "sampleId")
	for _, valid := range []bool{true, false} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(raw), "español latinoamericano") || strings.Contains(string(raw), "private") || !strings.Contains(string(raw), "splitReads") || r.Header.Get("Authorization") != "Bearer test" {
				t.Error("unexpected provider input")
			}
			content := "{\"summary\":\"unsupported\"}"
			if valid {
				content = `{"summary":"review","evidence":["splitReads=0"],"limitations":["missing breakpoint"]}`
			}
			json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": content}}}})
		}))
		got, err := assess(context.Background(), server.URL, "test", "model", in)
		server.Close()
		if (err == nil) != valid || (valid && got.Summary != "review") {
			t.Fatalf("valid=%v got=%+v err=%v", valid, got, err)
		}
	}
}

func TestChemotherapyDraftLocale(t *testing.T) {
	in := assessmentInput{Table: "chemotherapy", RowID: "row", Facts: map[string]string{"gene": "DPYD"}}
	legacy := in.draftID("task")
	in.Locale = "zh-CN"
	in.Generate = true
	if in.draftID("task") != legacy {
		t.Fatal("existing draft lost")
	}
	seen := map[string]bool{legacy: true}
	for _, locale := range []string{"en", "zh-Hant", "es-419"} {
		in.Locale = locale
		id := in.draftID("task")
		if !in.valid() || seen[id] {
			t.Fatalf("unexpected draft key for %s", locale)
		}
		seen[id] = true
	}
	in.Locale = "unsupported"
	if in.valid() {
		t.Fatal("unrecognized language accepted")
	}
}
