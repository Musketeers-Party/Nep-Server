package auth

import (
	"net/http"
	"strings"

	"nep-server/internal/database"
	"nep-server/internal/rbac"
	"nep-server/internal/utils"
	"nep-server/pkg/core"

	"github.com/gin-gonic/gin"
)

func (m *Module) Authorize(policy rbac.Policy) gin.HandlerFunc {
	return func(c *gin.Context) {
		method, route := c.Request.Method, c.FullPath()
		if route == "" || policy.Allows(rbac.Guest, method, route) {
			c.Next()
			return
		}
		adminOnly := !policy.Allows(rbac.User, method, route)

		var caller Identity
		var err error = unauthorized
		parts := strings.Fields(c.GetHeader("Authorization"))
		if route == GrafanaPage || route == GrafanaQuery {
			caller, err = m.grafanaViewer(c)
		} else if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") && len(parts[1]) <= 8192 {
			caller, err = m.service.authenticate(c.Request.Context(), parts[1])
		}
		if err != nil {
			if adminOnly {
				c.AbortWithStatus(http.StatusNotFound)
				return
			}
			if err == unauthorized {
				c.Header("WWW-Authenticate", "Bearer")
			}
			m.handler.RespondError(c, err)
			c.Abort()
			return
		}
		if !policy.Allows(caller.Role, method, route) {
			if adminOnly {
				c.AbortWithStatus(http.StatusNotFound)
				return
			}
			m.handler.RespondError(c, &core.Problem{
				Status: http.StatusForbidden, Code: utils.Forbidden, Message: "Access denied",
			})
			c.Abort()
			return
		}
		if policy.RequiresProPass(method, route) {
			pass, err := database.LoadPass(c.Request.Context(), m.service.repo.client, caller.ID)
			if err != nil || pass == nil || !pass.CanUploadPicture {
				problem := &core.Problem{Status: 403, Code: utils.ProPassRequired, Message: "An active Pro Pass is required"}
				if err != nil {
					problem = &core.Problem{Status: 503, Code: utils.ServiceUnavailable, Message: "Unable to check Pro Pass"}
				}
				m.handler.RespondError(c, problem)
				c.Abort()
				return
			}
		}
		c.Set("nep.identity", caller)
		c.Next()
	}
}

func CurrentIdentity(c *gin.Context) Identity {
	if value, ok := c.Get("nep.identity"); ok {
		if caller, ok := value.(Identity); ok {
			return caller
		}
	}
	return Identity{Role: rbac.Guest}
}

func Subject(c *gin.Context) string { return CurrentIdentity(c).ID }
