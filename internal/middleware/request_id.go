package middleware

import (
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"plain/api/internal/lib"
)

// HeaderRequestID is the HTTP header carrying the correlation request ID.
const HeaderRequestID = "X-Request-Id"

// RequestID ensures every request has a valid UUID v4 correlation ID in both context and response headers.
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		reqID := c.GetHeader(HeaderRequestID)
		if parsed, err := uuid.Parse(reqID); err == nil {
			reqID = parsed.String()
		} else {
			reqID = uuid.NewString()
		}

		c.Header(HeaderRequestID, reqID)
		c.Request = c.Request.WithContext(lib.WithRequestID(c.Request.Context(), reqID))
		c.Next()
	}
}
