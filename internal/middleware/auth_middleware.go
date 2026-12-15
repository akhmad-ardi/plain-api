package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"plain/api/internal/lib"
	"plain/api/internal/model"
)

const unauthorizedSessionMessage = "Sesi tidak valid. Silakan masuk kembali."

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

		c.Request = c.Request.WithContext(lib.WithUserID(c.Request.Context(), userID))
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
