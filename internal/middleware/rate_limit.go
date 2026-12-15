package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"plain/api/internal/lib"
	"plain/api/internal/model"
)

const rateLimitedMessage = "Terlalu banyak percobaan masuk. Coba lagi dalam satu menit."

// RateLimit rejects requests exceeding the per-IP limit configured on limiter with 429 rate_limited.
func RateLimit(limiter *lib.RateLimiter) gin.HandlerFunc {
	return func(c *gin.Context) {
		if limiter != nil && !limiter.Allow(c.ClientIP()) {
			c.AbortWithStatusJSON(
				http.StatusTooManyRequests,
				model.NewErrorResponse(model.ErrCodeRateLimited, rateLimitedMessage),
			)
			return
		}

		c.Next()
	}
}
