package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// CORS restricts cross-origin requests to a single configured origin while allowing credentials for refresh cookies.
func CORS(allowedOrigin string) gin.HandlerFunc {
	normalizedOrigin := strings.TrimRight(strings.TrimSpace(allowedOrigin), "/")

	return func(c *gin.Context) {
		c.Writer.Header().Add("Vary", "Origin")

		origin := strings.TrimSpace(c.GetHeader("Origin"))
		if normalizedOrigin != "" && origin == normalizedOrigin {
			h := c.Writer.Header()
			h.Set("Access-Control-Allow-Origin", normalizedOrigin)
			h.Set("Access-Control-Allow-Credentials", "true")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Request-Id")
			h.Set("Access-Control-Expose-Headers", HeaderRequestID)
			h.Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
			h.Set("Access-Control-Max-Age", "600")
		}

		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}

		c.Next()
	}
}
