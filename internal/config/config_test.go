package config

import (
	"log/slog"
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := load(env(map[string]string{"DATABASE_URL": "postgresql://app:pw@db:5432/app"}))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Port != 8080 || cfg.Addr() != ":8080" {
		t.Errorf("port = %d, addr = %q", cfg.Port, cfg.Addr())
	}
	if cfg.Env != "development" {
		t.Errorf("env = %q", cfg.Env)
	}
	if cfg.LogLevel != slog.LevelInfo {
		t.Errorf("log level = %v", cfg.LogLevel)
	}
	if cfg.APIToken != "" {
		t.Errorf("api token should default to empty")
	}
}

func TestLoadOverrides(t *testing.T) {
	cfg, err := load(env(map[string]string{
		"DATABASE_URL":    "postgresql://app:pw@db:5432/app",
		"PORT":            "9090",
		"APP_ENV":         "staging",
		"LOG_LEVEL":       "debug",
		"API_TOKEN":       " secret \n",
		"PUBLIC_BASE_URL": "http://demo-app.example.test/",
	}))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Port != 9090 || cfg.Env != "staging" || cfg.LogLevel != slog.LevelDebug {
		t.Errorf("unexpected config: %+v", cfg)
	}
	if cfg.APIToken != "secret" {
		t.Errorf("api token = %q, want trimmed value", cfg.APIToken)
	}
	if cfg.PublicBaseURL != "http://demo-app.example.test" {
		t.Errorf("base url = %q", cfg.PublicBaseURL)
	}
}

func TestLoadErrors(t *testing.T) {
	_, err := load(env(map[string]string{"PORT": "http", "LOG_LEVEL": "loud"}))
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{"DATABASE_URL", "PORT", "LOG_LEVEL"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
}
