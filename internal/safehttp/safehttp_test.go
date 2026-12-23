package safehttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestPublic(t *testing.T) {
	for ip, want := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1111": true,
		"127.0.0.1": false, "10.1.2.3": false, "192.168.1.1": false, "172.16.0.1": false, "169.254.169.254": false,
		"100.64.0.1": false, "0.0.0.0": false, "255.255.255.255": false, "224.0.0.1": false,
		"::1": false, "::": false, "fe80::1": false, "fd00::1": false, "::ffff:127.0.0.1": false, "64:ff9b::7f00:1": false,
	} {
		if got := public(netip.MustParseAddr(ip)); got != want {
			t.Errorf("%s: got %v", ip, got)
		}
	}
}

func TestGetRefusesLocalAndOddAddresses(t *testing.T) {
	s := httptest.NewTLSServer(http.NotFoundHandler())
	defer s.Close()
	for _, u := range []string{s.URL, "http://example.com/", "https://user@example.com/", "file:///etc/passwd", "https://example.com:8443/"} {
		if _, err := Get(context.Background(), u, 10); err == nil {
			t.Errorf("%s was fetched", u)
		}
	}
	if _, err := Get(context.Background(), "https://localhost/", 10); !errors.Is(err, errNotPublic) {
		t.Errorf("a name for a local address: %v", err)
	}
}
