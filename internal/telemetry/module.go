package telemetry

import (
	"context"
	"sync/atomic"
	"time"

	"nep-server/internal/app"
	"nep-server/internal/auth"
	"nep-server/pkg/core"

	"github.com/gin-gonic/gin"
)

type Module struct {
	handler     *Handler
	nonFailures atomic.Uint64
	failures    atomic.Uint64
}

func NewModule(c *app.Container) *Module {
	logger := c.Logger.With("module", "telemetry")
	return &Module{handler: &Handler{
		BaseHandler: core.NewBaseHandler(logger),
		service: &Service{
			BaseService: core.NewBaseService(logger),
			repo:        newRepository(c.Config, c.DB),
		},
	}}
}

func (m *Module) Record(status int) {
	if status >= 500 {
		m.failures.Add(1)
	} else {
		m.nonFailures.Add(1)
	}
}

func (m *Module) Monitor(ctx context.Context) {
	started := time.Now()
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			m.sample(ctx, now.Sub(started))
		}
	}
}

func (m *Module) sample(ctx context.Context, uptime time.Duration) {
	failures := m.failures.Swap(0)
	m.handler.service.publishMetrics(ctx, uptime, m.nonFailures.Swap(0)+failures, failures)
}

func (m *Module) Register(api *gin.RouterGroup) {
	api.POST(
		"/telemetry",
		core.Limit(m.handler.BaseHandler, 30, auth.Subject),
		m.handler.collect,
	)
}
