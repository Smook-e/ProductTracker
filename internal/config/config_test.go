package config

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"DATABASE_URL": "postgres://u:p@localhost/db",
		"REDIS_URL":    "redis://localhost:6379/0",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != ":8000" || cfg.Algorithm != "HS256" {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
	if cfg.TokenTTL != 30*time.Minute || cfg.CacheTTL != 5*time.Minute {
		t.Errorf("unexpected TTLs: token %v, cache %v", cfg.TokenTTL, cfg.CacheTTL)
	}
	if !slices.Equal(cfg.CORSOrigins, defaultOrigins) {
		t.Errorf("unexpected origins: %v", cfg.CORSOrigins)
	}
}

func TestLoadCORSOrigins(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"DATABASE_URL": "postgres://localhost/db",
		"REDIS_URL":    "redis://localhost:6379",
		"CORS_ORIGINS": "https://a.example, https://b.example,",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"https://a.example", "https://b.example"}
	if !slices.Equal(cfg.CORSOrigins, want) {
		t.Errorf("got %v, want %v", cfg.CORSOrigins, want)
	}
}

func TestLoadErrors(t *testing.T) {
	tests := map[string]struct {
		vars map[string]string
		want string
	}{
		"missing database": {map[string]string{"REDIS_URL": "redis://x"}, "DATABASE_URL is required"},
		"missing redis":    {map[string]string{"DATABASE_URL": "postgres://x"}, "REDIS_URL is required"},
		"sqlalchemy url": {
			map[string]string{"DATABASE_URL": "postgresql+psycopg2://x", "REDIS_URL": "redis://x"},
			"SQLAlchemy",
		},
		"bad ttl": {
			map[string]string{"DATABASE_URL": "postgres://x", "REDIS_URL": "redis://x", "ACCESS_TOKEN_EXPIRE_MINUTES": "-1"},
			"ACCESS_TOKEN_EXPIRE_MINUTES",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Load(env(tc.vars))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("got error %v, want one containing %q", err, tc.want)
			}
		})
	}
}
