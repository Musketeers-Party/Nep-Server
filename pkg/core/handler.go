package core

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
)

type BaseHandler struct {
	Logger *slog.Logger
}

func NewBaseHandler(logger *slog.Logger) BaseHandler {
	return BaseHandler{
		Logger: logger,
	}
}

type APIResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message,omitempty"`
	Data    any    `json:"data,omitempty"`
	Error   any    `json:"error,omitempty"`
}

func (h *BaseHandler) JSON(c *gin.Context, status int, data any) {
	c.JSON(status, APIResponse{
		Success: status < 400,
		Data:    data,
	})
}

func (h *BaseHandler) Success(c *gin.Context, data any) {
	h.JSON(c, http.StatusOK, data)
}

func (h *BaseHandler) Created(c *gin.Context, data any) {
	h.JSON(c, http.StatusCreated, data)
}

func (h *BaseHandler) NoContent(c *gin.Context) {
	c.Status(http.StatusNoContent)
}

func (h *BaseHandler) Accepted(c *gin.Context, data any) {
	h.JSON(c, http.StatusAccepted, data)
}

func (h *BaseHandler) BadRequest(c *gin.Context, err error) {
	h.Error(c, http.StatusBadRequest, "Bad request", err)
}

func (h *BaseHandler) Unauthorized(c *gin.Context, err error) {
	h.Error(c, http.StatusUnauthorized, "Unauthorized", err)
}

func (h *BaseHandler) Forbidden(c *gin.Context, err error) {
	h.Error(c, http.StatusForbidden, "Forbidden", err)
}

func (h *BaseHandler) NotFound(c *gin.Context, err error) {
	h.Error(c, http.StatusNotFound, "Resource not found", err)
}

func (h *BaseHandler) Conflict(c *gin.Context, err error) {
	h.Error(c, http.StatusConflict, "Conflict", err)
}

func (h *BaseHandler) UnprocessableEntity(c *gin.Context, err error) {
	h.Error(c, http.StatusUnprocessableEntity, "Validation failed", err)
}

func (h *BaseHandler) TooManyRequests(c *gin.Context, err error) {
	h.Error(c, http.StatusTooManyRequests, "Too many requests", err)
}

func (h *BaseHandler) InternalError(c *gin.Context, err error) {
	h.Error(c, http.StatusInternalServerError, "Internal server error", err)
}

func (h *BaseHandler) Error(c *gin.Context, status int, message string, err error) {
	if err != nil {
		_ = c.Error(err)

		if h.Logger != nil {
			h.Logger.Error(
				message,
				slog.Int("status", status),
				slog.Any("error", err),
				slog.String("path", c.Request.URL.Path),
				slog.String("method", c.Request.Method),
			)
		}
	}

	c.JSON(status, APIResponse{
		Success: false,
		Message: message,
	})
}

func (h *BaseHandler) BindJSON(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		h.BadRequest(c, err)
		return false
	}

	return true
}

func (h *BaseHandler) AbortIfError(c *gin.Context, err error) bool {
	if err == nil {
		return false
	}

	h.InternalError(c, err)
	return true
}

func (h *BaseHandler) File(c *gin.Context, mime string, data []byte) {
	c.Data(http.StatusCreated, mime, data)
}

func (h *BaseHandler) PNG(c *gin.Context, data []byte) {
	h.File(c, "image/png", data)
}

func (h *BaseHandler) JPEG(c *gin.Context, data []byte) {
	h.File(c, "image/jpeg", data)
}

func (h *BaseHandler) WebP(c *gin.Context, data []byte) {
	h.File(c, "image/webp", data)
}

func (h *BaseHandler) IsNotFound(err error) bool {
	return errors.Is(err, gin.Error{})
}
