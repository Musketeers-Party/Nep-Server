package core

import (
	"net/http"
	"sync"
	"time"

	"nep-server/internal/utils"

	"github.com/gin-gonic/gin"
)

// Limit applies a per-key request quota for each one-minute window.
// shortcut: counts are per process; use a shared limiter before adding replicas.
func Limit(handler BaseHandler, maxPerMinute int, key func(*gin.Context) string) gin.HandlerFunc {
	var mu sync.Mutex
	var minute time.Time
	var counts map[string]int
	return func(c *gin.Context) {
		now, id := time.Now().Truncate(time.Minute), key(c)
		mu.Lock()
		if minute.IsZero() || now.After(minute) {
			minute, counts = now, make(map[string]int)
		}
		count, known := counts[id]
		allowed := count < maxPerMinute && (known || len(counts) < 10000)
		if allowed {
			counts[id]++
		}
		mu.Unlock()
		if !allowed {
			c.Header("Retry-After", "60")
			handler.RespondError(c, &Problem{
				Status:  http.StatusTooManyRequests,
				Code:    utils.RateLimited,
				Message: "Try again in a minute",
			})
			c.Abort()
			return
		}
		c.Next()
	}
}
