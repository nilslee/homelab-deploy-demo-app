// Package config reads the app settings from environment variables.
//
// On the homelab platform, score.yaml sets the defaults and each environment in
// homelab-deploy overrides them by name. DATABASE_URL and API_TOKEN come from the
// connection Secrets that the platform creates for the "db" and "api-token" resources.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
)

// Config holds the runtime settings of the app.
type Config struct {
	// Port is the TCP port of the HTTP server. score.yaml probes 8080.
	Port int
	// DatabaseURL is the Postgres connection URI (postgresql://user:pass@host:5432/db).
	DatabaseURL string
	// APIToken protects the write endpoints of the JSON API. Empty disables them.
	APIToken string
	// Env is the name of the environment, shown in the UI (development, staging, production).
	Env string
	// PublicBaseURL is the external URL of the app, shown in the UI and the API.
	PublicBaseURL string
	// LogLevel is the minimum level of the JSON logs.
	LogLevel slog.Level
}

// Load reads Config from the environment and validates it.
func Load() (Config, error) {
	return load(os.Getenv)
}

func load(getenv func(string) string) (Config, error) {
	cfg := Config{
		Port:          8080,
		DatabaseURL:   strings.TrimSpace(getenv("DATABASE_URL")),
		APIToken:      strings.TrimSpace(getenv("API_TOKEN")),
		Env:           valueOr(getenv("APP_ENV"), "development"),
		PublicBaseURL: strings.TrimRight(strings.TrimSpace(getenv("PUBLIC_BASE_URL")), "/"),
		LogLevel:      slog.LevelInfo,
	}

	var errs []error

	if v := strings.TrimSpace(getenv("PORT")); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil || p < 1 || p > 65535 {
			errs = append(errs, fmt.Errorf("PORT: %q is not a valid port", v))
		} else {
			cfg.Port = p
		}
	}

	if cfg.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL: required"))
	}

	if v := strings.TrimSpace(getenv("LOG_LEVEL")); v != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(v)); err != nil {
			errs = append(errs, fmt.Errorf("LOG_LEVEL: %q is not one of debug, info, warn, error", v))
		}
	}

	return cfg, errors.Join(errs...)
}

// Addr is the listen address of the HTTP server.
func (c Config) Addr() string {
	return ":" + strconv.Itoa(c.Port)
}

func valueOr(v, def string) string {
	if v = strings.TrimSpace(v); v != "" {
		return v
	}
	return def
}
