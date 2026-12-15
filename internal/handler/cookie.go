package handler

import "net/http"

const (
	// RefreshCookieName is the httpOnly cookie carrying the refresh token.
	RefreshCookieName = "plain_refresh_token"
	// RefreshCookiePath scopes the refresh cookie strictly to auth endpoints.
	RefreshCookiePath = "/api/v1/auth"
	// RefreshCookieMaxAge is 7 days in seconds as mandated by docs/API_Contract.md.
	RefreshCookieMaxAge = 604800
)

// SetRefreshCookie attaches the rotated plain_refresh_token cookie to the HTTP response.
func SetRefreshCookie(w http.ResponseWriter, token string, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     RefreshCookieName,
		Value:    token,
		Path:     RefreshCookiePath,
		MaxAge:   RefreshCookieMaxAge,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearRefreshCookie expires the plain_refresh_token cookie immediately.
func ClearRefreshCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     RefreshCookieName,
		Value:    "",
		Path:     RefreshCookiePath,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}
