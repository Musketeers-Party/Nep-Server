package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"nep-server/internal/utils"
)

// Problem supplies the HTTP status and safe error details for APIResponse.
type Problem struct {
	Status  int
	Code    utils.Code
	Message string
}

func (p *Problem) Error() string { return string(p.Code) + ": " + p.Message }

func (h BaseHandler) RespondError(c *gin.Context, err error) {
	var problem *Problem
	if !errors.As(err, &problem) {
		if h.Logger != nil {
			h.Logger.Error("request failed", "route", c.FullPath(), "error_type", fmt.Sprintf("%T", err))
		}
		problem = &Problem{http.StatusInternalServerError, utils.InternalError, "Internal server error"}
	}
	h.JSON(c, problem.Status, problem.Code, problem.Message, nil)
}

func (h BaseHandler) DecodeJSON(c *gin.Context, dst any, maxBytes int64) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(dst)
	if err == nil {
		if err = decoder.Decode(new(json.RawMessage)); errors.Is(err, io.EOF) {
			return true
		}
	}
	var tooLarge *http.MaxBytesError
	var invalidDateTime *time.ParseError
	if errors.As(err, &tooLarge) {
		h.RespondError(c, &Problem{http.StatusRequestEntityTooLarge, utils.InvalidInput, "Request body too large"})
	} else if errors.As(err, &invalidDateTime) {
		h.RespondError(c, &Problem{http.StatusBadRequest, utils.InvalidInput, "Invalid date-time; use RFC 3339"})
	} else {
		h.RespondError(c, &Problem{http.StatusBadRequest, utils.InvalidInput, "Invalid JSON request"})
	}
	return false
}
