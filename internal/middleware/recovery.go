package middleware

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"plain/api/internal/lib"
	"plain/api/internal/model"
)

// Recovery catches panics in HTTP handlers, logs the error internally, and returns a uniform 500 JSON error.
func Recovery(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if rec := recover(); rec != nil {
				if logger != nil {
					logger.ErrorContext(
						c.Request.Context(),
						"panic recovered",
						slog.String("request_id", lib.RequestIDFromContext(c.Request.Context())),
						slog.Any("panic", rec),
					)
				}

				c.AbortWithStatusJSON(
					http.StatusInternalServerError,
					model.NewErrorResponse(model.ErrCodeInternal, model.DefaultInternalErrorMessage),
				)
			}
		}()

		c.Next()
	}
}
