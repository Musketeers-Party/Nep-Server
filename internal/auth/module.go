package auth

import (
	"net/http"
	"sync"
	"time"

	"nep-server/internal/app"
	"nep-server/pkg/core"
)

type Module struct {
	handler         core.BaseHandler
	service         *Service
	grafanaSessions sync.Map
}

func NewModule(c *app.Container) *Module {
	return &Module{
		handler: core.NewBaseHandler(c.Logger.With("module", "auth")),
		service: newService(&Repository{client: c.DB}, c.Config.SupabaseURL+"/auth/v1"),
	}
}

func newService(repo *Repository, issuer string) *Service {
	return &Service{
		repo: repo,
		provider: provider{issuer: issuer, client: &http.Client{
			Timeout:       3 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}},
	}
}
