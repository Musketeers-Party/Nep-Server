package module

import "github.com/gin-gonic/gin"

type Module interface {
	Register(*gin.RouterGroup)
}
