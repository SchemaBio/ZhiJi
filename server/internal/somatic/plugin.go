package somatic

import (
	"net/http"
	"time"

	octapp "github.com/SchemaBio/Octopus/pkg/app"
	octconfig "github.com/SchemaBio/Octopus/pkg/config"
	"github.com/SchemaBio/Octopus/pkg/middleware"
	octengine "github.com/SchemaBio/Octopus/pkg/resultengine"
	octtask "github.com/SchemaBio/Octopus/pkg/taskengine"
	"github.com/SchemaBio/ZhiJi/server/internal/config"
	"github.com/SchemaBio/ZhiJi/server/internal/handler"
	"github.com/SchemaBio/ZhiJi/server/internal/model"
	"github.com/SchemaBio/ZhiJi/server/internal/workflow"
	"github.com/gin-gonic/gin"
)

// Plugin registers the ZhiJi somatic oncology backend onto the Octopus kernel.
type Plugin struct {
	octapp.BasePlugin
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

// RegisterRoutes mounts ZhiJi's clean somatic API routes onto /api/v1 using
// explicit Octopus CoreDeps (zero hidden global DB state).
func (*Plugin) RegisterRoutes(_ *gin.Engine, v1 *gin.RouterGroup, deps *octapp.CoreDeps) error {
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

	// Somatic tasks
	taskHandler := handler.NewTaskHandler(deps)
	tasks := v1.Group("/tasks")
	tasks.Use(authMW)
	{
		tasks.GET("", taskHandler.List)
		tasks.GET("/:id", taskHandler.Get)
		tasks.POST("", taskHandler.Create)
		tasks.PUT("/:id", taskHandler.Update)
		tasks.DELETE("/:id", taskHandler.Delete)
	}

	return nil
}
