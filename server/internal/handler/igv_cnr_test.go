package handler

import (
	"os"
	"path/filepath"
	"testing"
)

func TestArchivedCNR(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "task")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sample.cnvkit.cnr"), []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{"taskUuid": "task", "tracks": []any{}}
	addArchivedCNR(payload, root, "other", "sample")
	if len(payload["tracks"].([]any)) != 0 {
		t.Fatal("mismatched task")
	}
	addArchivedCNR(payload, root, "task", "sample")
	addArchivedCNR(payload, root, "task", "sample")
	tracks := payload["tracks"].([]any)
	if len(tracks) != 1 || tracks[0].(map[string]any)["format"] != "cnr" {
		t.Fatalf("unexpected tracks: %v", tracks)
	}
}
