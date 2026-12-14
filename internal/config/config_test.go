package config_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"plain/api/internal/config"
)

const validJWTSecret = "abcdefghijklmnopqrstuvwxyz123456"

func setValidEnv(t *testing.T) {
	t.Helper()
	t.Setenv("DATABASE_URL", "postgres://plain:plain@localhost:5432/plain?sslmode=disable")
	t.Setenv("JWT_SECRET", validJWTSecret)
	t.Setenv("ALLOWED_ORIGIN", "http://localhost:5173")
	t.Setenv("PORT", "9090")
	t.Setenv("APP_ENV", "production")
}

func TestLoad_Success(t *testing.T) {
	setValidEnv(t)

	cfg, err := config.Load()
	require.NoError(t, err)
	require.Equal(t, "postgres://plain:plain@localhost:5432/plain?sslmode=disable", cfg.DatabaseURL)
	require.Equal(t, validJWTSecret, cfg.JWTSecret)
	require.Equal(t, "http://localhost:5173", cfg.AllowedOrigin)
	require.Equal(t, "9090", cfg.Port)
	require.Equal(t, "production", cfg.AppEnv)
	require.True(t, cfg.IsProduction())
	require.Equal(t, ":9090", cfg.Addr())
}

func TestLoad_Defaults(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://plain:plain@localhost:5432/plain?sslmode=disable")
	t.Setenv("JWT_SECRET", validJWTSecret)
	t.Setenv("ALLOWED_ORIGIN", "https://plain.app/")
	t.Setenv("PORT", "")
	t.Setenv("APP_ENV", "")

	cfg, err := config.Load()
	require.NoError(t, err)
	require.Equal(t, "8080", cfg.Port)
	require.Equal(t, "development", cfg.AppEnv)
	require.Equal(t, "https://plain.app", cfg.AllowedOrigin)
	require.False(t, cfg.IsProduction())
	require.Equal(t, ":8080", cfg.Addr())
}

func TestLoad_ValidationErrors(t *testing.T) {
	cases := []struct {
		name     string
		override func(t *testing.T)
		errPart  string
	}{
		{
			name: "missing DATABASE_URL",
			override: func(t *testing.T) {
				t.Setenv("DATABASE_URL", "   ")
			},
			errPart: "DATABASE_URL",
		},
		{
			name: "short JWT_SECRET",
			override: func(t *testing.T) {
				t.Setenv("JWT_SECRET", "terlalu-pendek")
			},
			errPart: "JWT_SECRET",
		},
		{
			name: "missing ALLOWED_ORIGIN",
			override: func(t *testing.T) {
				t.Setenv("ALLOWED_ORIGIN", "")
			},
			errPart: "ALLOWED_ORIGIN",
		},
		{
			name: "invalid ALLOWED_ORIGIN scheme",
			override: func(t *testing.T) {
				t.Setenv("ALLOWED_ORIGIN", "ftp://localhost:5173")
			},
			errPart: "ALLOWED_ORIGIN",
		},
		{
			name: "non-numeric PORT",
			override: func(t *testing.T) {
				t.Setenv("PORT", "abc")
			},
			errPart: "PORT",
		},
		{
			name: "out-of-range PORT",
			override: func(t *testing.T) {
				t.Setenv("PORT", "70000")
			},
			errPart: "PORT",
		},
		{
			name: "invalid APP_ENV",
			override: func(t *testing.T) {
				t.Setenv("APP_ENV", "local")
			},
			errPart: "APP_ENV",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setValidEnv(t)
			tc.override(t)

			_, err := config.Load()
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.errPart)
		})
	}
}
