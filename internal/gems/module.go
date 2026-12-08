package gems

import (
	"nep-server/internal/app"
	"nep-server/internal/auth"
	"nep-server/pkg/core"

	"github.com/gin-gonic/gin"
)

type Module struct {
	handler *Handler
	auth    *auth.Module
}

func NewModule(c *app.Container, identity *auth.Module) *Module {
	return &Module{
		handler: &Handler{
			BaseHandler: core.NewBaseHandler(c.Logger.With("module", "gems")),
			service:     &Service{repo: &Repository{client: c.DB}},
		},
		auth: identity,
	}
}

func (m *Module) Register(api *gin.RouterGroup) {
	h := m.handler
	api.GET("/policy", h.policy)
	read := api.Group("/gems", m.auth.Require, core.Limit(h.BaseHandler, 120, auth.Subject))
	read.POST("/nearby", h.nearby())
	read.POST("/:id/unlock", h.unlock())
	write := api.Group("/gems", m.auth.Require, core.Limit(h.BaseHandler, 20, auth.Subject))
	write.POST("", h.create())
	write.POST("/:id/rating", h.rate())
	write.POST("/:id/reports", h.report())
}
