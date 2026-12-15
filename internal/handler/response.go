package handler

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"plain/api/internal/middleware"
	"plain/api/internal/model"
)

func writeError(c *gin.Context, logger *slog.Logger, err error) {
	status, payload := model.MapError(err)
	if status >= http.StatusInternalServerError && logger != nil {
		logger.ErrorContext(
			c.Request.Context(),
			"internal server error",
			slog.String("request_id", middleware.RequestIDFromContext(c.Request.Context())),
			slog.String("error", err.Error()),
		)
	}
	c.JSON(status, payload)
}

func requireAuthenticatedUserID(c *gin.Context, logger *slog.Logger) (string, bool) {
	userID, ok := middleware.UserIDFromContext(c.Request.Context())
	if !ok {
		writeError(c, logger, model.NewUnauthorizedError("Sesi tidak valid. Silakan masuk kembali."))
		return "", false
	}
	return userID, true
}
