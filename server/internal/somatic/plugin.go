package somatic

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	octapp "github.com/SchemaBio/Octopus/pkg/app"
	octconfig "github.com/SchemaBio/Octopus/pkg/config"
	"github.com/SchemaBio/Octopus/pkg/coremodel"
	octdb "github.com/SchemaBio/Octopus/pkg/database"
	"github.com/SchemaBio/Octopus/pkg/middleware"
	octengine "github.com/SchemaBio/Octopus/pkg/resultengine"
	octtask "github.com/SchemaBio/Octopus/pkg/taskengine"
	"github.com/SchemaBio/ZhiJi/server/internal/config"
	"github.com/SchemaBio/ZhiJi/server/internal/handler"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/SchemaBio/ZhiJi/server/internal/service"
	"github.com/SchemaBio/ZhiJi/server/internal/workflow"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Plugin registers the ZhiJi somatic oncology backend onto the Octopus kernel.
type Plugin struct {
	octapp.BasePlugin
	runtimeOnce sync.Once
	runtime     *service.Runtime
}

// The action endpoints wake the same worker that claims queued tasks.
func (p *Plugin) localRuntime(deps *octapp.CoreDeps) *service.Runtime {
	p.runtimeOnce.Do(func() { p.runtime = service.NewRuntime(deps) })
	return p.runtime
}

// NewPlugin constructs the ZhiJi somatic plugin.
func NewPlugin() *Plugin {
	return &Plugin{}
}

func (*Plugin) Name() string    { return config.DefaultServiceName }
func (*Plugin) Product() string { return model.SomaticProduct }

func (*Plugin) ConfigDefaults() octconfig.Defaults {
	return config.SomaticDefaults()
}

func (*Plugin) Permissions() []string {
	return append([]string{}, model.BusinessPermissions...)
}

func (*Plugin) Models() []interface{} {
	return model.SomaticModels()
}

func (*Plugin) ResultProfile() octengine.DomainProfile {
	return NewResultProfile()
}

func (*Plugin) TaskHooks(_ *octapp.CoreDeps) octtask.DomainHooks {
	return TaskHooks{BaseHooks: octtask.BaseHooks{ProductName: model.SomaticProduct}}
}

