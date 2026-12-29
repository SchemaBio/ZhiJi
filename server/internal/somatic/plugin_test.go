package somatic

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	octapp "github.com/SchemaBio/Octopus/pkg/app"
	"github.com/SchemaBio/ZhiJi/server/internal/config"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
)

func TestPluginIdentityAndDefaults(t *testing.T) {
	plugin := NewPlugin()
	if got := plugin.Name(); got != "zhiji" {
		t.Fatalf("expected plugin name zhiji, got %q", got)
	}
	if got := plugin.Product(); got != "somatic" {
		t.Fatalf("expected product somatic, got %q", got)
	}
	defaults := plugin.ConfigDefaults()
	if defaults.Product != "somatic" || defaults.JWTIssuer != "zhiji" || defaults.TemplateDir != config.DefaultTemplateDir {
		t.Fatalf("unexpected defaults: %+v", defaults)
	}
	if len(plugin.Models()) != len(model.SomaticModels()) || len(plugin.Models()) < 6 {
		t.Fatalf("expected >=6 somatic models, got %d", len(plugin.Models()))
	}
	if len(plugin.Permissions()) != len(model.BusinessPermissions) {
		t.Fatalf("expected %d permissions, got %d", len(model.BusinessPermissions), len(plugin.Permissions()))
	}
}

func TestSomaticProfileAndTaskHooks(t *testing.T) {
	profile := NewResultProfile()
	for _, table := range []string{"snv-indel", "cnv-gene", "cnv-exon", "cnv-chrom", "fusion", "chemotherapy", "hotspot", "biomarkers", "neoantigen", "germline", "qc"} {
		if err := profile.ValidateTable(table); err != nil {
			t.Fatalf("expected table %q to be allowed: %v", table, err)
		}
	}
	for _, numField := range []string{"TLOD", "tlod", "NLOD", "NALOD", "POPAF", "Z_Score", "CN_Exact", "Delta_Vs_Gene_Log2", "Uniq_Frag", "Mean_MAPQ", "Span_BP"} {
		if !profile.IsNumeric(numField) {
			t.Fatalf("expected field %q to be recognized as numeric", numField)
		}
	}
	for _, disallowed := range []string{"str", "mei", "roh", "upd", "mt"} {
		if err := profile.ValidateTable(disallowed); err == nil {
			t.Fatalf("expected germline-only table %q to be rejected", disallowed)
		}
	}

	hooks := TaskHooks{}
	if hooks.Product() != "somatic" {
		t.Fatalf("expected hook product somatic, got %q", hooks.Product())
	}
	for _, allowed := range []string{"tumor_paired", "tumor_single", "rna_fusion", "vcf2anno"} {
		if err := hooks.ValidateTemplate(allowed); err != nil {
			t.Fatalf("expected somatic template %q to pass: %v", allowed, err)
		}
	}
	for _, disallowed := range []string{"single", "trio", "baseline_fix"} {
		if err := hooks.ValidateTemplate(disallowed); err == nil {
			t.Fatalf("expected germline template %q to be rejected", disallowed)
		}
	}
}

func TestRouterEndpointsAndAuthGuards(t *testing.T) {
	plugin := NewPlugin()
	application := octapp.New(plugin)
	cfg := config.Load()
	deps, err := application.BuildDeps(t.Context(), cfg, nil)
	if err != nil {
		t.Fatalf("BuildDeps failed: %v", err)
	}
	router, err := application.BuildRouter(deps)
	if err != nil {
		t.Fatalf("BuildRouter failed: %v", err)
	}

	t.Run("health reports zhiji somatic", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		var body map[string]interface{}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode failed: %v", err)
		}
		if body["service"] != "zhiji" || body["product"] != "somatic" {
			t.Fatalf("unexpected health body: %v", body)
		}
	})

	t.Run("somatic status reports catalog size", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/somatic/status", nil)
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
	})

	for _, path := range []string{
		"/api/v1/auth/me",
		"/api/v1/users",
		"/api/v1/templates",
		"/api/v1/pipelines",
		"/api/v1/gene-lists",
		"/api/v1/cnv-baselines",
		"/api/v1/projects",
		"/api/v1/samples",
		"/api/v1/tasks",
		"/api/v1/tasks/demo/results/context",
		"/api/v1/tasks/demo/results/parquet/snv-indel",
		"/api/v1/tasks/demo/results/oncology/biomarkers",
		"/api/v1/tasks/demo/results/tables/snv-indel/views",
		"/api/v1/tasks/demo/results/igv",
		"/api/v1/tasks/demo/results/igv/snapshot",
		"/api/v1/tasks/demo/results/igv/reference/fasta",
		"/api/v1/tasks/demo/progress",
		"/api/v1/tasks/demo/logs",
		"/api/v1/tasks/demo/downloads",
		"/api/v1/tasks/stats",
		"/api/v1/dashboard/stats",
		"/api/v1/history/sync",
		"/api/v1/history/focuses/1",
	} {
		t.Run("requires auth on "+path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, path, nil)
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("expected 401 on %s, got %d", path, rec.Code)
			}
		})
	}
}
