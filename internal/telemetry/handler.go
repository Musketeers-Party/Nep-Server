package telemetry

import (
	"net/http"

	"nep-server/internal/utils"
	"nep-server/pkg/core"

	"github.com/gin-gonic/gin"
)

type Handler struct {
	core.BaseHandler
	service *Service
}

// collect accepts a batch of consented pilot telemetry.
// @Summary Submit telemetry events
// @Description Send 1–20 events in a batch of up to 16 KiB. Retry temporary failures using unchanged events.
// @Tags Telemetry
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param batch body batchInput true "Telemetry events"
// @Success 200 {object} core.APIResponse
// @Failure 400,401,413,429,503 {object} core.APIResponse
// @Router /v1/telemetry [post]
func (h *Handler) collect(c *gin.Context) {
	var input batchInput
	if !h.DecodeJSON(c, &input, 16<<10) {
		return
	}
	if err := h.service.collect(c.Request.Context(), input.Events); err != nil {
		h.RespondError(c, err)
		return
	}
	h.JSON(c, http.StatusOK, utils.Success, "Telemetry accepted", nil)
}