// RegisterCLICommands registers maintenance and local import commands (`zhiji-server import-somatic`, `zhiji-server preview`).
func (p *Plugin) RegisterCLICommands(cli *octapp.CLIRegistry) {
	cli.Register("preview", runPreviewCommand)
	cli.Register("import-somatic", func(args []string) error {
		fs := flag.NewFlagSet("import-somatic", flag.ContinueOnError)
		taskUUID := fs.String("task", "", "Target task UUID (auto-generated if omitted with --no-db or --create-task)")
		summaryPath := fs.String("summary", "", "Path to schema-somatic summary.json")
		outDir := fs.String("out-dir", "", "Directory to store generated Parquet and JSON artifacts")
		gencodeBed := fs.String("gencode-bed", "", "Optional Gencode.<assembly>.cnvkit.target.bed fallback")
		assembly := fs.String("assembly", "", "Reference assembly override (hg19 or hg38)")
		noDB := fs.Bool("no-db", false, "Skip database persistence (only write Parquet/JSON files)")
		createTask := fs.Bool("create-task", false, "Create task record in DB if it does not yet exist")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if strings.TrimSpace(*summaryPath) == "" {
			return fmt.Errorf("--summary is required")
		}
		if strings.TrimSpace(*taskUUID) == "" {
			*taskUUID = uuid.NewString()
		}

		var gormDB *gorm.DB
		if !*noDB {
			cfg := config.Load()
			db, err := octdb.Open(cfg.Database, cfg.Server.Mode)
			if err != nil {
				return fmt.Errorf("connect database: %w", err)
			}
			gormDB = db
			mig := &octdb.Migrator{Models: append(coremodel.CoreModels(), p.Models()...)}
			if err := mig.Run(gormDB); err != nil {
				return fmt.Errorf("auto-migrate: %w", err)
			}
			if *createTask {
				var existing coremodel.Task
				if err := gormDB.Where("id = ? OR uuid = ?", *taskUUID, *taskUUID).First(&existing).Error; err != nil {
					tRec := coremodel.Task{
						ID:                 *taskUUID,
						UUID:               *taskUUID,
						Name:               "Imported Somatic Task " + (*taskUUID)[:8],
						Template:           "tumor_paired",
						Pipeline:           "builtin-tumor-paired-hg19",
						PipelineVersion:    "v0.0.1",
						Executor:           coremodel.ExecutorLocal,
						InputJSON:          "{}",
						Status:             coremodel.TaskStatusPendingInterpretation,
						ExecutionAttemptID: *taskUUID,
						Product:            model.SomaticProduct,
					}
					if err := gormDB.Create(&tRec).Error; err != nil {
						return fmt.Errorf("create task: %w", err)
					}
				}
			}
		}

		rep, err := service.ImportSomaticSummary(context.Background(), gormDB, service.ImportOptions{
			TaskUUID:       *taskUUID,
			SummaryPath:    *summaryPath,
			OutputDir:      *outDir,
			GencodeBedPath: *gencodeBed,
			Assembly:       *assembly,
			AttemptID:      *taskUUID,
		})
		if err != nil {
			return err
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	})
}

// StartWorkers enables execution only for self-hosted installations.
func (p *Plugin) StartWorkers(ctx context.Context, deps *octapp.CoreDeps) ([]func(), error) {
	if deps.DB == nil || deps.Config.IsSaaS() {
		return nil, nil
	}
	stopRetention, err := handler.StartRetention(ctx, deps)
	if err != nil {
		return nil, err
	}
	return []func(){p.localRuntime(deps).Start(ctx), stopRetention}, nil
}

// RegisterRoutes mounts ZhiJi's clean somatic API routes onto /api/v1 using
// explicit Octopus CoreDeps (zero hidden global DB state).
func (p *Plugin) RegisterRoutes(_ *gin.Engine, v1 *gin.RouterGroup, deps *octapp.CoreDeps) error {
	authMW := deps.AuthMiddleware
	if authMW == nil {
		authMW = middleware.JWTAuth(deps.Config, middleware.AuthOptions{Users: deps.Users})
	}

	// Domain status probe
	v1.GET("/somatic/status", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"service":   config.DefaultServiceName,
			"product":   deps.Config.Product,
			"workflows": len(workflow.List()),
		})
	})

	// Public auth routes
	authHandler := handler.NewAuthHandler(deps)
	authPublic := v1.Group("/auth")
	authPublic.Use(middleware.IPRateLimit(60, time.Minute))
	{
		authPublic.POST("/login", authHandler.Login)
		authPublic.POST("/register", authHandler.Register)
		authPublic.POST("/refresh", authHandler.Refresh)
		authPublic.POST("/logout", authHandler.Logout)
	}

	// Protected auth routes
	authProtected := v1.Group("/auth")
	authProtected.Use(authMW)
	{
		authProtected.GET("/me", authHandler.Me)
		authProtected.PUT("/me", authHandler.UpdateMe)
		authProtected.POST("/password", authHandler.ChangePassword)
	}

	// Admin user management
	userHandler := handler.NewUserHandler(deps)
	usersGroup := v1.Group("/users")
	usersGroup.Use(authMW, middleware.RequireAdmin())
	{
		usersGroup.GET("", userHandler.List)
		usersGroup.GET("/pending", userHandler.ListPending)
		usersGroup.GET("/:id", userHandler.Get)
		usersGroup.POST("", userHandler.Create)
		usersGroup.PUT("/:id", userHandler.Update)
		usersGroup.DELETE("/:id", userHandler.Delete)
		usersGroup.POST("/:id/approve", userHandler.Approve)
		usersGroup.POST("/:id/reject", userHandler.Reject)
	}

	// Somatic workflow templates and pipeline catalog
	tmplHandler := handler.NewTemplateHandler(deps)
	templates := v1.Group("/templates")
	templates.Use(authMW)
	{
		templates.GET("", tmplHandler.ListTemplates)
		templates.GET("/:name", tmplHandler.GetTemplate)
	}
	pipelines := v1.Group("/pipelines")
	pipelines.Use(authMW)
	{
		pipelines.GET("", tmplHandler.ListPipelines)
		pipelines.GET("/:id", tmplHandler.GetPipeline)
		if !deps.Config.IsSaaS() {
			pipelines.POST("", tmplHandler.SavePreset)
			pipelines.PUT("/:id", tmplHandler.SavePreset)
			pipelines.DELETE("/:id", tmplHandler.DeletePreset)
			v1.GET("/cnv-baselines", authMW, tmplHandler.ListBaselines)
			lists := v1.Group("/gene-lists", authMW)
			lists.GET("", tmplHandler.ListGeneLists)
			lists.GET("/:id", tmplHandler.GetGeneList)
			lists.POST("", tmplHandler.SaveGeneList)
			lists.PUT("/:id", tmplHandler.SaveGeneList)
			lists.DELETE("/:id", tmplHandler.DeleteGeneList)
		}
	}

	// Projects
	projectHandler := handler.NewProjectHandler(deps)
	projects := v1.Group("/projects")
	projects.Use(authMW)
	{
		projects.GET("", projectHandler.List)
		projects.GET("/:id", projectHandler.Get)
		projects.POST("", projectHandler.Create)
		projects.PUT("/:id", projectHandler.Update)
		projects.DELETE("/:id", projectHandler.Delete)
	}

	if !deps.Config.IsSaaS() {
		handler.RegisterDataRoutes(v1, deps, authMW)
	}

	// Somatic samples
	sampleHandler := handler.NewSampleHandler(deps)
	samples := v1.Group("/samples")
	samples.Use(authMW)
	{
		samples.GET("", sampleHandler.List)
		samples.GET("/:id", sampleHandler.Get)
		samples.POST("", sampleHandler.Create)
		samples.PUT("/:id", sampleHandler.Update)
		samples.DELETE("/:id", sampleHandler.Delete)
	}

	// Somatic tasks and interpretation results
	taskHandler := handler.NewTaskHandler(deps)
	resultHandler := handler.NewResultHandler(deps)
	if !deps.Config.IsSaaS() {
		resultHandler.RegisterReports(v1.Group("", authMW))
	}
	v1.GET("/dashboard/stats", authMW, taskHandler.Stats)
	v1.GET("/history/sync", authMW, resultHandler.History)
	v1.GET("/history/focuses/:focus", authMW, resultHandler.History)
	tasks := v1.Group("/tasks")
	tasks.Use(authMW)
	{
		tasks.GET("/stats", taskHandler.Stats)
		tasks.GET("/:id/logs", resultHandler.TaskLogs)
		tasks.GET("/:id/progress", resultHandler.TaskProgress)
		tasks.GET("", taskHandler.List)
		tasks.GET("/:id", taskHandler.Get)
		tasks.POST("", taskHandler.Create)
		if !deps.Config.IsSaaS() {
			tasks.POST("/estimate", taskHandler.Estimate)
			tasks.POST("/batch/preview", taskHandler.PreviewBatch)
			tasks.POST("/batch", taskHandler.CreateBatch)
			for _, action := range []string{"start", "stop", "retry"} {
				tasks.POST("/:id/"+action, taskHandler.Action(p.localRuntime(deps), action))
			}
			tasks.POST("/:id/results/import/retry", taskHandler.Action(p.localRuntime(deps), "import-retry"))
		}
		tasks.PUT("/:id", taskHandler.Update)
		tasks.PUT("/:id/interpretation-completion", taskHandler.SetInterpretationCompleted)
		tasks.DELETE("/:id", taskHandler.Delete)
		tasks.GET("/:id/sample", resultHandler.GetTaskSample)
		if !deps.Config.IsSaaS() {
			handler.RegisterDownloads(tasks, deps.Config.Task.ArchiveDir, resultHandler.LoadDownloads)
		}

		// Result interpretation routes
		results := tasks.Group("/:id/results")
		{
			results.POST("/import", resultHandler.ImportSummary)
			results.GET("/context", resultHandler.GetContext)
			results.GET("/qc", resultHandler.GetQC)
			results.GET("/oncology/:tab", resultHandler.GetOncologyTab)
			results.POST("/assessment", resultHandler.Assessment)

			// Parquet query & browser DuckDB-Wasm endpoints
			results.GET("/parquet/:table", resultHandler.GetBrowserDataset)
			results.POST("/parquet/:table/query", resultHandler.QueryParquet)
			results.GET("/tables/:table/browser", resultHandler.GetBrowserDataset)
			results.GET("/tables/:table/browser/file", resultHandler.GetBrowserFile)
			results.GET("/tables/:table/adjustments", resultHandler.GetBrowserAdjustments)
			results.POST("/tables/:table/query", resultHandler.QueryParquet)

			// Saved filter presets / views
			results.GET("/tables/:table/views", resultHandler.ListSavedViews)
			results.POST("/tables/:table/views", resultHandler.SaveView)
			results.PUT("/tables/:table/views", resultHandler.SaveView)
			results.DELETE("/tables/:table/views/:viewId", resultHandler.DeleteSavedView)

			// Row-level review overlays & audit history
			results.GET("/rows/:table/:rowId", resultHandler.GetRowAdjustment)
			results.PUT("/rows/:table/:rowId", resultHandler.SaveRowAdjustment)
			results.PUT("/rows/:table/:rowId/focus", resultHandler.SaveRowAdjustment)
			results.GET("/rows/:table/:rowId/history", resultHandler.GetRowHistory)

			// IGV alignment & variant tracks
			resultHandler.RegisterIGV(results)
		}
	}

	return nil
}
