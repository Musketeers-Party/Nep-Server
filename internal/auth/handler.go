package auth

import (
	"errors"
	"mime"
	"net/http"
	"strings"

	"nep-server/internal/utils"
	"nep-server/pkg/core"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
)

type Handler struct {
	core.BaseHandler
	service *Service
}

// login exchanges provisioned account credentials for a bearer token.
// @Summary Sign in with a username or email
// @Description Enter either a username or an email in the identifier field.
// @Tags Auth
// @Accept x-www-form-urlencoded
// @Produce json
// @Param identifier formData string true "Username or email"
// @Param password formData string true "Password" format(password)
// @Success 200 {object} core.APIResponse{data=loginResult}
// @Failure 400,401,413,415,429,503 {object} core.APIResponse
// @Router /v1/auth/login [post]
func (h *Handler) login(c *gin.Context) {
	if !h.service.passwordLoginEnabled() {
		h.RespondError(c, loginUnavailable)
		return
	}
	var input loginInput
	if !h.decodeCredentials(c, &input) {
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
// @Description Provide a username, an email, or both. Choose a password of 6–12 characters. Sign in after registering to obtain a bearer token.
// @Tags Auth
// @Accept x-www-form-urlencoded
// @Produce json
// @Param username formData string false "Username"
// @Param email formData string false "Email" format(email)
// @Param password formData string true "Password" format(password) minlength(6) maxlength(12)
// @Success 201 {object} core.APIResponse{data=profile}
// @Failure 400,409,413,415,429,503 {object} core.APIResponse
// @Router /v1/auth/register [post]
func (h *Handler) register(c *gin.Context) {
	if !h.service.passwordLoginEnabled() {
		h.RespondError(c, registrationUnavailable)
		return
	}
	var input registrationInput
	if !h.decodeCredentials(c, &input) {
		return
	}
	result, err := h.service.createAccount(
		c.Request.Context(),
		input.Username,
		input.Email,
		[]byte(input.Password),
	)
	if err != nil {
		h.RespondError(c, err)
		return
	}
	h.JSON(c, http.StatusCreated, utils.Success, "Registration successful", result)
}

// me returns the profile of the verified bearer-token subject.
// @Summary Get current user
// @Description Includes the stored username and email when present for Nép password accounts. Supabase tokens provide ID and anonymous status.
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

func (h *Handler) decodeCredentials(c *gin.Context, input any) bool {
	const maxBytes = 4096
	contentType := c.GetHeader("Content-Type")
	mediaType, _, err := mime.ParseMediaType(contentType)
	switch {
	case contentType == "" || (err == nil && mediaType == "application/json"):
		return h.DecodeJSON(c, input, maxBytes)
	case err == nil && mediaType == "application/x-www-form-urlencoded":
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
		if err := c.ShouldBindWith(input, binding.FormPost); err != nil {
			if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
				h.RespondError(
					c,
					&core.Problem{
						Status:  413,
						Code:    utils.InvalidInput,
						Message: "Request body too large",
					},
				)
			} else {
				h.RespondError(
					c,
					&core.Problem{
						Status:  400,
						Code:    utils.InvalidInput,
						Message: "Invalid form request",
					},
				)
			}
			return false
		}
		for _, values := range c.Request.PostForm {
			if len(values) > 1 {
				h.RespondError(
					c,
					&core.Problem{
						Status:  400,
						Code:    utils.InvalidInput,
						Message: "Form fields must not be repeated",
					},
				)
				return false
			}
		}
		return true
	default:
		h.RespondError(
			c,
			&core.Problem{
				Status:  415,
				Code:    utils.InvalidInput,
				Message: "Use URL-encoded form data or JSON",
			},
		)
		return false
	}
}

func Subject(c *gin.Context) string { return currentIdentity(c).id }
