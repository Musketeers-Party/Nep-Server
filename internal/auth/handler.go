package auth

import (
	"net/http"
	"strings"

	"nep-server/internal/utils"
	"nep-server/pkg/core"

	"github.com/gin-gonic/gin"
)

type Handler struct {
	core.BaseHandler
	service *Service
}

// login exchanges provisioned account credentials for a bearer token.
// @Summary Sign in with a username and password
// @Tags Auth
// @Accept json
// @Produce json
// @Param credentials body loginInput true "Provisioned account credentials"
// @Success 200 {object} core.APIResponse{data=loginResult}
// @Failure 400,401,413,429,503 {object} core.APIResponse
// @Router /v1/auth/login [post]
func (h *Handler) login(c *gin.Context) {
	if !h.service.passwordLoginEnabled() {
		h.RespondError(c, loginUnavailable)
		return
	}
	var input loginInput
	if !h.DecodeJSON(c, &input, 1024) {
		return
	}
	result, err := h.service.login(c.Request.Context(), input)
	if err != nil {
		h.RespondError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	h.JSON(c, http.StatusOK, utils.Success, "Login successful", result)
}

// register creates a password account.
// @Summary Register an account
// @Description Passwords must be 12–72 bytes. Use the login endpoint to obtain a bearer token after registering.
// @Tags Auth
// @Accept json
// @Produce json
// @Param registration body registrationInput true "New account credentials"
// @Success 201 {object} core.APIResponse{data=profile}
// @Failure 400,409,413,429,503 {object} core.APIResponse
// @Router /v1/auth/register [post]
func (h *Handler) register(c *gin.Context) {
	if !h.service.passwordLoginEnabled() {
		h.RespondError(c, registrationUnavailable)
		return
	}
	var input registrationInput
	if !h.DecodeJSON(c, &input, 1024) {
		return
	}
	result, err := h.service.createAccount(c.Request.Context(), input.Username, []byte(input.Password))
	if err != nil {
		h.RespondError(c, err)
		return
	}
	h.JSON(c, http.StatusCreated, utils.Success, "Registration successful", result)
}

// me returns the profile of the verified bearer-token subject.
// @Summary Get current user
// @Description Includes username for Nép password accounts; Supabase tokens provide ID and anonymous status.
// @Tags Auth
// @Produce json
// @Security BearerAuth
// @Success 200 {object} core.APIResponse{data=profile}
// @Failure 401,404,429 {object} core.APIResponse
// @Router /v1/auth/me [get]
func (h *Handler) me(c *gin.Context) {
	result, err := h.service.me(c.Request.Context(), currentIdentity(c))
	if err != nil {
		h.RespondError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	h.JSON(c, http.StatusOK, utils.Success, "User profile loaded", result)
}

func (h *Handler) require(c *gin.Context) {
	parts := strings.Fields(c.GetHeader("Authorization"))
	if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") && len(parts[1]) <= 8192 {
		if caller, err := h.service.verify(c.Request.Context(), parts[1]); err == nil {
			c.Set("nep.identity", caller)
			c.Next()
			return
		}
	}
	c.Header("WWW-Authenticate", "Bearer")
	h.RespondError(c, unauthorized)
	c.Abort()
}

func currentIdentity(c *gin.Context) identity {
	value, _ := c.Get("nep.identity")
	caller, _ := value.(identity)
	return caller
}

func Subject(c *gin.Context) string { return currentIdentity(c).id }
