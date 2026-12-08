package auth

import (
	"context"
	"net/http"
	"strings"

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

		var caller Identity
		var err error = unauthorized
		parts := strings.Fields(c.GetHeader("Authorization"))
		if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") && len(parts[1]) <= 8192 {
			caller, err = m.handler.service.authenticate(c.Request.Context(), parts[1])
		}
		if err != nil {
			if err == unauthorized {
				c.Header("WWW-Authenticate", "Bearer")
			}
			m.handler.RespondError(c, err)
			c.Abort()
			return
		}
		if !policy.Allows(caller.Role, method, route) {
			m.handler.RespondError(c, &core.Problem{
				Status: http.StatusForbidden, Code: utils.Forbidden, Message: "Your role cannot access this endpoint",
			})
			c.Abort()
			return
		}
		c.Set("nep.identity", caller)
		c.Next()
	}
}

func (a *Service) authenticate(ctx context.Context, token string) (Identity, error) {
	caller, err := a.verify(ctx, token)
	if err != nil {
		return Identity{}, unauthorized
	}
	caller.Role = rbac.User
	if caller.Local {
		role, found, err := a.repo.accountRole(ctx, caller.ID)
		if err != nil || (found && !role.Valid()) {
			return Identity{}, &core.Problem{
				Status: http.StatusServiceUnavailable, Code: utils.ServiceUnavailable, Message: "Unable to verify account role",
			}
		}
		if !found {
			return Identity{}, unauthorized
		}
		caller.Role = role
	}
	return caller, nil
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
