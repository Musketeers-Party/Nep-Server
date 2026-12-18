package users

import (
	"strings"

	"nep-server/internal/app"
	"nep-server/internal/auth"
	"nep-server/internal/storage"
	"nep-server/pkg/core"

	"github.com/gin-gonic/gin"
)

type Module struct {
	handler *Handler
}

func NewModule(c *app.Container) *Module {
	logger := c.Logger.With("module", "users")
	return &Module{
		handler: &Handler{
			BaseHandler: core.NewBaseHandler(logger),
			service: &Service{
				BaseService: core.NewBaseService(logger),
				repo:        &Repository{client: c.DB},
				avatars:     storage.NewPictures(c.Config.AvatarS3, storage.Avatars),
				avatarURL:   strings.TrimRight(c.Config.SupabaseURL, "/") + "/storage/v1/object/public/" + storage.Avatars + "/",
			},
		},
	}
}

func (m *Module) Register(api *gin.RouterGroup) {
	h := m.handler
	api.GET("/users/username-availability", core.Limit(h.BaseHandler, 30, func(c *gin.Context) string {
		return c.ClientIP()
	}), h.usernameAvailability)
	profile := api.Group("/users/me")
	profile.GET("", core.Limit(h.BaseHandler, 60, auth.Subject), h.me)
	profile.PATCH("", core.Limit(h.BaseHandler, 15, auth.Subject), h.updateUsername)
	profile.POST("/avatar", core.Limit(h.BaseHandler, 5, auth.Subject), h.uploadAvatar)
}
