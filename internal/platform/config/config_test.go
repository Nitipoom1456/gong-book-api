package config

import (
	"os"
	"testing"
)

func TestDevRoutes(t *testing.T) {
	for _, test := range []struct {
		name  string
		env   map[string]string
		mount bool
	}{
		{"unset environment counts as production", map[string]string{"DEV_TOKEN": "secret"}, false},
		{"empty environment", map[string]string{"APP_ENV": "", "DEV_TOKEN": "secret"}, false},
		{"production", map[string]string{"APP_ENV": "production", "DEV_TOKEN": "secret"}, false},
		{"staging without a token", map[string]string{"APP_ENV": "staging"}, false},
		{"staging", map[string]string{"APP_ENV": "staging", "DEV_TOKEN": "secret"}, true},
		{"development", map[string]string{"APP_ENV": "development", "DEV_TOKEN": "secret"}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			clearEnvironment(t)
			t.Setenv("DATABASE_URL", "postgres://localhost/gong")
			for key, value := range test.env {
				t.Setenv(key, value)
			}
			config, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			if config.DevRoutes() != test.mount {
				t.Errorf("DevRoutes() = %v, want %v", config.DevRoutes(), test.mount)
			}
		})
	}
}

func TestLoadRejects(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"a missing database":      {"DATABASE_URL": ""},
		"an unknown environment":  {"DATABASE_URL": "postgres://localhost/gong", "APP_ENV": "prod"},
		"a port that is too high": {"DATABASE_URL": "postgres://localhost/gong", "PORT": "70000"},
	} {
		t.Run(name, func(t *testing.T) {
			clearEnvironment(t)
			for key, value := range env {
				t.Setenv(key, value)
			}
			if _, err := Load(); err == nil {
				t.Error("Load() succeeded")
			}
		})
	}
}

func clearEnvironment(t *testing.T) {
	t.Helper()
	for _, key := range []string{"APP_ENV", "PORT", "DATABASE_URL", "DEV_TOKEN", "TRUSTED_PROXIES", "OTEL_EXPORTER_OTLP_ENDPOINT"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
}
