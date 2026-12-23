// Package config reads the control plane configuration from the environment.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	DatabaseURL    string
	ListenAddr     string
	TrustedProxies []netip.Prefix
	CookieSecure   bool
	LogLevel       slog.Level
	AuditRetention time.Duration
}

// Load reads configuration using getenv and reports every problem at once.
func Load(getenv func(string) string) (Config, error) {
	get := func(name, fallback string) string {
		if v := strings.TrimSpace(getenv("SIMPLEPANEL_" + name)); v != "" {
			return v
		}
		return fallback
	}
	var errs []error
	fail := func(name string, err error) {
		errs = append(errs, fmt.Errorf("SIMPLEPANEL_%s: %w", name, err))
	}

	c := Config{
		DatabaseURL: get("DATABASE_URL", ""),
		ListenAddr:  get("LISTEN_ADDR", "127.0.0.1:8080"),
	}
	if c.DatabaseURL == "" {
		fail("DATABASE_URL", errors.New("is required"))
	}
	for _, s := range strings.Split(get("TRUSTED_PROXIES", ""), ",") {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		p, err := netip.ParsePrefix(s)
		if err != nil {
			fail("TRUSTED_PROXIES", err)
			continue
		}
		c.TrustedProxies = append(c.TrustedProxies, p)
	}
	var err error
	if c.CookieSecure, err = strconv.ParseBool(get("COOKIE_SECURE", "true")); err != nil {
		fail("COOKIE_SECURE", errors.New("must be true or false"))
	}
	if err := c.LogLevel.UnmarshalText([]byte(get("LOG_LEVEL", "info"))); err != nil {
		fail("LOG_LEVEL", errors.New("must be debug, info, warn or error"))
	}
	days, err := strconv.Atoi(get("AUDIT_RETENTION_DAYS", "365"))
	if err != nil || days < 1 || days > 36500 {
		fail("AUDIT_RETENTION_DAYS", errors.New("must be between 1 and 36500"))
	}
	c.AuditRetention = time.Duration(days) * 24 * time.Hour
	return c, errors.Join(errs...)
}
