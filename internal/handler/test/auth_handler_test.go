package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"plain/api/internal/handler"
	"plain/api/internal/lib"
	"plain/api/internal/model"
	"plain/api/internal/service"
)

type mockAuthService struct {
	mock.Mock
}

func (m *mockAuthService) Register(ctx context.Context, email, password string) (service.AuthResult, error) {
	args := m.Called(ctx, email, password)
	return args.Get(0).(service.AuthResult), args.Error(1)
}

func (m *mockAuthService) Login(ctx context.Context, email, password string) (service.AuthResult, error) {
	args := m.Called(ctx, email, password)
	return args.Get(0).(service.AuthResult), args.Error(1)
}

func (m *mockAuthService) Refresh(ctx context.Context, rawRefreshToken string) (service.AuthResult, error) {
	args := m.Called(ctx, rawRefreshToken)
	return args.Get(0).(service.AuthResult), args.Error(1)
}

func (m *mockAuthService) Logout(ctx context.Context, rawRefreshToken string) error {
	args := m.Called(ctx, rawRefreshToken)
	return args.Error(0)
}

func setupAuthRouter(svc handler.AuthService, cookieSecure bool) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	h := handler.NewAuthHandler(svc, logger, cookieSecure)

	auth := r.Group("/api/v1/auth")
	auth.POST("/register", h.Register)
	auth.POST("/login", h.Login)
	auth.POST("/refresh", h.Refresh)
	auth.POST("/logout", h.Logout)
	return r
}

func TestAuthHandler_Register(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	sampleRes := service.AuthResult{
		AccessToken:  "jwt-access-token",
		ExpiresIn:    900,
		RefreshToken: "raw-refresh-token",
		User: model.User{
			ID:        "11111111-1111-4111-8111-111111111111",
			Email:     "ardi@plain.app",
			CreatedAt: now,
		},
	}

	t.Run("201 Created sets cookie and returns session", func(t *testing.T) {
		svc := &mockAuthService{}
		svc.On("Register", mock.Anything, "ardi@plain.app", "katasandi-aman-123").Return(sampleRes, nil).Once()

		r := setupAuthRouter(svc, true)
		req := httptest.NewRequest(
			http.MethodPost,
			"/api/v1/auth/register",
			bytes.NewBufferString(`{"email":"ardi@plain.app","password":"katasandi-aman-123"}`),
		)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		require.Equal(t, http.StatusCreated, rec.Code)
		require.Contains(t, rec.Header().Get("Set-Cookie"), "plain_refresh_token=raw-refresh-token")
		require.Contains(t, rec.Header().Get("Set-Cookie"), "HttpOnly")
		require.Contains(t, rec.Header().Get("Set-Cookie"), "Secure")

		var body map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		require.Equal(t, "jwt-access-token", body["access_token"])
		require.Equal(t, float64(900), body["expires_in"])
		svc.AssertExpectations(t)
	})

	t.Run("400 validation_failed on invalid JSON", func(t *testing.T) {
		r := setupAuthRouter(&mockAuthService{}, false)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewBufferString(`{invalid`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		require.Equal(t, http.StatusBadRequest, rec.Code)
		var env model.ErrorResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &env))
		require.Equal(t, model.ErrCodeValidation, env.Error.Code)
	})

	t.Run("409 conflict on duplicate email", func(t *testing.T) {
		svc := &mockAuthService{}
		svc.On("Register", mock.Anything, "ardi@plain.app", "katasandi-aman-123").
			Return(service.AuthResult{}, model.NewConflictError("Email sudah terdaftar")).Once()

		r := setupAuthRouter(svc, false)
		req := httptest.NewRequest(
			http.MethodPost,
			"/api/v1/auth/register",
			bytes.NewBufferString(`{"email":"ardi@plain.app","password":"katasandi-aman-123"}`),
		)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		require.Equal(t, http.StatusConflict, rec.Code)
		var env model.ErrorResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &env))
		require.Equal(t, model.ErrCodeConflict, env.Error.Code)
		require.Equal(t, "Email sudah terdaftar", env.Error.Message)
	})
}

func TestAuthHandler_LoginRefreshLogout(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	sampleRes := service.AuthResult{
		AccessToken:  "jwt-access-token",
		ExpiresIn:    900,
		RefreshToken: "rotated-refresh-token",
		User: model.User{
			ID:        "11111111-1111-4111-8111-111111111111",
			Email:     "ardi@plain.app",
			CreatedAt: now,
		},
	}

	t.Run("login 200 OK", func(t *testing.T) {
		svc := &mockAuthService{}
		svc.On("Login", mock.Anything, "ardi@plain.app", "katasandi-aman-123").Return(sampleRes, nil).Once()

		r := setupAuthRouter(svc, false)
		req := httptest.NewRequest(
			http.MethodPost,
			"/api/v1/auth/login",
			bytes.NewBufferString(`{"email":"ardi@plain.app","password":"katasandi-aman-123"}`),
		)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		require.Contains(t, rec.Header().Get("Set-Cookie"), "plain_refresh_token=rotated-refresh-token")
		svc.AssertExpectations(t)
	})

	t.Run("refresh 200 OK rotates cookie", func(t *testing.T) {
		svc := &mockAuthService{}
		svc.On("Refresh", mock.Anything, "old-cookie-token").Return(sampleRes, nil).Once()

		r := setupAuthRouter(svc, true)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", nil)
		req.AddCookie(&http.Cookie{Name: lib.RefreshCookieName, Value: "old-cookie-token"})
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		require.Contains(t, rec.Header().Get("Set-Cookie"), "plain_refresh_token=rotated-refresh-token")
		svc.AssertExpectations(t)
	})

	t.Run("refresh 401 when cookie missing", func(t *testing.T) {
		svc := &mockAuthService{}
		svc.On("Refresh", mock.Anything, "").
			Return(service.AuthResult{}, model.NewUnauthorizedError("Sesi telah berakhir. Silakan masuk kembali.")).Once()

		r := setupAuthRouter(svc, false)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		require.Equal(t, http.StatusUnauthorized, rec.Code)
		svc.AssertExpectations(t)
	})

	t.Run("logout 204 No Content clears cookie", func(t *testing.T) {
		svc := &mockAuthService{}
		svc.On("Logout", mock.Anything, "old-cookie-token").Return(nil).Once()

		r := setupAuthRouter(svc, true)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
		req.AddCookie(&http.Cookie{Name: lib.RefreshCookieName, Value: "old-cookie-token"})
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		require.Equal(t, http.StatusNoContent, rec.Code)
		require.Empty(t, rec.Body.String())
		require.Contains(t, rec.Header().Get("Set-Cookie"), "plain_refresh_token=;")
		require.Contains(t, rec.Header().Get("Set-Cookie"), "Max-Age=0")
		svc.AssertExpectations(t)
	})
}
