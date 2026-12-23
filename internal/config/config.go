// Package config reads the control plane configuration from the environment.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/devsnurul/simple_panel/internal/secret"
)

type Config struct {
	DatabaseURL    string
	ListenAddr     string
	SecretKey      []byte // encrypts stored secrets; empty when not configured
	PublicURL      string // without a trailing slash; empty when unknown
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
	if raw := get("SECRET_KEY", ""); raw != "" {
		key, err := base64.StdEncoding.DecodeString(raw)
		if err != nil || len(key) != secret.KeySize {
			fail("SECRET_KEY", errors.New("must be 32 random bytes in base64, for example from: openssl rand -base64 32"))
		}
		c.SecretKey = key
	}
	if raw := get("PUBLIC_URL", ""); raw != "" {
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" || u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" ||
			(u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1"))) {
			fail("PUBLIC_URL", errors.New("must look like https://panel.example.com; http is allowed only for localhost"))
		} else {
			c.PublicURL = u.Scheme + "://" + strings.ToLower(u.Host)
		}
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
