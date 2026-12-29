package handler

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/gin-gonic/gin"
)

// ListBaselines inventories the local reference bundle. A present file does
// not imply a task has selected it or that its coverage has been calibrated.
func (h *TemplateHandler) ListBaselines(c *gin.Context) {
	root := strings.TrimSpace(h.deps.Config.Task.ReferenceDir)
	if root == "" || !filepath.IsAbs(root) {
		response.Error(c, 503, "reference directory unavailable")
		return
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		response.Error(c, 503, "reference directory unavailable")
		return
	}
	rows := make([]gin.H, 0, 2)
	for _, ref := range []struct{ genome, assembly string }{{"hg19", "GRCh37"}, {"hg38", "GRCh38"}} {
		dir := root
		if st, err := os.Stat(filepath.Join(root, ref.genome)); err == nil && st.IsDir() {
			dir = filepath.Join(root, ref.genome)
		}
		dir = filepath.Join(dir, "schema_bundle")
		cnn := ref.genome + "_reference.cnvkit.cnn"
		bed := "Gencode." + ref.assembly + ".cnvkit.target.bed"
		missing := []string{}
		for _, name := range []string{cnn, bed} {
			path := filepath.Join(dir, name)
			st, err := os.Stat(path)
			if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
				missing = append(missing, name)
				continue
			}
			file, err := os.Open(path)
			if err != nil {
				missing = append(missing, name)
			} else {
				_ = file.Close()
			}
		}
		status, progress := "completed", 100
		if len(missing) > 0 {
			status, progress = "failed", 0
		}
		rows = append(rows, gin.H{
			"id": "builtin-cnv-baseline-" + ref.genome, "name": cnn, "reference_genome": ref.assembly,
			"bed": gin.H{"id": "builtin-bed-" + ref.genome, "file_name": bed}, "read_pairs": []any{},
			"is_builtin": true, "status": status, "progress": progress, "missing_files": missing,
			"task_id": "", "input_bytes": 0, "credits_charged": 0, "credit_cost": 0, "created_at": "", "updated_at": "",
		})
	}
	response.Success(c, rows)
}
