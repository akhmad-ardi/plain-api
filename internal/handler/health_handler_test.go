package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"plain/api/internal/handler"
)

type stubPinger struct {
	err error
}

func (s stubPinger) Ping(context.Context) error {
	return s.err
}

func setupHealthRouter(db handler.DBPinger) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	h := handler.NewHealthHandler(db, logger)
	r.GET("/api/v1/healthz", h.Check)
	return r
}

func TestHealthHandler_OK(t *testing.T) {
	r := setupHealthRouter(stubPinger{})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/healthz", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)

	var body map[string]string
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, map[string]string{
		"status":   "ok",
		"database": "ok",
	}, body)
}

func TestHealthHandler_DatabaseUnavailable(t *testing.T) {
	r := setupHealthRouter(stubPinger{err: errors.New("dial tcp 127.0.0.1:5432: connection refused")})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/healthz", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.NotContains(t, rec.Body.String(), "connection refused")

	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, "internal_error", body.Error.Code)
	require.Equal(t, "Koneksi database tidak tersedia", body.Error.Message)
}
