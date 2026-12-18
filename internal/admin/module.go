package admin

import (
	"net/http"
	"time"

	"nep-server/internal/app"
	"nep-server/internal/auth"
	"nep-server/internal/rbac"
	"nep-server/pkg/core"

	"github.com/gin-gonic/gin"
)

type Module struct {
	handler *Handler
	metrics *Metrics
}

func NewModule(c *app.Container) *Module {
	metrics := &Metrics{started: time.Now()}
	return &Module{
		metrics: metrics,
		handler: &Handler{
			BaseHandler: core.NewBaseHandler(c.Logger.With("module", "admin")),
			service:     Service{repo: Repository{client: c.DB}},
			metrics:     metrics,
		},
	}
}

func (m *Module) Record(status int) { m.metrics.Record(status) }

func (m *Module) Register(api *gin.RouterGroup) {
	h := m.handler
	group := api.Group("/admin", func(c *gin.Context) {
		if auth.CurrentIdentity(c).Role != rbac.Admin {
			c.AbortWithStatus(http.StatusNotFound)
			return
		}
		c.Next()
	}, core.Limit(h.BaseHandler, 120, auth.Subject))
	group.GET("/monitoring", h.monitoring)
	group.GET("/gems", h.list("list_gems"))
	group.POST("/gems", h.saveGem)
	group.PUT("/gems/:id", h.saveGem)
	group.DELETE("/gems/:id", h.deleteGem)
	group.GET("/reports", h.list("list_reports"))
	group.PATCH("/reports/:id", h.reviewReport)
	group.GET("/users", h.list("list_users"))
	group.PATCH("/users/:id", h.setUserAccess)
}
