package service

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSingleCNVReference(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "task")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for input, want := range map[string]string{
		`{"TumorOnlyCancer.prefix":"task"}`:                                           "flat",
		`{"TumorOnlyCancer.prefix":"A"}`:                                              "flat",
		`{"TumorOnlyCancer.prefix":"A","TumorOnlyCancer.cnvkit_reference":"ref.cnn"}`: "external",
		`{"TumorOnlyCancer.prefix":"B"}`:                                              "unknown",
		`{}`:                                                                          "unknown",
	} {
		if err := os.WriteFile(filepath.Join(dir, "inputs.json"), []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		if got := SingleCNVReference(root, "task", "A"); got != want {
			t.Errorf("%s: got %s want %s", input, got, want)
		}
	}
}
