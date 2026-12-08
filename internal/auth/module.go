package auth

import (
	"context"

	"nep-server/internal/app"
	"nep-server/pkg/core"

	"github.com/gin-gonic/gin"
)

type Module struct {
	handler *Handler
}

func NewModule(c *app.Container) (*Module, error) {
	service, err := newService(
		&Repository{client: c.DB},
		c.Config.AuthSecret,
		c.Config.SupabaseURL+"/auth/v1",
	)
	if err != nil {
		return nil, err
	}
	return &Module{handler: &Handler{
		BaseHandler: core.NewBaseHandler(c.Logger.With("module", "auth")),
		service:     service,
	}}, nil
}

func (m *Module) Register(api *gin.RouterGroup) {
	auth := api.Group("/auth")
	h := m.handler
	clientIP := func(c *gin.Context) string { return c.ClientIP() }
	auth.POST("/login", core.Limit(h.BaseHandler, 10, clientIP), h.login)
	auth.POST("/register", core.Limit(h.BaseHandler, 5, clientIP), h.register)
	auth.PATCH("/password", m.Require, core.Limit(h.BaseHandler, 5, Subject), h.changePassword)
}

func (m *Module) Require(c *gin.Context) { m.handler.require(c) }

func (m *Module) CreateAccount(ctx context.Context, username string, password []byte) error {
	_, err := m.handler.service.createAccount(ctx, username, "", password)
	return err
}
