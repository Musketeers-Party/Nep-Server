package admin

import (
	"net/http"
	"strconv"
	"time"

	"nep-server/internal/auth"
	"nep-server/internal/utils"
	"nep-server/pkg/core"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type Handler struct {
	core.BaseHandler
	service Service
	metrics *Metrics
}

func (h *Handler) monitoring(c *gin.Context) {
	stats, err := h.service.repo.run(c.Request.Context(), auth.Subject(c), "monitor", nil, nil, 0)
	failures := h.metrics.failures.Load()
	h.reply(c, 200, gin.H{
		"database": stats, "uptime_seconds": int64(time.Since(h.metrics.started).Seconds()),
		"http_requests": h.metrics.requests.Load(), "http_5xx": failures,
	}, err)
}

func (h *Handler) list(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		offset, err := strconv.Atoi(c.DefaultQuery("offset", "0"))
		if err != nil || offset < 0 || offset > 10000 {
			h.RespondError(c, invalid)
			return
		}
		result, err := h.service.repo.run(c.Request.Context(), auth.Subject(c), action, nil, nil, offset)
		h.reply(c, 200, result, err)
	}
}

func (h *Handler) saveGem(c *gin.Context) {
	var input gemInput
	if !h.DecodeJSON(c, &input, 4096) {
		return
	}
	action, status := "create_gem", http.StatusCreated
	var id *string
	if c.Request.Method == http.MethodPut {
		id = h.target(c)
		if id == nil {
			return
		}
		action, status = "update_gem", http.StatusOK
	}
	result, err := h.service.saveGem(c.Request.Context(), auth.Subject(c), action, id, input)
	h.reply(c, status, result, err)
}

func (h *Handler) deleteGem(c *gin.Context) {
	h.mutate(c, "delete_gem", nil)
}

func (h *Handler) reviewReport(c *gin.Context) {
	var input reportInput
	if !h.DecodeJSON(c, &input, 1024) {
		return
	}
	if input.Resolved == nil {
		h.RespondError(c, invalid)
		return
	}
	h.mutate(c, "review_report", input)
}

func (h *Handler) setUserAccess(c *gin.Context) {
	var input accessInput
	if !h.DecodeJSON(c, &input, 1024) {
		return
	}
	if input.Restricted == nil {
		h.RespondError(c, invalid)
		return
	}
	h.mutate(c, "set_user_access", input)
}

func (h *Handler) mutate(c *gin.Context, action string, input any) {
	id := h.target(c)
	if id == nil {
		return
	}
	result, err := h.service.repo.run(c.Request.Context(), auth.Subject(c), action, id, input, 0)
	h.reply(c, 200, result, err)
}

func (h *Handler) target(c *gin.Context) *string {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil || id == uuid.Nil {
		h.RespondError(c, invalid)
		return nil
	}
	value := id.String()
	return &value
}

func (h *Handler) reply(c *gin.Context, status int, data any, err error) {
	if err != nil {
		if problem, ok := err.(*core.Problem); ok && problem.Status == http.StatusNotFound {
			c.AbortWithStatus(http.StatusNotFound)
			return
		}
		h.RespondError(c, err)
		return
	}
	h.JSON(c, status, utils.Success, "OK", data)
}
