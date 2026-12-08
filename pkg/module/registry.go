package module

import "github.com/gin-gonic/gin"

type Registry struct {
	modules []Module
}

func New(modules ...Module) *Registry {
	return &Registry{
		modules: modules,
	}
}

func (r *Registry) Register(engine *gin.Engine) {
	r.RegisterAt(engine.Group("/api"))
}

func (r *Registry) RegisterAt(api *gin.RouterGroup) {
	for _, module := range r.modules {
		module.Register(api)
	}
}
