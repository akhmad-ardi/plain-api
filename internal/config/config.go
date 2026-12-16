package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

const (
	defaultPort     = "8080"
	defaultAppEnv   = "development"
	minJWTSecretLen = 32
	minValidPort    = 1
	maxValidPort    = 65535
)

// Config holds validated runtime configuration loaded from environment variables.
type Config struct {
	DatabaseURL   string
	JWTSecret     string
	AllowedOrigin string
	Port          string
	AppEnv        string
}

// Load loads optional .env files via godotenv (ignoring missing files) and validates configuration from OS environment variables.
func Load(envFiles ...string) (Config, error) {
	if err := godotenv.Load(envFiles...); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Config{}, fmt.Errorf("load env file: %w", err)
	}

	cfg := Config{
		DatabaseURL:   strings.TrimSpace(os.Getenv("DATABASE_URL")),
		JWTSecret:     strings.TrimSpace(os.Getenv("JWT_SECRET")),
		AllowedOrigin: strings.TrimRight(strings.TrimSpace(os.Getenv("ALLOWED_ORIGIN")), "/"),
		Port:          strings.TrimSpace(os.Getenv("PORT")),
		AppEnv:        strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV"))),
	}

	if cfg.Port == "" {
		cfg.Port = defaultPort
	}
	if cfg.AppEnv == "" {
		cfg.AppEnv = defaultAppEnv
	}

	if err := cfg.validate(); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

// IsProduction reports whether the application runs in the production environment.
func (c Config) IsProduction() bool {
	return c.AppEnv == "production"
}

// Addr returns the TCP listen address formatted for http.Server.
func (c Config) Addr() string {
	return ":" + c.Port
}

func (c Config) validate() error {
	if c.DatabaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}

	if len(c.JWTSecret) < minJWTSecretLen {
		return fmt.Errorf("JWT_SECRET must be at least %d characters", minJWTSecretLen)
	}

	if err := validateAllowedOrigin(c.AllowedOrigin); err != nil {
		return err
	}

	portNum, err := strconv.Atoi(c.Port)
	if err != nil || portNum < minValidPort || portNum > maxValidPort {
		return fmt.Errorf("PORT must be an integer between %d and %d", minValidPort, maxValidPort)
	}

	switch c.AppEnv {
	case "development", "staging", "production", "test":
	default:
		return errors.New("APP_ENV must be one of development, staging, production, or test")
	}

	return nil
}

func validateAllowedOrigin(raw string) error {
	if raw == "" {
		return errors.New("ALLOWED_ORIGIN is required")
	}

	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return errors.New("ALLOWED_ORIGIN must be a valid http or https origin")
	}

	return nil
}
