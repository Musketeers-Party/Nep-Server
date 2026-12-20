package admin

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strings"

	"nep-server/internal/auth"
	"nep-server/internal/rbac"
	"nep-server/pkg/core"

	"github.com/gin-gonic/gin"
)

func (m *Module) registerGrafana(engine *gin.Engine, baseURL string) {
	upstream, _ := url.Parse(baseURL) // Validated by config.Load.
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(upstream)
			r.Out.Header = http.Header{
				"Accept":         {r.In.Header.Get("Accept")},
				"Content-Type":   {r.In.Header.Get("Content-Type")},
				"X-Webauth-User": {r.In.Header.Get("X-Webauth-User")},
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			resp.Header.Del("Set-Cookie")
			resp.Header.Set("Cache-Control", "no-store")
			resp.Header.Set("Referrer-Policy", "no-referrer")
			resp.Header.Set("X-Frame-Options", "DENY")
			return nil
		},
	}
	csrf := http.NewCrossOriginProtection()
	serve := func(c *gin.Context) {
		r := c.Request
		if auth.CurrentIdentity(c).Role != rbac.Admin || r.Header.Get("Upgrade") != "" ||
			path.Clean(r.URL.Path) != strings.TrimSuffix(r.URL.Path, "/") {
			c.AbortWithStatus(http.StatusNotFound)
			return
		}
		if csrf.Check(r) != nil {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		if r.Method == http.MethodPost {
			r.Body = http.MaxBytesReader(c.Writer, r.Body, 1<<20)
		}
		r.Header.Set("X-Webauth-User", "nep-"+auth.Subject(c))
		proxy.ServeHTTP(c.Writer, r)
	}
	engine.GET(auth.GrafanaPage, serve)
	engine.POST(auth.GrafanaQuery, core.Limit(m.handler.BaseHandler, 60, auth.Subject), serve)
}
