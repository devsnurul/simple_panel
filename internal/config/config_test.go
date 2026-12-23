package config

import (
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadDefaultsAreSafe(t *testing.T) {
	c, err := Load(env(map[string]string{"SIMPLEPANEL_DATABASE_URL": "postgres://x"}))
	if err != nil {
		t.Fatal(err)
	}
	if !c.CookieSecure || c.ListenAddr != "127.0.0.1:8080" || len(c.TrustedProxies) != 0 {
		t.Errorf("unsafe defaults: %+v", c)
	}
}

func TestLoadReportsEveryProblem(t *testing.T) {
	_, err := Load(env(map[string]string{
		"SIMPLEPANEL_TRUSTED_PROXIES":      "nonsense",
		"SIMPLEPANEL_COOKIE_SECURE":        "maybe",
		"SIMPLEPANEL_SECRET_KEY":           "c2VjcmV0LXZhbHVl",
		"SIMPLEPANEL_PUBLIC_URL":           "http://panel.example.com",
		"SIMPLEPANEL_LOG_LEVEL":            "loud",
		"SIMPLEPANEL_AUDIT_RETENTION_DAYS": "0",
	}))
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, name := range []string{"DATABASE_URL", "TRUSTED_PROXIES", "COOKIE_SECURE", "PUBLIC_URL", "SECRET_KEY", "LOG_LEVEL", "AUDIT_RETENTION_DAYS"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error does not mention %s: %v", name, err)
		}
	}
}
