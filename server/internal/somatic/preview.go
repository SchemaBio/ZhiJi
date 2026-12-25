package somatic

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/SchemaBio/Octopus/pkg/response"
	"github.com/SchemaBio/Octopus/pkg/resultengine"
	"github.com/SchemaBio/ZhiJi/server/internal/config"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/SchemaBio/ZhiJi/server/internal/service"
	"github.com/SchemaBio/ZhiJi/server/internal/workflow"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const (
	PreviewPairTaskID      = "20241100-0000-4000-8000-000000000001"
	PreviewTumorOnlyTaskID = "20241100-0000-4000-8000-000000000002"
	PreviewTumorSampleID   = "20241100-0000-4000-8000-000000000101"
	PreviewNormalSampleID  = "20241100-0000-4000-8000-000000000102"
)

type previewTaskBundle struct {
	Task      map[string]interface{}
	Sample    map[string]interface{}
	OutDir    string
	Datasets  map[string]model.ResultDataset
	Artifacts map[string]map[string]interface{}
}

type previewRowAdj struct {
	RowID       string
	Version     uint64
	Revision    uint64
	Adjustments map[string]interface{}
	History     []map[string]interface{}
}

type previewSavedView struct {
	ID        string    `json:"id"`
	TaskUUID  string    `json:"taskUuid"`
	Table     string    `json:"table"`
	Name      string    `json:"name"`
	Scope     string    `json:"scope"`
	Version   uint64    `json:"version"`
	StateJSON string    `json:"stateJson"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type previewStore struct {
	mu       sync.RWMutex
	tasks    map[string]*previewTaskBundle
	order    []string
	samples  []map[string]interface{}
	adjs     map[string]map[string]*previewRowAdj // key: task/table -> rowId -> adj
	revs     map[string]uint64                    // key: task/table -> max revision
	views    map[string][]*previewSavedView       // key: task/table -> views
	geneList []map[string]interface{}
}

func runPreviewCommand(args []string) error {
	fs := flag.NewFlagSet("preview", flag.ContinueOnError)
	port := fs.String("port", "8082", "HTTP listen port")
	pairSummary := fs.String("pair-summary", "", "Path to PairCancer summary.json")
	tumorOnlySummary := fs.String("tumor-only-summary", "", "Path to TumorOnlyCancer summary.json")
	gencodeBed := fs.String("gencode-bed", "", "Optional Gencode.<assembly>.cnvkit.target.bed")
	dataDir := fs.String("data-dir", filepath.Join(os.TempDir(), "zhiji-preview"), "Directory for imported preview Parquet/JSON artifacts")
	corsOrigin := fs.String("cors-origin", "http://localhost:3002", "Allowed frontend origin")
	if err := fs.Parse(args); err != nil {
		return err
	}

	now := time.Now().UTC().Format(time.RFC3339)
	store := &previewStore{
		tasks: make(map[string]*previewTaskBundle),
		adjs:  make(map[string]map[string]*previewRowAdj),
		revs:  make(map[string]uint64),
		views: make(map[string][]*previewSavedView),
		samples: []map[string]interface{}{
			{
				"id":                 PreviewTumorSampleID,
				"internal_id":        "202411",
				"gender":             "male",
				"sample_type":        "FFPE/肿瘤组织",
				"cancer_type":        "血液/实体瘤质评 (NCCL 2024)",
				"normal_sample_id":   PreviewNormalSampleID,
				"batch":              "NCCL-2024",
				"clinical_diagnosis": "NCCL 2024 肿瘤基因检测室间质评样本 (202411)",
				"created_at":         now,
				"updated_at":         now,
			},
			{
				"id":                 PreviewNormalSampleID,
				"internal_id":        "2024NC",
				"gender":             "male",
				"sample_type":        "外周血/对照",
				"cancer_type":        "配对正常对照",
				"batch":              "NCCL-2024",
				"clinical_diagnosis": "202411 配对正常对照样本 (2024NC)",
				"created_at":         now,
				"updated_at":         now,
			},
		},
		geneList: []map[string]interface{}{
			{
				"id":          "gl-oncology-core",
				"name":        "肿瘤核心驱动与血液靶向基因 (Demo)",
				"description": "常用实体瘤与血液肿瘤核心解读基因集",
				"genes":       []string{"TP53", "EGFR", "KRAS", "BRCA1", "BRCA2", "CDKN2A", "CDKN2B", "CEBPA", "IKZF1", "FLT3", "RUNX1", "RUNX1T1", "PAX5", "JAK2", "MSH2", "MSH6", "MLH1", "PMS2", "PTEN", "ATM", "CHEK2", "PALB2", "RARB", "SMC3", "SMAD2", "SMAD3"},
				"revision":    1,
				"created_at":  now,
				"updated_at":  now,
			},
		},
	}

	loadTask := func(taskID, name, template, pipeline, summaryPath string, paired bool) error {
		outDir := filepath.Join(*dataDir, taskID)
		// Reuse existing imported Parquet artifacts if context.json & datasets.json already exist
		if _, err := os.Stat(filepath.Join(outDir, "datasets.json")); err != nil {
			fmt.Printf("[preview] Importing %s from %s ...\n", name, summaryPath)
			_, err := service.ImportSomaticSummary(context.Background(), nil, service.ImportOptions{
				TaskUUID:       taskID,
				SummaryPath:    summaryPath,
				OutputDir:      outDir,
				GencodeBedPath: *gencodeBed,
				Assembly:       "hg19",
				AttemptID:      taskID,
			})
			if err != nil {
				return err
			}
		} else {
			fmt.Printf("[preview] Reusing cached Parquet/JSON artifacts in %s\n", outDir)
		}

		type datasetSnapshot struct {
			ID                 string              `json:"id"`
			TaskUUID           string              `json:"task_uuid"`
			ExecutionAttemptID string              `json:"execution_attempt_id"`
			TableKey           string              `json:"table_name"`
			DataVersion        string              `json:"data_version"`
			FilePath           string              `json:"file_path"`
			ObjectSHA256       string              `json:"object_sha256"`
			RowCount           int64               `json:"row_count"`
			FilteredRowCount   int64               `json:"filtered_row_count"`
			Columns            []string            `json:"columns"`
			Aliases            map[string][]string `json:"aliases"`
		}
		var dsList []datasetSnapshot
		rawDS, err := os.ReadFile(filepath.Join(outDir, "datasets.json"))
		if err != nil {
			return fmt.Errorf("read datasets.json: %w", err)
		}
		if err := json.Unmarshal(rawDS, &dsList); err != nil {
			return err
		}
		dsMap := make(map[string]model.ResultDataset, len(dsList))
		for _, snap := range dsList {
			colsBytes, _ := json.Marshal(snap.Columns)
			aliasBytes, _ := json.Marshal(snap.Aliases)
			dsMap[snap.TableKey] = model.ResultDataset{
				ID:                 snap.ID,
				TaskUUID:           snap.TaskUUID,
				ExecutionAttemptID: snap.ExecutionAttemptID,
				TableKey:           snap.TableKey,
				DataVersion:        snap.DataVersion,
				FilePath:           filepath.Join(outDir, snap.TableKey+".parquet"),
				ObjectSHA256:       snap.ObjectSHA256,
				RowCount:           snap.RowCount,
				FilteredRowCount:   snap.FilteredRowCount,
				ColumnsJSON:        string(colsBytes),
				AliasesJSON:        string(aliasBytes),
			}
		}
		artMap := make(map[string]map[string]interface{})
		for _, kind := range []string{"context", "biomarkers", "chemotherapy", "hotspot", "germline", "igv"} {
			if raw, err := os.ReadFile(filepath.Join(outDir, kind+".json")); err == nil {
				var m map[string]interface{}
				if json.Unmarshal(raw, &m) == nil {
					artMap[kind] = m
				}
			}
		}

		taskObj := map[string]interface{}{
			"id":                   taskID,
			"uuid":                 taskID,
			"name":                 name,
			"sample_id":            PreviewTumorSampleID,
			"internal_id":          "202411",
			"pipeline":             pipeline,
			"pipeline_id":          pipeline,
			"pipeline_version":     "v0.0.1",
			"template":             template,
			"result_capabilities":  workflow.ResultCapabilities(template),
			"executor":             "local",
			"status":               "pending_interpretation",
			"result_import_status": "success",
			"attempt_id":           taskID,
			"execution_attempt_id": taskID,
			"progress":             100,
			"remark":               "本地预览模式：真实 schema-somatic 202411 黄金测试数据",
			"created_by":           "Demo Admin",
			"created_at":           now,
			"updated_at":           now,
			"finished_at":          now,
			"completed_at":         now,
		}
		if paired {
			taskObj["normal_sample_id"] = PreviewNormalSampleID
			taskObj["normal_sample_internal_id"] = "2024NC"
		}

		store.tasks[taskID] = &previewTaskBundle{
			Task:      taskObj,
			Sample:    store.samples[0],
			OutDir:    outDir,
			Datasets:  dsMap,
			Artifacts: artMap,
		}
		store.order = append(store.order, taskID)
		return nil
	}

	if strings.TrimSpace(*pairSummary) != "" {
		if err := loadTask(
			PreviewPairTaskID,
			"202411 vs 2024NC · 肿瘤配对质评 (NCCL 2024)",
			"tumor_paired",
			"builtin-tumor-paired-hg19",
			*pairSummary,
			true,
		); err != nil {
			return fmt.Errorf("load pair task: %w", err)
		}
	}
	if strings.TrimSpace(*tumorOnlySummary) != "" {
		if err := loadTask(
			PreviewTumorOnlyTaskID,
			"202411 · 肿瘤单样本分析 (Tumor-Only)",
			"tumor_single",
			"builtin-tumor-single-hg19",
			*tumorOnlySummary,
			false,
		); err != nil {
			return fmt.Errorf("load tumor-only task: %w", err)
		}
	}

	if len(store.order) == 0 {
		return fmt.Errorf("at least one of --pair-summary or --tumor-only-summary is required")
	}

	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())
	engine := resultengine.New(*dataDir, filepath.Join(*dataDir, "assessments"), filepath.Join(*dataDir, "tmp"), resultengine.WithProfile(NewResultProfile()))
	r.Use(func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin == "" {
			origin = *corsOrigin
		}
		c.Header("Access-Control-Allow-Origin", origin)
		c.Header("Access-Control-Allow-Credentials", "true")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization, X-CSRF-Token, X-Requested-With, Range")
		c.Header("Access-Control-Expose-Headers", "Content-Length, Content-Range, Accept-Ranges")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	})

	demoUser := gin.H{
		"id":              "1",
		"email":           "admin@zhiji.local",
		"name":            "知几演示管理员",
		"permissions":     model.BusinessPermissions,
		"system_role":     "PLATFORM_ADMIN",
		"org_id":          "org-demo",
		"is_active":       true,
		"approval_status": "approved",
		"created_at":      now,
		"updated_at":      now,
	}
	demoOrg := gin.H{
		"id":                   "org-demo",
		"name":                 "知几肿瘤解读中心 (本地预览)",
		"slug":                 "zhiji-preview",
		"max_concurrent_tasks": 8,
		"is_active":            true,
	}
	setDemoCookies := func(c *gin.Context) {
		c.SetSameSite(http.SameSiteLaxMode)
		c.SetCookie("access_token", "zhiji-preview-token", 86400*7, "/", "", false, false)
		c.SetCookie("csrf_token", "zhiji-preview-csrf", 86400*7, "/", "", false, false)
	}

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "service": config.DefaultServiceName, "product": model.SomaticProduct, "mode": "preview"})
	})

	v1 := r.Group("/api/v1")
	v1.GET("/somatic/status", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"service": config.DefaultServiceName, "product": model.SomaticProduct, "mode": "preview", "tasks": len(store.order)})
	})

	// Auth (auto-authenticated demo session for instant local preview)
	v1.POST("/auth/login", func(c *gin.Context) {
		setDemoCookies(c)
		response.Success(c, gin.H{"user": demoUser, "organization": demoOrg, "organizations": []gin.H{demoOrg}, "current_org": demoOrg})
	})
	v1.GET("/auth/me", func(c *gin.Context) {
		setDemoCookies(c)
		response.Success(c, demoUser)
	})
	v1.POST("/auth/refresh", func(c *gin.Context) {
		setDemoCookies(c)
		response.Success(c, gin.H{"user": demoUser})
	})
	v1.POST("/auth/logout", func(c *gin.Context) {
		response.Success(c, gin.H{"ok": true})
	})

	// Catalog, projects, samples, gene lists, announcements
	v1.GET("/templates", func(c *gin.Context) { response.Success(c, workflow.List()) })
	v1.GET("/pipelines", func(c *gin.Context) { response.Success(c, workflow.List()) })
	v1.GET("/projects", func(c *gin.Context) {
		response.SuccessList(c, []gin.H{{"id": "proj-nccl-2024", "name": "NCCL 2024 肿瘤室间质评", "description": "202411 配对及单样本测试数据", "created_at": now}}, 1, 1, 20)
	})
	v1.GET("/samples", func(c *gin.Context) {
		response.SuccessList(c, store.samples, int64(len(store.samples)), 1, 20)
	})
	v1.GET("/samples/:id", func(c *gin.Context) {
		id := c.Param("id")
		for _, s := range store.samples {
			if s["id"] == id || s["internal_id"] == id {
				response.Success(c, s)
				return
			}
		}
		response.ErrorNotFound(c, "sample not found")
	})
	v1.GET("/gene-lists", func(c *gin.Context) { response.Success(c, store.geneList) })
	v1.GET("/announcements/active", func(c *gin.Context) { response.Success(c, []interface{}{}) })
	v1.GET("/dashboard/stats", func(c *gin.Context) {
		response.Success(c, gin.H{
			"total_samples": len(store.samples),
			"total_tasks":   len(store.order),
			"running_tasks": 0,
			"completed":     len(store.order),
		})
	})

	// Tasks
	v1.GET("/tasks", func(c *gin.Context) {
		items := make([]map[string]interface{}, 0, len(store.order))
		for _, id := range store.order {
			items = append(items, store.tasks[id].Task)
		}
		response.SuccessList(c, items, int64(len(items)), 1, 20)
	})
	v1.GET("/tasks/stats", func(c *gin.Context) {
		response.Success(c, gin.H{"total": len(store.order), "pending_interpretation": len(store.order), "completed": 0, "running": 0, "failed": 0})
	})
	v1.GET("/tasks/:id", func(c *gin.Context) {
		b, ok := store.tasks[c.Param("id")]
		if !ok {
			response.ErrorNotFound(c, "task not found")
			return
		}
		response.Success(c, b.Task)
	})
	v1.GET("/tasks/:id/sample", func(c *gin.Context) {
		b, ok := store.tasks[c.Param("id")]
		if !ok {
			response.ErrorNotFound(c, "task not found")
			return
		}
		response.Success(c, b.Sample)
	})
	v1.GET("/tasks/:id/progress", func(c *gin.Context) {
		response.Success(c, gin.H{"percent": 100, "status": "pending_interpretation", "stages": []interface{}{}})
	})

	// Task Results
	res := v1.Group("/tasks/:id/results")
	{
		res.GET("/context", func(c *gin.Context) {
			b, ok := store.tasks[c.Param("id")]
			if !ok {
				response.ErrorNotFound(c, "task not found")
				return
			}
			raw, _ := json.Marshal(b.Artifacts["context"])
			var payload map[string]interface{}
			_ = json.Unmarshal(raw, &payload)

			// Merge live focused/reviewed counts
			store.mu.RLock()
			if typesMap, ok := payload["types"].(map[string]interface{}); ok {
				for tableKey, entryRaw := range typesMap {
					entry, ok := entryRaw.(map[string]interface{})
					if !ok {
						continue
					}
					var focused, reviewed int
					for _, adj := range store.adjs[c.Param("id")+"/"+tableKey] {
						if v, _ := adj.Adjustments["focused"].(bool); v {
							focused++
						}
						if v, _ := adj.Adjustments["reviewed"].(bool); v {
							reviewed++
						}
					}
					entry["focused"] = focused
					entry["reviewed"] = reviewed
				}
			}
			store.mu.RUnlock()

			c.Header("Cache-Control", "no-store")
			response.Success(c, payload)
		})

		res.GET("/oncology/:tab", func(c *gin.Context) {
			b, ok := store.tasks[c.Param("id")]
			if !ok {
				response.ErrorNotFound(c, "task not found")
				return
			}
			tab := c.Param("tab")
			if art, ok := b.Artifacts[tab]; ok {
				c.Header("Cache-Control", "no-store")
				response.Success(c, art)
				return
			}
			// Fallback to server-side Parquet read via Octopus resultengine
			ds, ok := b.Datasets[tab]
			if !ok {
				response.ErrorNotFound(c, "tab not found")
				return
			}
			qRes, err := engine.Query(c.Request.Context(), resultengine.Request{
				Table:      tab,
				FilePath:   ds.FilePath,
				DatasetID:  ds.ID,
				ObjectHash: ds.ObjectSHA256,
				RowCount:   ds.RowCount,
				Offset:     0,
				Limit:      200,
			})
			if err != nil {
				response.ErrorInternal(c, "parquet fallback failed: "+err.Error())
				return
			}
			rows := make([]map[string]interface{}, 0, len(qRes.Items))
			for _, item := range qRes.Items {
				rows = append(rows, formatPreviewParquetRow(tab, item))
			}
			c.Header("Cache-Control", "no-store")
			response.Success(c, gin.H{
				"rows":            rows,
				"total":           qRes.Total,
				"unfilteredTotal": qRes.RowCount,
				"attemptId":       ds.ExecutionAttemptID,
				"datasetVersion":  ds.DataVersion,
			})
		})

		browserHandler := func(c *gin.Context) {
			b, ok := store.tasks[c.Param("id")]
			if !ok {
				response.ErrorNotFound(c, "task not found")
				return
			}
			table := c.Param("table")
			ds, ok := b.Datasets[table]
			if !ok {
				response.ErrorNotFound(c, "parquet table not found")
				return
			}
			var cols []string
			_ = json.Unmarshal([]byte(ds.ColumnsJSON), &cols)
			if cols == nil {
				cols = []string{}
			}
			var aliases map[string][]string
			_ = json.Unmarshal([]byte(ds.AliasesJSON), &aliases)
			if aliases == nil {
				aliases = map[string][]string{}
			}
			fileURL := fmt.Sprintf("/v1/tasks/%s/results/tables/%s/browser/file?attemptId=%s&datasetVersion=%s",
				url.PathEscape(ds.TaskUUID), url.PathEscape(table), url.QueryEscape(ds.ExecutionAttemptID), url.QueryEscape(ds.DataVersion))
			c.Header("Cache-Control", "no-store")
			response.Success(c, gin.H{
				"transport": "api",
				"dataset": gin.H{
					"id":                         ds.ID,
					"executionAttemptId":         ds.ExecutionAttemptID,
					"dataVersion":                ds.DataVersion,
					"objectSha256":               ds.ObjectSHA256,
					"rows":                       ds.RowCount,
					"expectedRows":               ds.RowCount,
					"filteredRows":               ds.FilteredRowCount,
					"automaticAssessmentProfile": "somatic-none",
				},
				"url":       fileURL,
				"expiresAt": time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339),
				"columns":   cols,
				"aliases":   aliases,
			})
		}
		res.GET("/tables/:table/browser", browserHandler)
		res.GET("/parquet/:table", browserHandler)

		res.GET("/tables/:table/browser/file", func(c *gin.Context) {
			b, ok := store.tasks[c.Param("id")]
			if !ok {
				response.ErrorNotFound(c, "task not found")
				return
			}
			ds, ok := b.Datasets[c.Param("table")]
			if !ok {
				response.ErrorNotFound(c, "parquet table not found")
				return
			}
			c.Header("Cache-Control", "no-store")
			c.Header("Content-Type", "application/vnd.apache.parquet")
			c.File(ds.FilePath)
		})

		res.GET("/tables/:table/adjustments", func(c *gin.Context) {
			key := c.Param("id") + "/" + c.Param("table")
			store.mu.RLock()
			defer store.mu.RUnlock()
			items := make([]gin.H, 0)
			for _, adj := range store.adjs[key] {
				items = append(items, gin.H{
					"rowId":       adj.RowID,
					"version":     adj.Version,
					"adjustments": adj.Adjustments,
				})
			}
			c.Header("Cache-Control", "no-store")
			response.Success(c, gin.H{"revision": store.revs[key], "items": items})
		})

		saveRow := func(c *gin.Context) {
			key := c.Param("id") + "/" + c.Param("table")
			rowID := c.Param("rowId")
			var req struct {
				ExpectedVersion uint64                 `json:"expectedVersion"`
				Adjustments     map[string]interface{} `json:"adjustments"`
				Reason          string                 `json:"reason"`
			}
			if err := c.ShouldBindJSON(&req); err != nil || req.Adjustments == nil {
				response.ErrorBadRequest(c, "invalid adjustment")
				return
			}
			store.mu.Lock()
			defer store.mu.Unlock()
			if store.adjs[key] == nil {
				store.adjs[key] = make(map[string]*previewRowAdj)
			}
			cur := store.adjs[key][rowID]
			before := map[string]interface{}{}
			if cur == nil {
				cur = &previewRowAdj{RowID: rowID, Adjustments: map[string]interface{}{}}
				store.adjs[key][rowID] = cur
			} else {
				for k, v := range cur.Adjustments {
					before[k] = v
				}
			}
			for k, v := range req.Adjustments {
				cur.Adjustments[k] = v
			}
			cur.Version++
			store.revs[key]++
			cur.Revision = store.revs[key]
			after := map[string]interface{}{}
			for k, v := range cur.Adjustments {
				after[k] = v
			}
			cur.History = append([]map[string]interface{}{{
				"id":        uuid.NewString(),
				"before":    before,
				"after":     after,
				"reason":    req.Reason,
				"actor":     "admin@zhiji.local",
				"createdAt": time.Now().UTC().Format(time.RFC3339),
			}}, cur.History...)
			response.Success(c, gin.H{
				"adjustment": gin.H{
					"rowId":       rowID,
					"version":     cur.Version,
					"revision":    cur.Revision,
					"adjustments": after,
				},
			})
		}
		res.PUT("/rows/:table/:rowId", saveRow)
		res.PUT("/rows/:table/:rowId/focus", saveRow)
		res.GET("/rows/:table/:rowId/history", func(c *gin.Context) {
			key := c.Param("id") + "/" + c.Param("table")
			store.mu.RLock()
			defer store.mu.RUnlock()
			if cur := store.adjs[key][c.Param("rowId")]; cur != nil {
				response.Success(c, cur.History)
				return
			}
			response.Success(c, []interface{}{})
		})

		res.GET("/tables/:table/views", func(c *gin.Context) {
			key := c.Param("id") + "/" + c.Param("table")
			store.mu.RLock()
			defer store.mu.RUnlock()
			views := store.views[key]
			if views == nil {
				views = []*previewSavedView{}
			}
			response.Success(c, views)
		})
		res.POST("/tables/:table/views", func(c *gin.Context) {
			key := c.Param("id") + "/" + c.Param("table")
			var req struct {
				Name  string          `json:"name"`
				Scope string          `json:"scope"`
				State json.RawMessage `json:"state"`
			}
			if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Name) == "" {
				response.ErrorBadRequest(c, "invalid saved view")
				return
			}
			store.mu.Lock()
			defer store.mu.Unlock()
			for _, v := range store.views[key] {
				if v.Name == strings.TrimSpace(req.Name) {
					v.Version++
					v.StateJSON = string(req.State)
					v.UpdatedAt = time.Now().UTC()
					response.Success(c, v)
					return
				}
			}
			sv := &previewSavedView{
				ID:        uuid.NewString(),
				TaskUUID:  c.Param("id"),
				Table:     c.Param("table"),
				Name:      strings.TrimSpace(req.Name),
				Scope:     req.Scope,
				Version:   1,
				StateJSON: string(req.State),
				UpdatedAt: time.Now().UTC(),
			}
			store.views[key] = append(store.views[key], sv)
			response.Success(c, sv)
		})

		res.GET("/igv", func(c *gin.Context) {
			b, ok := store.tasks[c.Param("id")]
			if !ok {
				response.ErrorNotFound(c, "task not found")
				return
			}
			if igv, ok := b.Artifacts["igv"]; ok {
				response.Success(c, igv)
				return
			}
			response.Success(c, gin.H{"available": false, "tracks": []interface{}{}, "reference": gin.H{"available": false}})
		})
		res.GET("/igv/snapshot", func(c *gin.Context) {
			response.Success(c, gin.H{"available": false, "locus": c.Query("locus")})
		})
	}

	addr := ":" + strings.TrimPrefix(*port, ":")
	fmt.Printf("\n========================================\n")
	fmt.Printf("  ZhiJi Local Preview API Ready!\n")
	fmt.Printf("  API URL : http://localhost:%s/api/v1\n", strings.TrimPrefix(*port, ":"))
	fmt.Printf("  Pair    : http://localhost:3002/tasks/%s\n", PreviewPairTaskID)
	fmt.Printf("  Single  : http://localhost:3002/tasks/%s\n", PreviewTumorOnlyTaskID)
	fmt.Printf("========================================\n\n")
	return r.Run(addr)
}

func formatPreviewParquetRow(tab string, item map[string]interface{}) map[string]interface{} {
	rowID := fmt.Sprint(item["__row_id"])
	if tab == "cnv-gene" || tab == "cnv-exon" {
		return map[string]interface{}{
			"id": rowID,
			"values": map[string]interface{}{
				"gene":            item["Gene"],
				"event":           item["Raw_Call"],
				"scope":           item["Scope"],
				"exonRange":       item["Exon_Range"],
				"affectedExons":   fmt.Sprintf("%v/%v", item["Affected_Exons"], item["Total_Exons"]),
				"copies":          item["CN_Exact"],
				"logRatio":        item["Log2_Mean"],
				"deltaVsGeneLog2": item["Delta_Vs_Gene_Log2"],
				"zScore":          item["Z_Score"],
				"meanDepth":       item["Mean_Depth"],
				"qc":              item["Soft_Filter"],
			},
			"details": map[string]interface{}{
				"transcript": item["Transcript"],
				"cytoband":   item["Cytoband"],
				"position":   fmt.Sprintf("%v:%v-%v", item["Chromosome"], item["Start"], item["End"]),
				"expectedCn": item["Expected_CN"],
			},
		}
	}
	if tab == "cnv-chrom" {
		return map[string]interface{}{
			"id": rowID,
			"values": map[string]interface{}{
				"chromosome": item["Chromosome"],
				"event":      item["Event"],
				"interval":   fmt.Sprintf("%v–%v", item["Start"], item["End"]),
				"length":     item["Length"],
				"copies":     item["Copies"],
				"cnExact":    item["CN_Exact"],
				"logRatio":   item["Log2_Ratio"],
				"probes":     item["Probes"],
				"depth":      item["Depth"],
				"loh":        item["LOH_State"],
				"qc":         item["Soft_Filter"],
			},
		}
	}
	if tab == "fusion" {
		return map[string]interface{}{
			"id": rowID,
			"values": map[string]interface{}{
				"fusionName":   item["Fusion_Name"],
				"svClass":      item["SV_Class"],
				"eventType":    item["Event_Type"],
				"filter":       item["Filter"],
				"frame":        item["Reading_Frame"],
				"isReciprocal": item["Is_Reciprocal"],
				"af":           item["AF"],
				"uniqFrag":     item["Uniq_Frag"],
				"dp":           item["DP"],
				"srPeSc":       fmt.Sprintf("%v / %v / %v", item["SR"], item["PE"], item["SC"]),
				"meanMapq":     item["Mean_MAPQ"],
				"breakpoint5":  fmt.Sprintf("%v:%v", item["Chrom_A"], item["Pos_A"]),
				"breakpoint3":  fmt.Sprintf("%v:%v", item["Chrom_B"], item["Pos_B"]),
			},
			"details": map[string]interface{}{
				"gene5":       item["Gene_A"],
				"gene3":       item["Gene_B"],
				"exon5":       item["Exon_A"],
				"exon3":       item["Exon_B"],
				"transcript5": item["Transcript_A"],
				"transcript3": item["Transcript_B"],
				"ighRegion":   item["IGH_Region"],
			},
		}
	}
	return map[string]interface{}{"id": rowID, "values": item}
}
