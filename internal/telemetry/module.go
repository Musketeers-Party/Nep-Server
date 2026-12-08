package telemetry

import (
	"nep-server/internal/app"
	"nep-server/internal/auth"
	"nep-server/pkg/core"

	"github.com/gin-gonic/gin"
)

type Module struct {
	handler *Handler
}

func NewModule(c *app.Container) *Module {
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
	}}
}

func (m *Module) Register(api *gin.RouterGroup) {
	api.POST(
		"/telemetry",
		core.Limit(m.handler.BaseHandler, 30, auth.Subject),
		m.handler.collect,
	)
}
