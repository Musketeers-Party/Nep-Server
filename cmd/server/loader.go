package main

import (
	"context"
	"net/http"
	"strings"
	"time"

	_ "nep-server/docs"
	"nep-server/internal/admin"
	"nep-server/internal/app"
	"nep-server/internal/auth"
	"nep-server/internal/database"
	"nep-server/internal/gems"
	"nep-server/internal/passes"
	"nep-server/internal/rbac"
	"nep-server/internal/telemetry"
	"nep-server/internal/users"
	"nep-server/internal/utils"
	"nep-server/pkg/core"
	"nep-server/pkg/module"

	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

func endpointLoad(ctx context.Context, container *app.Container) (*gin.Engine, error) {
	identity := auth.NewModule(container)
	policy, err := rbac.Load()
	if err != nil {
		return nil, err
	}
	engine := gin.New()
	engine.RedirectTrailingSlash = false
	if err := engine.SetTrustedProxies(nil); err != nil {
		return nil, err
	}
	handler := core.NewBaseHandler(container.Logger)
	operator := admin.NewModule(container)
	collector := telemetry.NewModule(container)
	engine.Use(func(c *gin.Context) {
		started := time.Now()
		ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
		if c.FullPath() == "" || strings.HasPrefix(c.FullPath(), "/v1/admin/") {
			c.Header("Cache-Control", "no-store")
		}
		c.Next()
		collector.Record(c.Writer.Status())
		container.Logger.Info("request", "method", c.Request.Method, "route", c.FullPath(),
			"status", c.Writer.Status(), "duration_ms", time.Since(started).Milliseconds())
	})
	engine.Use(gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, _ any) {
		handler.RespondError(
			c,
			&core.Problem{Status: 500, Code: utils.InternalError, Message: "Internal server error"},
		)
		c.Abort()
	}))
	engine.Use(identity.Authorize(policy))
	engine.NoRoute(func(c *gin.Context) {
		c.AbortWithStatus(http.StatusNotFound)
	})
	engine.GET("/docs/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
	engine.GET("/healthz", readiness(container, handler))
	operator.RegisterConsole(engine, container.Config)
	if container.Config.GrafanaURL != "" {
		identity.RegisterGrafanaSessions(engine)
	}
	module.New(users.NewModule(container), gems.NewModule(container), passes.NewModule(container), collector, operator).
		RegisterAt(engine.Group("/v1"))
	if container.Config.InfluxURL != "" {
		go collector.Monitor(ctx)
	}
	return engine, nil
}

// readiness checks the database connection.
// @Summary Check readiness
// @Tags Health
// @Produce json
// @Success 200 {object} core.APIResponse{data=object{status=string}}
// @Failure 503 {object} core.APIResponse
// @Router /healthz [get]
func readiness(container *app.Container, handler core.BaseHandler) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := database.Ready(c.Request.Context(), container.DB); err != nil {
			handler.RespondError(
				c,
				&core.Problem{
					Status:  503,
					Code:    utils.ServiceUnavailable,
					Message: "Database is not ready",
				},
			)
			return
		}
		handler.JSON(c, http.StatusOK, utils.Success, "Database ready", gin.H{"status": "ok"})
	}
}
