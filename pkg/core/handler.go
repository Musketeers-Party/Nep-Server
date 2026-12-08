package core

import (
	"errors"
	"log/slog"
	"net/http"

	"nep-server/internal/utils"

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
	Code     utils.Code `json:"code" binding:"required"`
	Messages string     `json:"messages" binding:"required"`
	Data     any        `json:"data,omitempty"`
}

func (h BaseHandler) JSON(c *gin.Context, status int, code utils.Code, messages string, data any) {
	c.JSON(status, APIResponse{Code: code, Messages: messages, Data: data})
}

func (h *BaseHandler) Success(c *gin.Context, data any) {
	h.JSON(c, http.StatusOK, utils.Success, "OK", data)
}

func (h *BaseHandler) Created(c *gin.Context, data any) {
	h.JSON(c, http.StatusCreated, utils.Success, "Created", data)
}

func (h *BaseHandler) NoContent(c *gin.Context) {
	c.Status(http.StatusNoContent)
}

func (h *BaseHandler) Accepted(c *gin.Context, data any) {
	h.JSON(c, http.StatusAccepted, utils.Success, "Accepted", data)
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

	code := utils.InternalError
	switch status {
	case http.StatusBadRequest, http.StatusUnprocessableEntity, http.StatusRequestEntityTooLarge:
		code = utils.InvalidInput
	case http.StatusUnauthorized:
		code = utils.Unauthorized
	case http.StatusForbidden:
		code = utils.Forbidden
	case http.StatusNotFound:
		code = utils.NotFound
	case http.StatusMethodNotAllowed:
		code = utils.MethodNotAllowed
	case http.StatusConflict:
		code = utils.Conflict
	case http.StatusTooManyRequests:
		code = utils.RateLimited
	case http.StatusServiceUnavailable:
		code = utils.ServiceUnavailable
	}
	h.JSON(c, status, code, message, nil)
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
