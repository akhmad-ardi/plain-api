package handler_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"plain/api/internal/handler"
)

func TestSetRefreshCookie(t *testing.T) {
	t.Run("production sets Secure flag", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler.SetRefreshCookie(rec, "raw-refresh-token", true)

		cookies := rec.Result().Cookies()
		require.Len(t, cookies, 1)
		c := cookies[0]
		require.Equal(t, handler.RefreshCookieName, c.Name)
		require.Equal(t, "raw-refresh-token", c.Value)
		require.Equal(t, "/api/v1/auth", c.Path)
		require.Equal(t, 604800, c.MaxAge)
		require.True(t, c.HttpOnly)
		require.True(t, c.Secure)
		require.Equal(t, http.SameSiteLaxMode, c.SameSite)
	})

	t.Run("development allows non-Secure HTTP", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler.SetRefreshCookie(rec, "raw-refresh-token", false)

		cookies := rec.Result().Cookies()
		require.Len(t, cookies, 1)
		c := cookies[0]
		require.False(t, c.Secure)
		require.True(t, c.HttpOnly)
		require.Equal(t, http.SameSiteLaxMode, c.SameSite)
	})
}

func TestClearRefreshCookie(t *testing.T) {
	rec := httptest.NewRecorder()
	handler.ClearRefreshCookie(rec, true)

	rawHeader := rec.Header().Get("Set-Cookie")
	require.Contains(t, rawHeader, "plain_refresh_token=;")
	require.Contains(t, rawHeader, "Path=/api/v1/auth")
	require.Contains(t, rawHeader, "Max-Age=0")
	require.Contains(t, rawHeader, "HttpOnly")
	require.Contains(t, rawHeader, "Secure")
	require.Contains(t, rawHeader, "SameSite=Lax")
}
