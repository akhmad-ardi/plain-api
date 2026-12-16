package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"plain/api/internal/config"
)

const validJWTSecret = "abcdefghijklmnopqrstuvwxyz123456"

var configEnvKeys = []string{
	"DATABASE_URL",
	"JWT_SECRET",
	"ALLOWED_ORIGIN",
	"PORT",
	"APP_ENV",
}

func clearConfigEnv(t *testing.T) {
	t.Helper()
	for _, key := range configEnvKeys {
		// t.Setenv snapshots the pre-test state for restoration before unsetting.
		t.Setenv(key, "")
		require.NoError(t, os.Unsetenv(key))
	}
}

func writeEnvFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func setupTempEnvDir(t *testing.T, content string) {
	t.Helper()
	clearConfigEnv(t)
	dir := t.TempDir()
	writeEnvFile(t, dir, ".env", content)
	t.Chdir(dir)
}

func TestLoad_Success(t *testing.T) {
	setupTempEnvDir(t, ""+
		"DATABASE_URL=postgres://plain:plain@localhost:5432/plain?sslmode=disable\n"+
		"JWT_SECRET="+validJWTSecret+"\n"+
		"ALLOWED_ORIGIN=http://localhost:5173\n"+
		"PORT=9090\n"+
		"APP_ENV=production\n")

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
	setupTempEnvDir(t, ""+
		"DATABASE_URL=postgres://plain:plain@localhost:5432/plain?sslmode=disable\n"+
		"JWT_SECRET="+validJWTSecret+"\n"+
		"ALLOWED_ORIGIN=https://plain.app/\n")

	cfg, err := config.Load()
	require.NoError(t, err)
	require.Equal(t, "8080", cfg.Port)
	require.Equal(t, "development", cfg.AppEnv)
	require.Equal(t, "https://plain.app", cfg.AllowedOrigin)
	require.False(t, cfg.IsProduction())
	require.Equal(t, ":8080", cfg.Addr())
}

func TestLoad_ExplicitEnvFile(t *testing.T) {
	clearConfigEnv(t)
	dir := t.TempDir()
	customPath := writeEnvFile(t, dir, ".env.prod", ""+
		"DATABASE_URL=postgres://plain:plain@db:5432/plain?sslmode=require\n"+
		"JWT_SECRET="+validJWTSecret+"\n"+
		"ALLOWED_ORIGIN=https://app.plain.id\n"+
		"PORT=8443\n"+
		"APP_ENV=production\n")

	cfg, err := config.Load(customPath)
	require.NoError(t, err)
	require.Equal(t, "postgres://plain:plain@db:5432/plain?sslmode=require", cfg.DatabaseURL)
	require.Equal(t, "https://app.plain.id", cfg.AllowedOrigin)
	require.Equal(t, "8443", cfg.Port)
	require.True(t, cfg.IsProduction())
}

func TestLoad_MissingDotEnvFallsBackToOSEnv(t *testing.T) {
	t.Run("loads from OS environment when .env is absent", func(t *testing.T) {
		clearConfigEnv(t)
		t.Chdir(t.TempDir())
		t.Setenv("DATABASE_URL", "postgres://plain:plain@railway:5432/plain?sslmode=require")
		t.Setenv("JWT_SECRET", validJWTSecret)
		t.Setenv("ALLOWED_ORIGIN", "https://plain.app")
		t.Setenv("PORT", "8080")
		t.Setenv("APP_ENV", "production")

		cfg, err := config.Load()
		require.NoError(t, err)
		require.Equal(t, "postgres://plain:plain@railway:5432/plain?sslmode=require", cfg.DatabaseURL)
		require.Equal(t, validJWTSecret, cfg.JWTSecret)
		require.Equal(t, "https://plain.app", cfg.AllowedOrigin)
		require.True(t, cfg.IsProduction())
	})

	t.Run("returns validation error when both .env and OS env are missing", func(t *testing.T) {
		clearConfigEnv(t)
		t.Chdir(t.TempDir())

		_, err := config.Load()
		require.Error(t, err)
		require.Contains(t, err.Error(), "DATABASE_URL is required")
	})
}

func TestLoad_MalformedDotEnvReturnsError(t *testing.T) {
	setupTempEnvDir(t, "JWT_SECRET=\"unterminated\n")

	_, err := config.Load()
	require.Error(t, err)
}

func TestLoad_ValidationErrors(t *testing.T) {
	cases := []struct {
		name    string
		content string
		errPart string
	}{
		{
			name: "missing DATABASE_URL",
			content: "DATABASE_URL=   \n" +
				"JWT_SECRET=" + validJWTSecret + "\n" +
				"ALLOWED_ORIGIN=http://localhost:5173\n",
			errPart: "DATABASE_URL",
		},
		{
			name: "short JWT_SECRET",
			content: "DATABASE_URL=postgres://plain:plain@localhost:5432/plain?sslmode=disable\n" +
				"JWT_SECRET=terlalu-pendek\n" +
				"ALLOWED_ORIGIN=http://localhost:5173\n",
			errPart: "JWT_SECRET",
		},
		{
			name: "missing ALLOWED_ORIGIN",
			content: "DATABASE_URL=postgres://plain:plain@localhost:5432/plain?sslmode=disable\n" +
				"JWT_SECRET=" + validJWTSecret + "\n",
			errPart: "ALLOWED_ORIGIN",
		},
		{
			name: "invalid ALLOWED_ORIGIN scheme",
			content: "DATABASE_URL=postgres://plain:plain@localhost:5432/plain?sslmode=disable\n" +
				"JWT_SECRET=" + validJWTSecret + "\n" +
				"ALLOWED_ORIGIN=ftp://localhost:5173\n",
			errPart: "ALLOWED_ORIGIN",
		},
		{
			name: "non-numeric PORT",
			content: "DATABASE_URL=postgres://plain:plain@localhost:5432/plain?sslmode=disable\n" +
				"JWT_SECRET=" + validJWTSecret + "\n" +
				"ALLOWED_ORIGIN=http://localhost:5173\n" +
				"PORT=abc\n",
			errPart: "PORT",
		},
		{
			name: "out-of-range PORT",
			content: "DATABASE_URL=postgres://plain:plain@localhost:5432/plain?sslmode=disable\n" +
				"JWT_SECRET=" + validJWTSecret + "\n" +
				"ALLOWED_ORIGIN=http://localhost:5173\n" +
				"PORT=70000\n",
			errPart: "PORT",
		},
		{
			name: "invalid APP_ENV",
			content: "DATABASE_URL=postgres://plain:plain@localhost:5432/plain?sslmode=disable\n" +
				"JWT_SECRET=" + validJWTSecret + "\n" +
				"ALLOWED_ORIGIN=http://localhost:5173\n" +
				"APP_ENV=local\n",
			errPart: "APP_ENV",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setupTempEnvDir(t, tc.content)

			_, err := config.Load()
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.errPart)
		})
	}
}
