package handler

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"plain/api/internal/model"
)

const healthPingTimeout = 3 * time.Second

// DBPinger checks database reachability. *pgxpool.Pool satisfies this interface.
type DBPinger interface {
	Ping(ctx context.Context) error
}

// HealthHandler serves the public API and database health check endpoint.
type HealthHandler struct {
	db     DBPinger
	logger *slog.Logger
}

// NewHealthHandler constructs a HealthHandler with the given database pinger and logger.
func NewHealthHandler(db DBPinger, logger *slog.Logger) *HealthHandler {
	return &HealthHandler{
		db:     db,
		logger: logger,
	}
}

// Check handles GET /api/v1/healthz.
func (h *HealthHandler) Check(c *gin.Context) {
	if h.db == nil {
		h.respondUnavailable(c, "database pinger is nil")
		return
	}

	pingCtx, cancel := context.WithTimeout(c.Request.Context(), healthPingTimeout)
	defer cancel()

	if err := h.db.Ping(pingCtx); err != nil {
		h.respondUnavailable(c, err.Error())
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status":   "ok",
		"database": "ok",
	})
}

func (h *HealthHandler) respondUnavailable(c *gin.Context, reason string) {
	if h.logger != nil {
		h.logger.ErrorContext(c.Request.Context(), "health check database ping failed", slog.String("error", reason))
	}

	c.JSON(http.StatusServiceUnavailable, model.NewErrorResponse(
		model.ErrCodeInternal,
		"Koneksi database tidak tersedia",
	))
}
