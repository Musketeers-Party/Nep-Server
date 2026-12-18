package gems

import (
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
	logger := c.Logger.With("module", "gems")
	return &Module{
		handler: &Handler{
			BaseHandler: core.NewBaseHandler(logger),
			service: &Service{
				BaseService: core.NewBaseService(logger),
				repo:        &Repository{client: c.DB},
				images:      storage.NewPictures(c.Config.AvatarS3, storage.GemImages),
			},
		},
	}
}

func (m *Module) Register(api *gin.RouterGroup) {
	h := m.handler
	api.GET("/policy", h.policy)
	read := api.Group("/gems", core.Limit(h.BaseHandler, 120, auth.Subject))
	read.POST("/nearby", h.nearby())
	read.POST("/:id/unlock", h.unlock())
	read.GET("/:id/image", h.downloadImage)
	write := api.Group("/gems", core.Limit(h.BaseHandler, 20, auth.Subject))
	write.POST("", h.create())
	write.POST("/:id/rating", h.rate())
	write.POST("/:id/reports", h.report())
	api.PUT("/gems/:id/image", core.Limit(h.BaseHandler, 10, auth.Subject), h.uploadImage)
}
