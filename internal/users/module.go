package users

import (
	"strings"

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
	logger := c.Logger.With("module", "users")
	return &Module{
		handler: &Handler{
			BaseHandler: core.NewBaseHandler(logger),
			service: &Service{
				BaseService: core.NewBaseService(logger),
				repo:        &Repository{client: c.DB},
				avatars:     newAvatarStore(c.Config.AvatarS3),
				avatarURL:   strings.TrimRight(c.Config.SupabaseURL, "/") + "/storage/v1/object/public/" + avatarBucket + "/",
			},
		},
		auth: identity,
	}
}

func (m *Module) Register(api *gin.RouterGroup) {
	h := m.handler
	api.GET("/auth/me", m.auth.Require, core.Limit(h.BaseHandler, 60, auth.Subject), h.me)
	profile := api.Group("/users/me", m.auth.Require)
	profile.PATCH("", core.Limit(h.BaseHandler, 15, auth.Subject), h.updateUsername)
	profile.POST("/avatar", core.Limit(h.BaseHandler, 5, auth.Subject), h.uploadAvatar)
}
