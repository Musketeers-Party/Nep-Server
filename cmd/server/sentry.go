package main

import (
	"fmt"
	"net/http"

	"github.com/getsentry/sentry-go"
	sentrygin "github.com/getsentry/sentry-go/gin"
	"github.com/gin-gonic/gin"

	"nep-server/internal/config"
	"nep-server/internal/utils"
	"nep-server/pkg/core"
)

func sentryOptions(cfg config.Config) sentry.ClientOptions {
	env := cfg.SentryEnvironment
	if env == "" {
		env = "development"
	}
	rate := 0.1
	if env == "development" {
		rate = 1
	}
	// Requests may contain credentials, GPS coordinates and private messages.
	stripRequest := func(event *sentry.Event, _ *sentry.EventHint) *sentry.Event {
		event.Request = nil
		return event
	}
	return sentry.ClientOptions{
		Dsn: cfg.SentryDSN, Environment: env, EnableTracing: true, TracesSampleRate: rate,
		BeforeSend: stripRequest, BeforeSendTransaction: stripRequest,
	}
}

func registerRecovery(engine *gin.Engine, handler core.BaseHandler, enabled bool) {
	if enabled {
		trace := sentrygin.New(sentrygin.Options{Repanic: true})
		engine.Use(func(c *gin.Context) {
			// Without a route template the SDK would use the raw URL.
			if c.FullPath() != "" {
				trace(c)
			}
		})
	}
	engine.Use(gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, recovered any) {
		if hub := sentrygin.GetHubFromContext(c); hub != nil {
			hub.Scope().SetTag("route", c.FullPath())
			hub.Recover(fmt.Errorf("handler panic (%T)", recovered))
		}
		handler.RespondError(c, &core.Problem{
			Status: http.StatusInternalServerError, Code: utils.InternalError, Message: "Internal server error",
		})
		c.Abort()
	}))
	if enabled {
		engine.Use(func(c *gin.Context) {
			// Panic recovery unwinds this handler, so only ordinary 5xx responses reach it.
			c.Next()
			status := c.Writer.Status()
			if status < 500 {
				return
			}
			if hub := sentrygin.GetHubFromContext(c); hub != nil {
				hub.CaptureException(fmt.Errorf("HTTP %d: %s %s", status, c.Request.Method, c.FullPath()))
			}
		})
	}
}
