package webui

import (
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestHandler(t *testing.T) {
	h := handler(fstest.MapFS{
		"index.html":           {Data: []byte(`<script src="/a.js" async=""></script><script>alert(1)</script>`)},
		"login.html":           {Data: []byte("login")},
		"login/data.txt":       {Data: []byte("x")},
		"404.html":             {Data: []byte("missing")},
		"_next/static/a-1.css": {Data: []byte("a{}")},
	})
	for _, c := range []struct {
		path, body, cache string
		status            int
	}{
		{"/", "alert", "no-cache", 200},
		{"/login", "login", "no-cache", 200},
		{"/_next/static/a-1.css", "a{}", "immutable", 200},
		{"/_next/static/", "missing", "no-cache", 404},
		{"/../secret", "missing", "no-cache", 404},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", c.path, nil))
		if w.Code != c.status || !strings.Contains(w.Body.String(), c.body) || !strings.Contains(w.Header().Get("Cache-Control"), c.cache) {
			t.Errorf("%s: got %d %q %v", c.path, w.Code, w.Body, w.Header())
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	// echo -n 'alert(1)' | openssl dgst -sha256 -binary | base64
	csp := w.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self' 'sha256-bhHHL3z2vDgxUt0W3dWQOrprscmda2Y5pLsLg4GF+pI=';") {
		t.Errorf("unexpected policy: %s", csp)
	}
}
