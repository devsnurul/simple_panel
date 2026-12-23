package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/devsnurul/simple_panel/internal/agentproto"
	"github.com/devsnurul/simple_panel/internal/config"
	"github.com/devsnurul/simple_panel/internal/database/dbtest"
	"github.com/devsnurul/simple_panel/internal/identity"
	"github.com/devsnurul/simple_panel/internal/maintenance"
	"github.com/devsnurul/simple_panel/internal/mcpgateway"
	"github.com/devsnurul/simple_panel/internal/secret"
	"github.com/devsnurul/simple_panel/internal/servers"
	"github.com/devsnurul/simple_panel/internal/tasks"
)

type client struct {
	t      *testing.T
	h      http.Handler
	cookie *http.Cookie
}

func (c *client) do(method, path, body string, headers ...string) *httptest.ResponseRecorder {
	c.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	if c.cookie != nil {
		r.AddCookie(c.cookie)
	}
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, r)
	return w
}

func (c *client) expect(status int, method, path, body string, headers ...string) string {
	c.t.Helper()
	w := c.do(method, path, body, headers...)
	if w.Code != status {
		c.t.Errorf("%s %s: got %d, want %d: %s", method, path, w.Code, status, w.Body)
	}
	return w.Body.String()
}

func (c *client) login(email, password string) {
	c.t.Helper()
	w := c.do("POST", "/api/v1/auth/login", `{"email":"`+email+`","password":"`+password+`"}`)
	if w.Code != 200 {
		c.t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	c.cookie = w.Result().Cookies()[0]
}

func setup(t *testing.T) (*Server, *client) {
	t.Parallel()
	pool := dbtest.New(t)
	secrets, err := secret.NewBox(make([]byte, secret.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	users := identity.NewService(pool, secrets)
	log := slog.New(slog.DiscardHandler)
	fleet := servers.NewService(pool, log)
	t.Cleanup(fleet.Close)
	ai := mcpgateway.New(pool, fleet, log, "https://panel.example.com", fetchClientDocument)
	var queue *tasks.Queue
	queue = tasks.NewQueue(pool, log, map[string]tasks.Kind{
		maintenance.CleanupKind:           maintenance.Cleanup(pool, users, fleet, ai, func() *tasks.Queue { return queue }, time.Hour),
		agentproto.RotateCredentials.Name: fleet.Rotation(),
	})
	s := &Server{Config: config.Config{CookieSecure: true}, Pool: pool, Users: users, Tasks: queue, Fleet: fleet, AI: ai, Log: log, Web: http.NotFoundHandler()}
	c := &client{t: t, h: s.Handler()}
	password, err := users.CreateOwner(context.Background(), "owner@example.com", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	c.login("owner@example.com", password)
	return s, c
}

func TestSessionCookieIsHardened(t *testing.T) {
	_, c := setup(t)
	if k := c.cookie; k.Name != "__Host-simplepanel" || !k.HttpOnly || !k.Secure || k.SameSite != http.SameSiteStrictMode || k.Path != "/" {
		t.Errorf("weak cookie: %+v", k)
	}
	c.expect(204, "POST", "/api/v1/auth/logout", "")
	c.expect(401, "GET", "/api/v1/auth/me", "")
}

// Every role is tried against every route, so a new route cannot be left open.
func TestAuthorizationMatrix(t *testing.T) {
	s, owner := setup(t)
	anonymous := &client{t: t, h: owner.h}
	const password = "a long test password"
	clients := map[identity.Role]*client{identity.Owner: owner}
	for _, role := range []identity.Role{identity.Admin, identity.Developer, identity.Operator, identity.Viewer} {
		email := string(role) + "@example.com"
		owner.expect(201, "POST", "/api/v1/users", `{"email":"`+email+`","name":"x","password":"`+password+`","role":"`+string(role)+`"}`)
		clients[role] = &client{t: t, h: owner.h}
		clients[role].login(email, password)
	}
	for _, rt := range s.routes() {
		if rt.access == public || strings.HasSuffix(rt.pattern, "/logout") {
			continue
		}
		method, path, _ := strings.Cut(rt.pattern, " ")
		path = strings.NewReplacer("{id}", "999999", "{name}", "nothing").Replace(path)
		anonymous.expect(401, method, path, "{}")
		for role, c := range clients {
			allowed := rt.access == signedIn || role.Can(rt.access)
			if code := c.do(method, path, "{}").Code; (code != 403) != allowed || code == 401 || code >= 500 {
				t.Errorf("%s as %s: got %d, allowed=%v", rt.pattern, role, code, allowed)
			}
		}
	}
}

func TestInputHandling(t *testing.T) {
	_, c := setup(t)
	const users = "/api/v1/users"
	c.expect(400, "POST", users, `{"unknown":1}`)
	c.expect(400, "POST", users, `{} {}`)
	c.expect(400, "POST", users, `{"name":"`+strings.Repeat("a", maxBody)+`"}`)
	c.expect(415, "POST", users, `{}`, "Content-Type", "text/plain")
	if body := c.expect(422, "POST", users, `{}`); !strings.Contains(body, `"password":`) {
		t.Errorf("field errors missing: %s", body)
	}
	c.expect(400, "PATCH", users+"/abc", `{}`)
	c.expect(400, "GET", users+"?limit=0", "")
	c.expect(400, "GET", users+"?cursor=x", "")
	c.expect(404, "GET", "/api/v1/nothing", "")
	c.expect(422, "POST", "/api/v1/auth/password", `{"password":"wrong","new_password":"a long test password"}`)
}

func TestCrossOriginWritesAreRejected(t *testing.T) {
	_, c := setup(t)
	c.expect(403, "POST", "/api/v1/maintenance/cleanup", "", "Sec-Fetch-Site", "cross-site")
	c.expect(403, "POST", "/api/v1/maintenance/cleanup", "", "Origin", "https://evil.example")
	c.expect(201, "POST", "/api/v1/maintenance/cleanup", "", "Sec-Fetch-Site", "same-origin")
}

func TestLoginRateLimit(t *testing.T) {
	_, c := setup(t)
	body := `{"email":"victim@example.com","password":"guess"}`
	for range 10 {
		c.expect(401, "POST", "/api/v1/auth/login", body)
	}
	c.expect(429, "POST", "/api/v1/auth/login", body)
}

func TestPagination(t *testing.T) {
	_, c := setup(t)
	for range 2 {
		c.expect(201, "POST", "/api/v1/maintenance/cleanup", "")
	}
	var p struct {
		Data []tasks.Task `json:"data"`
		Next string       `json:"next_cursor"`
	}
	json.Unmarshal([]byte(c.expect(200, "GET", "/api/v1/tasks?limit=1", "")), &p)
	if len(p.Data) != 1 || p.Next == "" {
		t.Fatalf("first page: %+v", p)
	}
	first := p.Data[0].ID
	path := "/api/v1/tasks?limit=1&cursor=" + p.Next
	p.Next = ""
	json.Unmarshal([]byte(c.expect(200, "GET", path, "")), &p)
	if len(p.Data) != 1 || p.Data[0].ID >= first || p.Next != "" {
		t.Errorf("second page: %+v", p)
	}
}

func TestCleanupTaskRuns(t *testing.T) {
	s, c := setup(t)
	if _, err := s.Pool.Exec(context.Background(), `INSERT INTO audit_logs (action, target_type, created_at) VALUES ('old', 'x', now() - interval '2 hours')`); err != nil {
		t.Fatal(err)
	}
	c.expect(201, "POST", "/api/v1/maintenance/cleanup", "")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Tasks.Work(ctx, 1); close(done) }()
	defer func() { cancel(); <-done }()
	var body string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if body = c.expect(200, "GET", "/api/v1/tasks/1", ""); strings.Contains(body, `"succeeded"`) {
			break
		}
	}
	if !strings.Contains(body, "Removed 1 audit entries") {
		t.Errorf("unexpected result: %s", body)
	}
}

func TestClientIP(t *testing.T) {
	proxies := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	for _, c := range []struct{ peer, forwarded, want string }{
		{"203.0.113.9:1", "1.2.3.4", "203.0.113.9"},
		{"10.0.0.1:1", "1.2.3.4", "1.2.3.4"},
		{"10.0.0.1:1", "6.6.6.6, 1.2.3.4, 10.0.0.2", "1.2.3.4"},
		{"10.0.0.1:1", "garbage", "10.0.0.1"},
		{"10.0.0.1:1", "", "10.0.0.1"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.peer
		r.Header.Set("X-Forwarded-For", c.forwarded)
		if got := clientIP(r, proxies).String(); got != c.want {
			t.Errorf("%+v: got %s", c, got)
		}
	}
}

func TestOpenAPIMatchesRoutes(t *testing.T) {
	var doc struct {
		Paths map[string]map[string]any `json:"paths"`
	}
	if err := json.Unmarshal(openAPI, &doc); err != nil {
		t.Fatal(err)
	}
	documented := 0
	for _, methods := range doc.Paths {
		documented += len(methods)
	}
	routes := (&Server{}).routes()
	for _, rt := range routes {
		method, path, _ := strings.Cut(rt.pattern, " ")
		if doc.Paths[path][strings.ToLower(method)] == nil {
			t.Errorf("%s is not documented", rt.pattern)
		}
	}
	if documented != len(routes) {
		t.Errorf("%d operations documented, %d routes exist", documented, len(routes))
	}
}
