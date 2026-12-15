package lib

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const (
	// AccessTokenTTL defines the 15-minute access token lifetime mandated by docs/API_Contract.md.
	AccessTokenTTL = 15 * time.Minute
	// AccessTokenExpiresIn is the access token lifetime in seconds exposed in auth payloads.
	AccessTokenExpiresIn = 900
	// RefreshTokenTTL defines the 7-day refresh token lifetime mandated by docs/API_Contract.md.
	RefreshTokenTTL     = 7 * 24 * time.Hour
	refreshTokenByteLen = 32
)

// TokenManager issues and verifies JWT access tokens and opaque refresh tokens.
type TokenManager struct {
	jwtSecret []byte
	now       func() time.Time
}

// NewTokenManager constructs a TokenManager backed by the system clock.
func NewTokenManager(jwtSecret string) *TokenManager {
	return NewTokenManagerWithClock(jwtSecret, time.Now)
}

// NewTokenManagerWithClock constructs a TokenManager with an injectable clock for deterministic tests.
func NewTokenManagerWithClock(jwtSecret string, now func() time.Time) *TokenManager {
	if now == nil {
		now = time.Now
	}
	return &TokenManager{
		jwtSecret: []byte(jwtSecret),
		now:       now,
	}
}

// Now returns the current time from the token manager's configured clock.
func (m *TokenManager) Now() time.Time {
	return m.now()
}

// GenerateAccessToken signs an HS256 JWT access token valid for 15 minutes.
func (m *TokenManager) GenerateAccessToken(userID string) (string, int, error) {
	if len(m.jwtSecret) == 0 {
		return "", 0, errors.New("jwt secret cannot be empty")
	}

	parsedUserID, err := uuid.Parse(userID)
	if err != nil {
		return "", 0, fmt.Errorf("invalid user id: %w", err)
	}

	issuedAt := m.now().UTC()
	claims := jwt.RegisteredClaims{
		ID:        uuid.NewString(),
		Subject:   parsedUserID.String(),
		IssuedAt:  jwt.NewNumericDate(issuedAt),
		ExpiresAt: jwt.NewNumericDate(issuedAt.Add(AccessTokenTTL)),
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(m.jwtSecret)
	if err != nil {
		return "", 0, fmt.Errorf("sign access token: %w", err)
	}

	return signed, AccessTokenExpiresIn, nil
}

// VerifyAccessToken validates an HS256 JWT access token and returns the authenticated user UUID.
func (m *TokenManager) VerifyAccessToken(tokenString string) (string, error) {
	if tokenString == "" {
		return "", errors.New("access token cannot be empty")
	}

	claims := &jwt.RegisteredClaims{}
	token, err := jwt.ParseWithClaims(
		tokenString,
		claims,
		func(*jwt.Token) (any, error) {
			return m.jwtSecret, nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithTimeFunc(m.now),
	)
	if err != nil || token == nil || !token.Valid {
		return "", errors.New("invalid access token")
	}

	parsedUserID, err := uuid.Parse(claims.Subject)
	if err != nil {
		return "", errors.New("invalid token subject")
	}

	return parsedUserID.String(), nil
}

// GenerateRefreshToken creates a cryptographically random opaque refresh token, its SHA-256 hex digest, and expiry timestamp.
func (m *TokenManager) GenerateRefreshToken() (rawToken, tokenHash string, expiresAt time.Time, err error) {
	buf := make([]byte, refreshTokenByteLen)
	if _, err = rand.Read(buf); err != nil {
		return "", "", time.Time{}, fmt.Errorf("generate refresh token: %w", err)
	}

	rawToken = base64.RawURLEncoding.EncodeToString(buf)
	tokenHash = HashRefreshToken(rawToken)
	expiresAt = m.now().UTC().Add(RefreshTokenTTL)
	return rawToken, tokenHash, expiresAt, nil
}

// HashRefreshToken computes the SHA-256 hex digest stored in refresh_tokens.token_hash.
func HashRefreshToken(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}
