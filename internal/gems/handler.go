package gems

import (
	"context"
	"net/http"

	"nep-server/internal/auth"
	"nep-server/internal/utils"
	"nep-server/pkg/core"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type Handler struct {
	core.BaseHandler
	service *Service
}

// policy exposes the current location and expiration rules.
// @Summary Get Gem policy
// @Tags Gems
// @Produce json
// @Success 200 {object} core.APIResponse{data=policy}
// @Router /v1/policy [get]
func (h *Handler) policy(c *gin.Context) {
	h.JSON(c, 200, utils.Success, "Gem policy loaded", h.service.policy())
}

// nearby lists visible Gems without revealing their messages.
// @Summary List nearby Gems
// @Tags Gems
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param center body Coordinates true "Map center"
// @Success 200 {object} core.APIResponse{data=[]Pin}
// @Failure 400,401,413,429 {object} core.APIResponse
// @Router /v1/gems/nearby [post]
func (h *Handler) nearby() gin.HandlerFunc {
	return body(
		h,
		200,
		"Nearby Gems loaded",
		func(c *gin.Context, center Coordinates) ([]Pin, error) {
			return h.service.nearby(c.Request.Context(), center)
		},
	)
}

// unlock reveals a Gem's message after validating a fresh position.
// @Summary Unlock a Gem
// @Tags Gems
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Gem UUID" format(uuid)
// @Param fix body Fix true "Current location fix"
// @Success 200 {object} core.APIResponse{data=Unlocked}
// @Failure 400,401,403,404,413,429 {object} core.APIResponse
// @Router /v1/gems/{id}/unlock [post]
func (h *Handler) unlock() gin.HandlerFunc { return action(h, "Gem unlocked", h.service.unlock) }

// create places a Gem in an approved public zone.
// @Summary Create a Gem
// @Description Optional expires_at defaults to 24 hours after creation and must be in the future within 30 days. To retry safely, reuse the same request ID, location, category, message, and expiry.
// @Tags Gems
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param gem body postInput true "Gem and current location fix"
// @Success 201 {object} core.APIResponse{data=CreatedGem}
// @Failure 400,401,403,409,413,429 {object} core.APIResponse
// @Router /v1/gems [post]
func (h *Handler) create() gin.HandlerFunc {
	return body(h, 201, "Gem created", func(c *gin.Context, input postInput) (CreatedGem, error) {
		return h.service.create(c.Request.Context(), auth.CurrentIdentity(c), input)
	})
}

// @Summary Upload or replace a Gem picture
// @Description Requires an active Pro Pass and a live Gem owned by the caller. Upload one JPEG or PNG, up to 2 MiB and 2048 × 2048 pixels.
// @Tags Gems
// @Accept mpfd
// @Security BearerAuth
// @Param id path string true "Gem UUID" format(uuid)
// @Param image formData file true "JPEG or PNG image"
// @Success 204
// @Failure 400,401,403,404,413,429,503 {object} core.APIResponse
// @Router /v1/gems/{id}/image [put]
func (h *Handler) uploadImage(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil || id == uuid.Nil {
		h.RespondError(c, invalid)
		return
	}
	raw, err := core.ReadPicture(c.Writer, c.Request, "image", "Gem picture")
	if err == nil {
		err = h.service.uploadImage(c.Request.Context(), auth.Subject(c), id.String(), raw)
	}
	if err != nil {
		h.RespondError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// @Summary Download a Gem picture
// @Description The owner and users who unlocked this live Gem can download its picture.
// @Tags Gems
// @Produce jpeg,png
// @Security BearerAuth
// @Param id path string true "Gem UUID" format(uuid)
// @Success 200 {file} file
// @Failure 400,401,403,404,429,503 {object} core.APIResponse
// @Router /v1/gems/{id}/image [get]
func (h *Handler) downloadImage(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	id, err := uuid.Parse(c.Param("id"))
	if err != nil || id == uuid.Nil {
		h.RespondError(c, invalid)
		return
	}
	picture, err := h.service.downloadImage(c.Request.Context(), auth.Subject(c), id.String())
	if err != nil {
		h.RespondError(c, err)
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, picture.ContentType, picture.Data)
}

// rate records a Good or Trap vote after unlock.
// @Summary Rate an unlocked Gem
// @Tags Gems
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Gem UUID" format(uuid)
// @Param rating body ratingInput true "Vote"
// @Success 200 {object} core.APIResponse{data=Rating}
// @Failure 400,401,403,404,409,413,429 {object} core.APIResponse
// @Router /v1/gems/{id}/rating [post]
func (h *Handler) rate() gin.HandlerFunc { return action(h, "Rating confirmed", h.service.rate) }

// report records a moderation report after unlock.
// @Summary Report an unlocked Gem
// @Tags Gems
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Gem UUID" format(uuid)
// @Param report body reportInput true "Report reason"
// @Success 200 {object} core.APIResponse{data=ReportResult}
// @Failure 400,401,403,404,413,429 {object} core.APIResponse
// @Router /v1/gems/{id}/reports [post]
func (h *Handler) report() gin.HandlerFunc { return action(h, "Report confirmed", h.service.report) }

func body[Input, Output any](
	h *Handler,
	status int,
	message string,
	handle func(*gin.Context, Input) (Output, error),
) gin.HandlerFunc {
	return func(c *gin.Context) {
		var input *Input
		if !h.DecodeJSON(c, &input, 4096) {
			return
		}
		if input == nil {
			h.RespondError(c, invalid)
			return
		}
		result, err := handle(c, *input)
		if err != nil {
			h.RespondError(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		h.JSON(c, status, utils.Success, message, result)
	}
}

func action[Input, Output any](
	h *Handler,
	message string,
	handle func(context.Context, string, string, Input) (Output, error),
) gin.HandlerFunc {
	return body(h, 200, message, func(c *gin.Context, input Input) (Output, error) {
		id, err := uuid.Parse(c.Param("id"))
		if err != nil || id == uuid.Nil {
			var zero Output
			return zero, invalid
		}
		return handle(c.Request.Context(), auth.Subject(c), id.String(), input)
	})
}
