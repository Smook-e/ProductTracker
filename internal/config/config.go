// Package config reads the service settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Config holds the settings shared by the API, worker and scheduler.
type Config struct {
	HTTPAddr    string
	DatabaseURL string
	RedisURL    string
	SecretKey   string
	Algorithm   string
	TokenTTL    time.Duration
	CacheTTL    time.Duration
	CORSOrigins []string
}

var defaultOrigins = []string{
	"http://localhost.tiangolo.com",
	"https://localhost.tiangolo.com",
	"http://localhost",
	"http://localhost:8080",
}

// Load builds a Config using getenv, which is normally os.Getenv.
func Load(getenv func(string) string) (Config, error) {
	get := func(key, fallback string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return fallback
	}

	cfg := Config{
		HTTPAddr:    get("HTTP_ADDR", ":8000"),
		DatabaseURL: get("DATABASE_URL", ""),
		RedisURL:    get("REDIS_URL", ""),
		SecretKey:   get("SECRET_KEY", ""),
		Algorithm:   get("ALGORITHM", "HS256"),
		CORSOrigins: defaultOrigins,
	}

	var errs []error
	if cfg.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	} else if scheme, _, _ := strings.Cut(cfg.DatabaseURL, "://"); strings.Contains(scheme, "+") {
		errs = append(errs, fmt.Errorf("DATABASE_URL must start with postgres://, not the SQLAlchemy form %s://", scheme))
	}
	if cfg.RedisURL == "" {
		errs = append(errs, errors.New("REDIS_URL is required"))
	}

	positive := func(key string, fallback int, unit time.Duration) time.Duration {
		n, err := strconv.Atoi(get(key, strconv.Itoa(fallback)))
		if err != nil || n <= 0 {
			errs = append(errs, fmt.Errorf("%s must be a positive integer", key))
		}
		return time.Duration(n) * unit
	}
	cfg.TokenTTL = positive("ACCESS_TOKEN_EXPIRE_MINUTES", 30, time.Minute)
	cfg.CacheTTL = positive("PRODUCT_CACHE_TTL_SECONDS", 300, time.Second)

	if v := get("CORS_ORIGINS", ""); v != "" {
		cfg.CORSOrigins = nil
		for _, origin := range strings.Split(v, ",") {
			if origin = strings.TrimSpace(origin); origin != "" {
				cfg.CORSOrigins = append(cfg.CORSOrigins, origin)
			}
		}
	}

	return cfg, errors.Join(errs...)
}
