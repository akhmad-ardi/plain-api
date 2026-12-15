package middleware

import (
	"context"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// HeaderRequestID is the HTTP header carrying the correlation request ID.
const HeaderRequestID = "X-Request-Id"

type requestIDContextKey struct{}

// WithRequestID returns a derived context carrying the given request ID.
func WithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDContextKey{}, requestID)
}

// RequestIDFromContext extracts the request ID stored in ctx, or returns an empty string.
func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, ok := ctx.Value(requestIDContextKey{}).(string)
	if !ok {
		return ""
	}
	return v
}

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
		c.Request = c.Request.WithContext(WithRequestID(c.Request.Context(), reqID))
		c.Next()
	}
}
