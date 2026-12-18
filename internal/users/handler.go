package users

import (
	"net/http"

	"nep-server/internal/auth"
	"nep-server/internal/utils"
	"nep-server/pkg/core"

	"github.com/gin-gonic/gin"
)

type Handler struct {
	core.BaseHandler
	service *Service
}

// @Summary Check username availability
// @Tags Users
// @Produce json
// @Param username query string true "Username to check"
// @Success 200 {object} core.APIResponse{data=bool}
// @Failure 400,429,500 {object} core.APIResponse
// @Router /v1/users/username-availability [get]
func (h *Handler) usernameAvailability(c *gin.Context) {
	available, err := h.service.usernameAvailable(c.Request.Context(), c.Query("username"))
	if err != nil {
		h.RespondError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	h.JSON(c, http.StatusOK, utils.Success, "Username availability checked", available)
}

// me returns the signed-in user's profile.
// @Summary Get current user
// @Description Returns the profile, current pass, and the public Supabase Storage avatar URL when available.
// @Tags Users
// @Produce json
// @Security BearerAuth
// @Success 200 {object} core.APIResponse{data=Profile}
// @Failure 401,404,429 {object} core.APIResponse
// @Router /v1/users/me [get]
func (h *Handler) me(c *gin.Context) {
	profile, err := h.service.me(c.Request.Context(), auth.CurrentIdentity(c))
	if err != nil {
		h.RespondError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	h.JSON(c, http.StatusOK, utils.Success, "User profile loaded", profile)
}

// updateUsername modifies the current user's username.
// @Summary Update current user
// @Description Updates the display username. Supabase email sign-in is unchanged.
// @Tags Users
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param profile body usernameInput true "New username"
// @Success 200 {object} core.APIResponse{data=Profile}
// @Failure 400,401,404,409,413,429 {object} core.APIResponse
// @Router /v1/users/me [patch]
func (h *Handler) updateUsername(c *gin.Context) {
	var input usernameInput
	if !h.DecodeJSON(c, &input, 1024) {
		return
	}
	profile, err := h.service.updateUsername(c.Request.Context(), auth.CurrentIdentity(c), input.Username)
	if err != nil {
		h.RespondError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	h.JSON(c, http.StatusOK, utils.Success, "Profile updated", profile)
}

// uploadAvatar replaces the current user's profile picture.
// @Summary Upload an avatar
// @Description Upload a JPEG or PNG image up to 2 MiB and 2048 × 2048 pixels. The returned avatar URL is public.
// @Tags Users
// @Accept mpfd
// @Produce json
// @Security BearerAuth
// @Param avatar formData file true "JPEG or PNG image"
// @Success 200 {object} core.APIResponse{data=Profile}
// @Failure 400,401,404,413,429,503 {object} core.APIResponse
// @Router /v1/users/me/avatar [post]
func (h *Handler) uploadAvatar(c *gin.Context) {
	data, err := core.ReadPicture(c.Writer, c.Request, "avatar", "Avatar")
	if err != nil {
		h.RespondError(c, err)
		return
	}
	profile, err := h.service.updateAvatar(c.Request.Context(), auth.CurrentIdentity(c), data)
	if err != nil {
		h.RespondError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	h.JSON(c, http.StatusOK, utils.Success, "Avatar updated", profile)
}
