package admin

import (
	"embed"
	"net/http"
	"net/url"
	"strings"

	"nep-server/internal/config"
	"nep-server/internal/utils"

	"github.com/gin-gonic/gin"
)

//go:embed console/*
var console embed.FS

func (m *Module) RegisterConsole(engine *gin.Engine, cfg config.Config) {
	connectSrc := "'self'"
	browserConfig := gin.H{}
	if cfg.GrafanaURL != "" {
		browserConfig["grafana"] = true
		m.registerGrafana(engine, cfg.GrafanaURL)
	}
	if cfg.SupabasePublishableKey != "" {
		u, err := url.Parse(cfg.SupabaseURL)
		if err == nil && u.Host != "" && !strings.ContainsAny(u.Host, ";'\"") {
			connectSrc += " " + u.Scheme + "://" + u.Host
			browserConfig["url"] = cfg.SupabaseURL + "/auth/v1/token?grant_type=password"
			browserConfig["publishable_key"] = cfg.SupabasePublishableKey
		}
	}
	headers := func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Header(
			"Content-Security-Policy",
			"default-src 'none'; script-src 'self'; style-src 'self'; connect-src "+connectSrc+"; form-action 'none'; base-uri 'none'; frame-ancestors 'none'",
		)
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Referrer-Policy", "no-referrer")
	}
	serve := func(file, contentType string) gin.HandlerFunc {
		data, err := console.ReadFile("console/" + file)
		if err != nil {
			panic(err)
		}
		return func(c *gin.Context) {
			headers(c)
			c.Data(http.StatusOK, contentType, data)
		}
	}
	engine.GET("/operator", serve("index.html", "text/html; charset=utf-8"))
	engine.GET("/operator/console.css", serve("console.css", "text/css; charset=utf-8"))
	engine.GET("/operator/console.js", serve("console.js", "text/javascript; charset=utf-8"))
	engine.GET("/operator/auth-config", func(c *gin.Context) {
		headers(c)
		m.handler.JSON(c, http.StatusOK, utils.Success, "OK", browserConfig)
	})
}
