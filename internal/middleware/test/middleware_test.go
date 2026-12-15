package middleware_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"plain/api/internal/middleware"
	"plain/api/internal/model"
)

const testJWTSecret = "test-jwt-secret-key-at-least-32-bytes"

func init() {
	gin.SetMode(gin.TestMode)
}

func decodeErrorEnvelope(t *testing.T, body []byte) model.ErrorResponse {
	t.Helper()
	var env model.ErrorResponse
	require.NoError(t, json.Unmarshal(body, &env))
	return env
}

func signToken(t *testing.T, secret string, method jwt.SigningMethod, claims jwt.Claims) string {
	t.Helper()
	tok := jwt.NewWithClaims(method, claims)
	signed, err := tok.SignedString([]byte(secret))
	require.NoError(t, err)
	return signed
}

func TestRequestID_GeneratesAndForwardsUUID(t *testing.T) {
	r := gin.New()
	r.Use(middleware.RequestID())

	var ctxReqID string
	r.GET("/ping", func(c *gin.Context) {
		ctxReqID = middleware.RequestIDFromContext(c.Request.Context())
		c.Status(http.StatusOK)
	})

	t.Run("generates valid UUID when header absent", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/ping", nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		hdrID := rec.Header().Get(middleware.HeaderRequestID)
		_, err := uuid.Parse(hdrID)
		require.NoError(t, err)
		require.Equal(t, hdrID, ctxReqID)
	})

	t.Run("replaces invalid header with fresh UUID", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/ping", nil)
		req.Header.Set(middleware.HeaderRequestID, "not-a-uuid")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		hdrID := rec.Header().Get(middleware.HeaderRequestID)
		require.NotEqual(t, "not-a-uuid", hdrID)
		_, err := uuid.Parse(hdrID)
		require.NoError(t, err)
	})

	t.Run("preserves valid incoming UUID", func(t *testing.T) {
		incoming := "550e8400-e29b-41d4-a716-446655440000"
		req := httptest.NewRequest(http.MethodGet, "/ping", nil)
		req.Header.Set(middleware.HeaderRequestID, incoming)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		require.Equal(t, incoming, rec.Header().Get(middleware.HeaderRequestID))
		require.Equal(t, incoming, ctxReqID)
	})
}

func TestLogger_StructuredJSONWithoutSecrets(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	r := gin.New()
	r.Use(middleware.RequestID(), middleware.Logger(logger))
	r.POST("/api/v1/auth/login", func(c *gin.Context) {
		c.Status(http.StatusUnauthorized)
	})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(`{"password":"super-secret-password"}`))
	req.Header.Set("Authorization", "Bearer top-secret-bearer")
	req.Header.Set("Cookie", "plain_refresh_token=top-secret-cookie")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusUnauthorized, rec.Code)

	logOutput := buf.String()
	require.NotContains(t, logOutput, "super-secret-password")
	require.NotContains(t, logOutput, "top-secret-bearer")
	require.NotContains(t, logOutput, "top-secret-cookie")

	var entry map[string]any
	require.NoError(t, json.Unmarshal(buf.Bytes(), &entry))
	require.Equal(t, "WARN", entry["level"])
	require.Equal(t, "http request", entry["msg"])
	require.Equal(t, "POST", entry["method"])
	require.Equal(t, "/api/v1/auth/login", entry["path"])
	require.Equal(t, float64(401), entry["status"])
	require.Equal(t, rec.Header().Get(middleware.HeaderRequestID), entry["request_id"])
}

func TestRecovery_ReturnsUniform500(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	r := gin.New()
	r.Use(middleware.RequestID(), middleware.Recovery(logger))
	r.GET("/boom", func(*gin.Context) {
		panic("database credential exploded")
	})

	req := httptest.NewRequest(http.MethodGet, "/boom", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.NotEmpty(t, rec.Header().Get(middleware.HeaderRequestID))
	require.NotContains(t, rec.Body.String(), "database credential")

	env := decodeErrorEnvelope(t, rec.Body.Bytes())
	require.Equal(t, model.ErrCodeInternal, env.Error.Code)
	require.Equal(t, model.DefaultInternalErrorMessage, env.Error.Message)
	require.Contains(t, buf.String(), "panic recovered")
}

func TestCORS_StrictOrigin(t *testing.T) {
	r := gin.New()
	r.Use(middleware.CORS("https://app.plain.id/"))
	r.GET("/api/v1/projects", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	t.Run("allows configured origin preflight", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodOptions, "/api/v1/projects", nil)
		req.Header.Set("Origin", "https://app.plain.id")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		require.Equal(t, http.StatusNoContent, rec.Code)
		require.Equal(t, "https://app.plain.id", rec.Header().Get("Access-Control-Allow-Origin"))
		require.Equal(t, "true", rec.Header().Get("Access-Control-Allow-Credentials"))
		require.Contains(t, rec.Header().Get("Access-Control-Expose-Headers"), middleware.HeaderRequestID)
		require.Contains(t, rec.Header().Values("Vary"), "Origin")
	})

	t.Run("blocks unconfigured origin headers", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
		req.Header.Set("Origin", "https://evil.example.com")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		require.Empty(t, rec.Header().Get("Access-Control-Allow-Origin"))
		require.Empty(t, rec.Header().Get("Access-Control-Allow-Credentials"))
		require.Contains(t, rec.Header().Values("Vary"), "Origin")
	})
}

