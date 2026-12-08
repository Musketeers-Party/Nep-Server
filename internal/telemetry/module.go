package telemetry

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
	cfg := c.Config
	logger := c.Logger.With("module", "telemetry")
	return &Module{handler: &Handler{
		BaseHandler: core.NewBaseHandler(logger),
		service: &Service{
			BaseService: core.NewBaseService(logger),
			repo: newRepository(
				cfg.InfluxURL,
				cfg.InfluxOrg,
				cfg.InfluxBucket,
				cfg.InfluxToken,
				cfg.Environment,
			),
		},
	}, auth: identity}
}

func (m *Module) Register(api *gin.RouterGroup) {
	api.POST(
		"/telemetry",
		m.auth.Require,
		core.Limit(m.handler.BaseHandler, 30, auth.Subject),
		m.handler.collect,
	)
}
