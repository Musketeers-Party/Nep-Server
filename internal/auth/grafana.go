package auth

import (
	"crypto/rand"
	"net/http"
	"net/url"
	"strings"
	"time"

	"nep-server/internal/rbac"
	"nep-server/pkg/core"

	"github.com/gin-gonic/gin"
)

const (
	grafanaPath   = "/operator/grafana/"
	grafanaCookie = "nep_grafana"
	GrafanaPage   = grafanaPath + "*path"
	GrafanaQuery  = grafanaPath + "api/ds/query"
)

func (m *Module) RegisterGrafanaSessions(engine *gin.Engine) {
	engine.POST(grafanaPath+"session", core.Limit(m.handler, 12, Subject), m.grafanaSession)
	engine.DELETE(grafanaPath+"session", m.grafanaSession)
}

func (m *Module) grafanaSession(c *gin.Context) {
	caller := CurrentIdentity(c)
	if caller.Role != rbac.Admin {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	if old, err := c.Cookie(grafanaCookie); err == nil {
		m.grafanaSessions.Delete(old)
	}
	host := (&url.URL{Host: c.Request.Host}).Hostname()
	local := host == "localhost" || host == "127.0.0.1" || host == "::1"
	cookie := &http.Cookie{Name: grafanaCookie, Path: grafanaPath, MaxAge: -1,
		HttpOnly: true, Secure: c.Request.TLS != nil || !local, SameSite: http.SameSiteStrictMode}
	if c.Request.Method == http.MethodPost {
		now := time.Now()
		ttl := min(caller.ExpiresAt.Sub(now), 30*time.Minute)
		if ttl < time.Second {
			c.AbortWithStatus(http.StatusNotFound)
			return
		}
		key := rand.Text()
		cookie.Value, cookie.MaxAge = key, int(ttl.Seconds())
		caller.ExpiresAt = now.Add(ttl)
		m.grafanaSessions.Store(key, caller)
		time.AfterFunc(ttl, func() { m.grafanaSessions.Delete(key) })
	}
	c.Header("Cache-Control", "no-store")
	http.SetCookie(c.Writer, cookie)
	m.handler.NoContent(c)
}

func (m *Module) grafanaViewer(c *gin.Context) (Identity, error) {
	key, _ := c.Cookie(grafanaCookie)
	value, ok := m.grafanaSessions.Load(key)
	if !ok {
		return Identity{}, unauthorized
	}
	caller := value.(Identity)
	if !time.Now().Before(caller.ExpiresAt) {
		return Identity{}, unauthorized
	}
	// Grafana loads many static assets. Recheck the role for pages and data.
	if !strings.HasPrefix(c.Param("path"), "/public/build/") {
		role, err := m.service.repo.accountRole(c.Request.Context(), caller.ID)
		if err != nil {
			return Identity{}, unauthorized
		}
		if role != rbac.Admin {
			m.grafanaSessions.Delete(key)
			return Identity{}, unauthorized
		}
	}
	return caller, nil
}
