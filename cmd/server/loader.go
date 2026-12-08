package main

import (
	"context"
	"net/http"
	"time"

	_ "nep-server/docs"
	"nep-server/internal/app"
	"nep-server/internal/auth"
	"nep-server/internal/database"
	"nep-server/internal/gems"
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

func endpointLoad(container *app.Container) (*gin.Engine, error) {
	identity, err := auth.NewModule(container)
	if err != nil {
		return nil, err
	}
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
	engine.Use(func(c *gin.Context) {
		started := time.Now()
		ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
		c.Next()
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
	engine.HandleMethodNotAllowed = true
	engine.NoRoute(func(c *gin.Context) {
		handler.RespondError(
			c,
			&core.Problem{Status: 404, Code: utils.NotFound, Message: "Route not found"},
		)
	})
	engine.NoMethod(func(c *gin.Context) {
		handler.RespondError(
			c,
			&core.Problem{Status: 405, Code: utils.MethodNotAllowed, Message: "Method not allowed"},
		)
	})
	engine.GET("/docs/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
	engine.GET("/healthz", readiness(container, handler))
	module.New(identity, users.NewModule(container), gems.NewModule(container), telemetry.NewModule(container)).
		RegisterAt(engine.Group("/v1"))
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
