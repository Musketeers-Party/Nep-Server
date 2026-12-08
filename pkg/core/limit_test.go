package core

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestLimitUsesSeparateQuotas(t *testing.T) {
	router := gin.New()
	router.GET("/", Limit(BaseHandler{}, 1, func(c *gin.Context) string {
		return c.GetHeader("X-Test-Client")
	}), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})
	request := func(key string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("X-Test-Client", key)
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		return out
	}
	if first := request("one"); first.Code != http.StatusNoContent {
		t.Fatalf("first request returned %d", first.Code)
	}
	blocked := request("one")
	if blocked.Code == http.StatusNoContent {
		// The requests might straddle the minute boundary.
		blocked = request("one")
	}
	if blocked.Code != http.StatusTooManyRequests || blocked.Header().Get("Retry-After") == "" ||
		!strings.Contains(blocked.Body.String(), `"code":"RATE_LIMITED"`) {
		t.Fatalf("unexpected rejection: %d %s", blocked.Code, blocked.Body)
	}
	if secondKey := request("two"); secondKey.Code != http.StatusNoContent {
		t.Fatalf("another key returned %d", secondKey.Code)
	}
}
