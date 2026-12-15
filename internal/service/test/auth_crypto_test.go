package service_test

import (
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"

	"plain/api/internal/service"
)

const testJWTSecret = "test-jwt-secret-key-at-least-32-bytes"

func TestArgon2Hasher_HashAndVerify(t *testing.T) {
	hasher := service.NewArgon2Hasher()
	password := "katasandi-aman-123"

	hash1, err := hasher.Hash(password)
	require.NoError(t, err)
	require.Contains(t, hash1, "$argon2id$v=19$m=65536,t=3,p=4$")

	hash2, err := hasher.Hash(password)
	require.NoError(t, err)
	require.NotEqual(t, hash1, hash2, "random salt must yield unique hashes")

	ok, err := hasher.Verify(password, hash1)
	require.NoError(t, err)
	require.True(t, ok)

	wrong, err := hasher.Verify("katasandi-salah", hash1)
	require.NoError(t, err)
	require.False(t, wrong)

	emptyPass, err := hasher.Verify("", hash1)
	require.NoError(t, err)
	require.False(t, emptyPass)
}

func TestArgon2Hasher_InvalidInputs(t *testing.T) {
	hasher := service.NewArgon2Hasher()

	_, err := hasher.Hash("")
	require.Error(t, err)

	invalidHashes := []string{
		"not-a-phc-hash",
		"$bcrypt$v=19$m=65536,t=3,p=4$c2FsdA$aGFzaA",
		"$argon2id$v=99$m=65536,t=3,p=4$c2FsdA$aGFzaA",
		"$argon2id$v=19$m=65536,t=3$c2FsdA$aGFzaA",
		"$argon2id$v=19$m=65536,t=3,p=999$c2FsdA$aGFzaA",
		"$argon2id$v=19$m=65536,t=3,p=4$!!!$aGFzaA",
		"$argon2id$v=19$m=65536,t=3,p=4$c2FsdA$!!!",
	}

	for _, encoded := range invalidHashes {
		ok, err := hasher.Verify("password-123", encoded)
		require.Error(t, err)
		require.False(t, ok)
	}
}

func TestTokenManager_AccessTokenLifecycle(t *testing.T) {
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

	mgr := service.NewTokenManagerWithClock(testJWTSecret, clock)
	userID := "11111111-1111-4111-8111-111111111111"

	tokenStr, expiresIn, err := mgr.GenerateAccessToken(userID)
	require.NoError(t, err)
	require.Equal(t, 900, expiresIn)
	require.NotEmpty(t, tokenStr)

	gotUserID, err := mgr.VerifyAccessToken(tokenStr)
	require.NoError(t, err)
	require.Equal(t, userID, gotUserID)

	// Reject token signed with a different secret or algorithm.
	otherMgr := service.NewTokenManagerWithClock("another-secret-key-at-least-32-bytes", clock)
	_, err = otherMgr.VerifyAccessToken(tokenStr)
	require.Error(t, err)

	hs512Token, err := jwt.NewWithClaims(jwt.SigningMethodHS512, jwt.RegisteredClaims{
		Subject:   userID,
		ExpiresAt: jwt.NewNumericDate(now.Add(15 * time.Minute)),
	}).SignedString([]byte(testJWTSecret))
	require.NoError(t, err)
	_, err = mgr.VerifyAccessToken(hs512Token)
	require.Error(t, err)

	// Advance past 15-minute access token TTL.
	advance(16 * time.Minute)
	_, err = mgr.VerifyAccessToken(tokenStr)
	require.Error(t, err)
}

func TestTokenManager_AccessTokenValidationErrors(t *testing.T) {
	emptySecretMgr := service.NewTokenManager("")
	_, _, err := emptySecretMgr.GenerateAccessToken("11111111-1111-4111-8111-111111111111")
	require.Error(t, err)

	mgr := service.NewTokenManager(testJWTSecret)
	_, _, err = mgr.GenerateAccessToken("not-a-uuid")
	require.Error(t, err)

	_, err = mgr.VerifyAccessToken("")
	require.Error(t, err)

	nonUUIDSub, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject:   "non-uuid-sub",
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(5 * time.Minute)),
	}).SignedString([]byte(testJWTSecret))
	require.NoError(t, err)
	_, err = mgr.VerifyAccessToken(nonUUIDSub)
	require.Error(t, err)
}

func TestTokenManager_RefreshTokenGenerationAndHash(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	mgr := service.NewTokenManagerWithClock(testJWTSecret, func() time.Time { return now })

	raw1, hash1, exp1, err := mgr.GenerateRefreshToken()
	require.NoError(t, err)
	require.NotEmpty(t, raw1)
	require.NotEqual(t, raw1, hash1)
	require.Len(t, hash1, 64) // SHA-256 hex digest length
	require.Equal(t, now.Add(7*24*time.Hour), exp1)
	require.Equal(t, hash1, service.HashRefreshToken(raw1))

	raw2, hash2, _, err := mgr.GenerateRefreshToken()
	require.NoError(t, err)
	require.NotEqual(t, raw1, raw2)
	require.NotEqual(t, hash1, hash2)
}
