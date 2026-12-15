package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"plain/api/internal/lib"
	"plain/api/internal/model"
)

const unauthorizedSessionMessage = "Sesi tidak valid. Silakan masuk kembali."

type userIDContextKey struct{}

// WithUserID returns a derived context carrying the authenticated user ID.
func WithUserID(ctx context.Context, userID string) context.Context {
	return context.WithValue(ctx, userIDContextKey{}, userID)
}

// UserIDFromContext extracts the authenticated user ID stored in ctx.
func UserIDFromContext(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	userID, ok := ctx.Value(userIDContextKey{}).(string)
	if !ok || userID == "" {
		return "", false
	}
	return userID, true
}

// JWTAuth validates the HS256 Bearer access token and injects the authenticated user ID into the request context.
func JWTAuth(jwtSecret string) gin.HandlerFunc {
	tokens := lib.NewTokenManager(jwtSecret)

	return func(c *gin.Context) {
		tokenString, ok := extractBearerToken(c.GetHeader("Authorization"))
		if !ok {
			abortUnauthorized(c)
			return
		}

		userID, err := tokens.VerifyAccessToken(tokenString)
		if err != nil {
			abortUnauthorized(c)
			return
		}

		c.Request = c.Request.WithContext(WithUserID(c.Request.Context(), userID))
		c.Next()
	}
}

func extractBearerToken(header string) (string, bool) {
	parts := strings.Fields(header)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" {
		return "", false
	}
	return parts[1], true
}

func abortUnauthorized(c *gin.Context) {
	c.AbortWithStatusJSON(
		http.StatusUnauthorized,
		model.NewErrorResponse(model.ErrCodeUnauthorized, unauthorizedSessionMessage),
	)
}
