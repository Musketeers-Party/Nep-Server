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
	api := engine.Group("/api")

	for _, module := range r.modules {
		module.Register(api)
	}
}