func TestJWTAuth_Validation(t *testing.T) {
	r := gin.New()
	r.Use(middleware.JWTAuth(testJWTSecret))
	r.GET("/protected", func(c *gin.Context) {
		userID, ok := middleware.UserIDFromContext(c.Request.Context())
		require.True(t, ok)
		c.JSON(http.StatusOK, gin.H{"user_id": userID})
	})

	validUserID := "11111111-1111-4111-8111-111111111111"

	t.Run("accepts valid HS256 token", func(t *testing.T) {
		tok := signToken(t, testJWTSecret, jwt.SigningMethodHS256, jwt.RegisteredClaims{
			Subject:   validUserID,
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(15 * time.Minute)),
		})

		req := httptest.NewRequest(http.MethodGet, "/protected", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		var body map[string]string
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		require.Equal(t, validUserID, body["user_id"])
	})

	invalidCases := []struct {
		name   string
		header string
	}{
		{name: "missing header", header: ""},
		{name: "wrong scheme", header: "Basic dXNlcjpwYXNz"},
		{name: "malformed token", header: "Bearer not-a-jwt"},
		{
			name: "expired token",
			header: "Bearer " + signToken(t, testJWTSecret, jwt.SigningMethodHS256, jwt.RegisteredClaims{
				Subject:   validUserID,
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(-1 * time.Minute)),
			}),
		},
		{
			name: "wrong secret",
			header: "Bearer " + signToken(t, "different-secret-key-at-least-32-bytes", jwt.SigningMethodHS256, jwt.RegisteredClaims{
				Subject:   validUserID,
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(15 * time.Minute)),
			}),
		},
		{
			name: "disallowed HS512 algorithm",
			header: "Bearer " + signToken(t, testJWTSecret, jwt.SigningMethodHS512, jwt.RegisteredClaims{
				Subject:   validUserID,
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(15 * time.Minute)),
			}),
		},
		{
			name: "non-UUID subject",
			header: "Bearer " + signToken(t, testJWTSecret, jwt.SigningMethodHS256, jwt.RegisteredClaims{
				Subject:   "user-123",
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(15 * time.Minute)),
			}),
		},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/protected", nil)
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			require.Equal(t, http.StatusUnauthorized, rec.Code)
			env := decodeErrorEnvelope(t, rec.Body.Bytes())
			require.Equal(t, model.ErrCodeUnauthorized, env.Error.Code)
			require.Equal(t, "Sesi tidak valid. Silakan masuk kembali.", env.Error.Message)
		})
	}
}

func TestRateLimiter_PerIPAndWindowReset(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		now = now.Add(d)
	}

	limiter := middleware.NewRateLimiterWithClock(10, time.Minute, clock)

	r := gin.New()
	r.POST("/api/v1/auth/login", limiter.Middleware(), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	doLogin := func(ip string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", io.NopCloser(bytes.NewReader(nil)))
		req.RemoteAddr = ip + ":12345"
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}

	for i := 0; i < 10; i++ {
		rec := doLogin("192.0.2.10")
		require.Equal(t, http.StatusOK, rec.Code)
	}

	blocked := doLogin("192.0.2.10")
	require.Equal(t, http.StatusTooManyRequests, blocked.Code)
	env := decodeErrorEnvelope(t, blocked.Body.Bytes())
	require.Equal(t, model.ErrCodeRateLimited, env.Error.Code)
	require.Equal(t, "Terlalu banyak percobaan masuk. Coba lagi dalam satu menit.", env.Error.Message)

	// Different IP remains unaffected.
	otherIP := doLogin("192.0.2.20")
	require.Equal(t, http.StatusOK, otherIP.Code)

	// After window passes, limit resets.
	advance(61 * time.Second)
	afterReset := doLogin("192.0.2.10")
	require.Equal(t, http.StatusOK, afterReset.Code)
}

func TestRateLimiter_ConcurrentSafety(t *testing.T) {
	limiter := middleware.NewRateLimiter(10, time.Minute)
	var allowed atomic.Int32
	var wg sync.WaitGroup

	for i := 0; i < 25; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if limiter.Allow("198.51.100.1") {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()

	require.Equal(t, int32(10), allowed.Load())
}
