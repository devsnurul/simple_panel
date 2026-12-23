package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/devsnurul/simple_panel/internal/mcpgateway"
	"github.com/devsnurul/simple_panel/internal/servers"
)

// These tests connect with the official SDK's own client, including its OAuth
// flow. A test plays the person at the browser through the panel's API.

const (
	panelURL = "https://panel.example.com"
	callback = "http://localhost:4000/callback"
	verifier = "a-code-verifier-that-is-long-enough-to-be-valid"
	document = "https://ai.example.com/client.json"
)

func fetchClientDocument(_ context.Context, u string) ([]byte, error) {
	switch u {
	case document:
		return []byte(`{"client_id":"` + document + `","client_name":"Documented AI","redirect_uris":["` + callback + `"]}`), nil
	case "https://evil.example/client.json": // claims to be someone else
		return []byte(`{"client_id":"` + document + `","client_name":"Fake","redirect_uris":["https://evil.example/"]}`), nil
	}
	return nil, errors.New("unreachable")
}

// panelTransport serves requests in process and remembers the last tokens.
type panelTransport struct {
	h      http.Handler
	bearer string
	tokens struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
	}
}

func (p *panelTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if r.Body == nil {
		r.Body = http.NoBody
	}
	r.RemoteAddr = "192.0.2.1:1234"
	r.RequestURI = r.URL.RequestURI()
	if p.bearer != "" {
		r.Header.Set("Authorization", "Bearer "+p.bearer)
	}
	w := httptest.NewRecorder()
	p.h.ServeHTTP(w, r)
	resp := w.Result()
	if r.URL.Path == mcpgateway.TokenPath {
		body, _ := io.ReadAll(resp.Body)
		json.Unmarshal(body, &p.tokens)
		resp.Body = io.NopCloser(strings.NewReader(string(body)))
	}
	return resp, nil
}

type aiClient struct {
	*mcp.ClientSession
	*panelTransport
}

func authorizationJSON(q url.Values) string {
	m := map[string]string{}
	for _, k := range []string{"response_type", "client_id", "redirect_uri", "state", "resource", "code_challenge", "code_challenge_method"} {
		m[k] = q.Get(k)
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// decide answers an authorization request and returns the redirect's parameters.
func (c *client) decide(q url.Values, approve bool, serverIDs string) url.Values {
	c.t.Helper()
	v := parse[map[string]string](c.t, c.expect(200, "POST", "/api/v1/ai/authorization",
		fmt.Sprintf(`{"request":%s,"approve":%v,"server_ids":%s}`, authorizationJSON(q), approve, serverIDs)))
	u, err := url.Parse(v["redirect_url"])
	if err != nil || !strings.HasPrefix(v["redirect_url"], callback+"?") {
		c.t.Fatalf("redirect: %v", v)
	}
	return u.Query()
}

// connectAI runs discovery, registration, consent and token exchange.
func connectAI(t *testing.T, user *client, serverIDs string, documented bool) *aiClient {
	t.Helper()
	transport := &panelTransport{h: user.h}
	asked := false
	config := &auth.AuthorizationCodeHandlerConfig{
		RedirectURL: callback, Client: &http.Client{Transport: transport},
		AuthorizationCodeFetcher: func(_ context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
			if asked {
				return nil, errors.New("access ended")
			}
			asked = true
			u, _ := url.Parse(args.URL)
			if u.Path != mcpgateway.AuthorizePath {
				t.Errorf("sent to %s", args.URL)
			}
			consent := parse[mcpgateway.Consent](t, user.expect(200, "POST", "/api/v1/ai/authorization/check", authorizationJSON(u.Query())))
			if !consent.Local || len(consent.Tools) == 0 || (consent.VerifiedHost != "") != documented {
				t.Errorf("consent: %+v", consent)
			}
			q := user.decide(u.Query(), true, serverIDs)
			return &auth.AuthorizationResult{Code: q.Get("code"), State: q.Get("state"), Iss: q.Get("iss")}, nil
		},
	}
	if documented {
		config.ClientIDMetadataDocumentConfig = &auth.ClientIDMetadataDocumentConfig{URL: document}
	} else {
		config.DynamicClientRegistrationConfig = &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
			ClientName: "Test AI", RedirectURIs: []string{callback}, TokenEndpointAuthMethod: "none"}}
	}
	handler, err := auth.NewAuthorizationCodeHandler(config)
	if err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(context.Background(),
		&mcp.StreamableClientTransport{Endpoint: panelURL + mcpgateway.Path, HTTPClient: &http.Client{Transport: transport}, OAuthHandler: handler}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { session.Close() })
	return &aiClient{session, transport}
}

func (a *aiClient) call(t *testing.T, tool string, args map[string]any) (text string, failed bool) {
	t.Helper()
	r, err := a.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return err.Error(), true
	}
	if len(r.Content) == 0 {
		t.Fatalf("%s: empty result", tool)
	}
	return r.Content[0].(*mcp.TextContent).Text, r.IsError
}

func (a *aiClient) toolNames(t *testing.T) (names []string) {
	t.Helper()
	r, err := a.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range r.Tools {
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint || tool.OutputSchema == nil {
			t.Errorf("%s is described incompletely", tool.Name)
		}
		names = append(names, tool.Name)
	}
	return names
}

// ping reports whether an access token is accepted.
func ping(h http.Handler, token string) int {
	r := httptest.NewRequest("POST", panelURL+mcpgateway.Path, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code
}

func aiSetup(t *testing.T) (*Server, *client, string) {
	t.Helper()
	s, owner, url := fleet(t)
	owner.expect(204, "PATCH", "/api/v1/ai", `{"enabled":true}`)
	return s, owner, url
}

func addUser(t *testing.T, owner *client, name, role string) *client {
	t.Helper()
	const password = "a long test password"
	owner.expect(201, "POST", "/api/v1/users", `{"email":"`+name+`@example.com","name":"x","password":"`+password+`","role":"`+role+`"}`)
	c := &client{t: t, h: owner.h}
	c.login(name+"@example.com", password)
	return c
}

func (c *client) post(path string, form url.Values) *httptest.ResponseRecorder {
	return c.do("POST", path, form.Encode(), "Content-Type", "application/x-www-form-urlencoded")
}

func TestAIToolsAgainstLiveServers(t *testing.T) {
	_, owner, panel := aiSetup(t)
	a, b := addServer(t, owner, panel, "alpha"), addServer(t, owner, panel, "beta")
	pending := parse[servers.Enrollment](t, owner.expect(201, "POST", "/api/v1/servers", `{"name":"gamma"}`)).Server.ID
	b.metric.DiskUsed = 95
	a.run()
	b.run()
	a.waitFor(servers.Healthy)
	b.waitFor(servers.Warning)
	ai := connectAI(t, owner, "null", false)

	tests := []struct {
		tool string
		args map[string]any
		want []string
	}{
		{"server_list", nil, []string{`"alpha"`, `"beta"`, `"gamma"`, `"pending"`}},
		{"server_get", map[string]any{"server_id": a.id}, []string{`"TestOS"`, `"cpu_percent":12.5`, `"memory_percent":40`}},
		{"server_health", map[string]any{"server_id": b.id}, []string{`"warning"`, "The disk is 95% full."}},
		{"server_metrics", map[string]any{"server_id": a.id, "period": "24h"}, []string{`"cpu_percent":12.5`}},
		{"server_services", map[string]any{"server_id": a.id}, []string{`"nginx"`}},
		{"server_disk_usage", map[string]any{"server_id": b.id}, []string{`"used_percent":95`, `"free_bytes":5`}},
		{"server_network_usage", map[string]any{"server_id": a.id}, []string{`"received_bytes_per_second":0`}},
		{"monitoring_overview", nil, []string{`"total":3`, `"healthy":1`, `"warning":1`, `"pending":1`}},
		{"monitoring_cpu", nil, []string{`"percent":12.5`, `"not_connected":["gamma"]`}},
		{"monitoring_memory", nil, []string{`"percent":40`}},
		{"monitoring_disk", nil, []string{`"servers":[{"name":"beta","percent":95`}},
	}
	names := ai.toolNames(t)
	if len(names) != len(tests) {
		t.Errorf("%d tools offered, %d tested: %v", len(names), len(tests), names)
	}
	for _, tc := range tests {
		text, failed := ai.call(t, tc.tool, tc.args)
		for _, want := range tc.want {
			if failed || !strings.Contains(text, want) {
				t.Errorf("%s: missing %s in %s", tc.tool, want, text)
			}
		}
	}
	for tool, args := range map[string]map[string]any{
		"server_get":      {"server_id": 999999},
		"server_health":   {"server_id": "x"},
		"server_metrics":  {"server_id": a.id, "period": "1y"},
		"server_services": {"server_id": pending},
		"server_list":     {"surprise": 1},
	} {
		if text, failed := ai.call(t, tool, args); !failed {
			t.Errorf("%s accepted %v: %s", tool, args, text)
		}
	}
	calls := parse[[]mcpgateway.Activity](t, owner.expect(200, "GET", "/api/v1/ai/activity?search=server_health&status=succeeded", ""))
	if len(calls) != 1 || calls[0].ServerID == nil || *calls[0].ServerID != b.id || calls[0].UserEmail != "owner@example.com" ||
		calls[0].ClientName != "Test AI" || calls[0].Category != "read" || calls[0].Result != "warning, 1 problems" {
		t.Errorf("activity: %+v", calls)
	}
	if failed := parse[[]mcpgateway.Activity](t, owner.expect(200, "GET", "/api/v1/ai/activity?status=failed", "")); len(failed) != 5 {
		t.Errorf("%d failures recorded: %+v", len(failed), failed)
	}
}

func TestAIProtocolVersions(t *testing.T) {
	_, owner, _ := aiSetup(t)
	token := connectAI(t, owner, "null", true).tokens.Access
	for _, version := range []string{"2025-03-26", "2025-06-18", "2025-11-25", "2026-07-28"} {
		transport := &panelTransport{h: owner.h, bearer: token}
		session, err := mcp.NewClient(&mcp.Implementation{Name: "old"}, nil).Connect(context.Background(),
			&mcp.StreamableClientTransport{Endpoint: panelURL + mcpgateway.Path, HTTPClient: &http.Client{Transport: transport}},
			&mcp.ClientSessionOptions{ProtocolVersion: version})
		if err != nil {
			t.Errorf("%s: %v", version, err)
			continue
		}
		if got := session.InitializeResult().ProtocolVersion; got != version {
			t.Errorf("asked for %s, got %s", version, got)
		}
		if text, failed := (&aiClient{session, transport}).call(t, "server_list", nil); failed {
			t.Errorf("%s: %s", version, text)
		}
		session.Close()
	}
}

func TestAIAccessLimits(t *testing.T) {
	_, owner, _ := aiSetup(t)
	ids := []int64{}
	for _, name := range []string{"alpha", "beta"} {
		ids = append(ids, parse[servers.Enrollment](t, owner.expect(201, "POST", "/api/v1/servers", `{"name":"`+name+`"}`)).Server.ID)
	}
	viewer := addUser(t, owner, "viewer", "viewer")
	limited := connectAI(t, viewer, fmt.Sprintf("[%d]", ids[0]), false)
	connectAI(t, owner, "null", false).call(t, "server_list", nil)

	// Only the chosen server exists for this client.
	for _, tool := range []string{"server_list", "monitoring_overview", "monitoring_cpu"} {
		if text, failed := limited.call(t, tool, nil); failed || strings.Contains(text, "beta") || strings.Contains(text, `"total":2`) {
			t.Errorf("%s: %s", tool, text)
		}
	}
	for _, tool := range []string{"server_get", "server_health", "server_metrics", "server_services", "server_disk_usage", "server_network_usage"} {
		other, _ := limited.call(t, tool, map[string]any{"server_id": ids[1]})
		if missing, failed := limited.call(t, tool, map[string]any{"server_id": 999999}); !failed || other != missing {
			t.Errorf("%s reveals another server: %q, %q", tool, other, missing)
		}
	}

	// People see only their own clients and activity, unless they manage AI access.
	mine := parse[[]mcpgateway.Connection](t, viewer.expect(200, "GET", "/api/v1/ai/clients", ""))
	all := parse[[]mcpgateway.Connection](t, owner.expect(200, "GET", "/api/v1/ai/clients", ""))
	if len(mine) != 1 || len(all) != 2 || mine[0].UserEmail != "viewer@example.com" || !slices.Equal(mine[0].ServerIDs, ids[:1]) {
		t.Fatalf("viewer sees %+v, owner sees %+v", mine, all)
	}
	if body := viewer.expect(200, "GET", "/api/v1/ai/activity", ""); strings.Contains(body, "owner@example.com") {
		t.Errorf("a viewer sees the owner's activity: %s", body)
	}
	viewer.expect(404, "DELETE", fmt.Sprintf("/api/v1/ai/clients/%d", all[0].ID), "")

	// A blocked tool disappears and stays blocked for clients that remember it.
	owner.expect(204, "PATCH", "/api/v1/ai/tools/server_list", `{"enabled":false}`)
	owner.expect(404, "PATCH", "/api/v1/ai/tools/nothing", `{"enabled":false}`)
	if slices.Contains(limited.toolNames(t), "server_list") {
		t.Error("a blocked tool is still offered")
	}
	if text, failed := limited.call(t, "server_list", map[string]any{"password": "hunter2", "nested": map[string]any{"a": "hunter2"}}); !failed {
		t.Errorf("a blocked tool answered: %s", text)
	}
	body := owner.expect(200, "GET", "/api/v1/ai/activity?status=denied", "")
	if denied := parse[[]mcpgateway.Activity](t, body); len(denied) != 1 || denied[0].Tool != "server_list" || strings.Contains(body, "hunter2") {
		t.Errorf("denied calls: %s", body)
	}
}

func TestAIAccessEnds(t *testing.T) {
	s, owner, _ := aiSetup(t)
	ctx := context.Background()
	for name, end := range map[string]func(ai *aiClient, user *client, userPath, clientPath string){
		"disconnected by the user": func(_ *aiClient, user *client, _, path string) { user.expect(204, "DELETE", path, "") },
		"disconnected by an owner": func(_ *aiClient, _ *client, _, path string) { owner.expect(204, "DELETE", path, "") },
		"user deactivated":         func(_ *aiClient, _ *client, path, _ string) { owner.expect(200, "PATCH", path, `{"active":false}`) },
		"password changed": func(_ *aiClient, user *client, _, _ string) {
			user.expect(204, "POST", "/api/v1/auth/password", `{"current_password":"a long test password","new_password":"another long password"}`)
		},
		"revoked by the client": func(ai *aiClient, user *client, _, _ string) {
			if w := user.post(mcpgateway.RevokePath, url.Values{"token": {ai.tokens.Refresh}}); w.Code != 200 {
				t.Errorf("revoke: %d", w.Code)
			}
		},
		"token expired": func(ai *aiClient, _ *client, _, _ string) {
			if _, err := s.Pool.Exec(ctx, `UPDATE mcp_tokens SET expires_at = now()`); err != nil {
				t.Fatal(err)
			}
		},
		"address changed": func(ai *aiClient, _ *client, _, _ string) {
			if _, err := s.Pool.Exec(ctx, `UPDATE mcp_grants SET resource = 'https://other.example.com/mcp'`); err != nil {
				t.Fatal(err)
			}
		},
	} {
		user := addUser(t, owner, strings.ReplaceAll(name, " ", "-"), "developer")
		ai := connectAI(t, user, "null", false)
		access, refresh := ai.tokens.Access, ai.tokens.Refresh
		if code := ping(owner.h, access); code != 200 {
			t.Fatalf("%s: a fresh token got %d", name, code)
		}
		c := parse[[]mcpgateway.Connection](t, user.expect(200, "GET", "/api/v1/ai/clients", ""))[0]
		end(ai, user, fmt.Sprintf("/api/v1/users/%d", c.UserID), fmt.Sprintf("/api/v1/ai/clients/%d", c.ID))
		if code := ping(owner.h, access); code != 401 {
			t.Errorf("%s: access token got %d", name, code)
		}
		if w := owner.post(mcpgateway.TokenPath, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {c.ClientID}}); w.Code != 400 {
			t.Errorf("%s: refresh token got %d", name, w.Code)
		}
	}
}

func TestAITurnedOff(t *testing.T) {
	_, owner, _ := aiSetup(t)
	token := connectAI(t, owner, "null", false).tokens.Access
	owner.expect(204, "PATCH", "/api/v1/ai", `{"enabled":false}`)
	if code := ping(owner.h, token); code != 404 {
		t.Errorf("endpoint answered %d while turned off", code)
	}
	owner.expect(404, "GET", mcpgateway.ServerMetadata, "")
	owner.expect(404, "POST", mcpgateway.RegisterPath, "{}")
	owner.expect(409, "POST", "/api/v1/ai/authorization/check", "{}")
}

func TestAIAuthorizationServer(t *testing.T) {
	s, owner, _ := aiSetup(t)
	anonymous := &client{t: t, h: owner.h}

	// Discovery starts from an unauthenticated request.
	w := anonymous.do("POST", mcpgateway.Path, `{}`)
	if h := w.Header().Get("WWW-Authenticate"); w.Code != 401 || !strings.Contains(h, `resource_metadata="`+panelURL+mcpgateway.ResourceMetadata+mcpgateway.Path) && !strings.Contains(h, "resource_metadata="+panelURL) {
		t.Errorf("challenge: %d %q", w.Code, h)
	}
	if ping(owner.h, "wrong") != 401 || ping(owner.h, owner.cookie.Value) != 401 {
		t.Error("a made-up or session token was accepted")
	}

	for _, uri := range []string{"http://evil.example/", "javascript:alert(1)", "https://a.example/#x", "myapp://callback", "https://user@a.example/"} {
		anonymous.expect(400, "POST", mcpgateway.RegisterPath, `{"client_name":"x","redirect_uris":["`+uri+`"]}`)
	}
	var registered struct {
		ID   string `json:"client_id"`
		Name string `json:"client_name"`
	}
	json.Unmarshal([]byte(anonymous.expect(201, "POST", mcpgateway.RegisterPath, `{"client_name":"A\u202eI\u0000","redirect_uris":["http://localhost/callback"]}`)), &registered)
	if registered.Name != "AI" {
		t.Errorf("control characters kept in %q", registered.Name)
	}

	sum := sha256.Sum256([]byte(verifier))
	good := url.Values{"response_type": {"code"}, "client_id": {registered.ID}, "redirect_uri": {callback}, "state": {"s&1"},
		"resource": {panelURL + mcpgateway.Path}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}}
	with := func(base url.Values, k, v string) url.Values {
		c := url.Values{}
		for key, value := range base {
			c[key] = value
		}
		c.Set(k, v)
		return c
	}
	for _, bad := range []url.Values{
		with(good, "client_id", "unknown"), with(good, "client_id", "https://evil.example/client.json"), with(good, "client_id", "https://down.example/x"),
		with(good, "redirect_uri", "https://evil.example/callback"), with(good, "redirect_uri", "http://localhost/other"), with(good, "redirect_uri", "http://127.0.0.1/callback"),
		with(good, "resource", "https://other.example.com/mcp"), with(good, "code_challenge", ""), with(good, "code_challenge_method", "plain"), with(good, "response_type", "token"),
	} {
		owner.expect(400, "POST", "/api/v1/ai/authorization/check", authorizationJSON(bad))
		owner.expect(400, "POST", "/api/v1/ai/authorization", `{"request":`+authorizationJSON(bad)+`,"approve":true}`)
	}
	owner.expect(422, "POST", "/api/v1/ai/authorization", `{"request":`+authorizationJSON(good)+`,"approve":true,"server_ids":[]}`)

	if q := owner.decide(good, false, "null"); q.Get("error") != "access_denied" || q.Get("code") != "" || q.Get("state") != "s&1" || q.Get("iss") != panelURL {
		t.Errorf("refusal: %v", q)
	}
	exchange := func(change ...string) url.Values {
		f := url.Values{"grant_type": {"authorization_code"}, "code": {owner.decide(good, true, "null").Get("code")}, "client_id": {registered.ID},
			"redirect_uri": {callback}, "code_verifier": {verifier}, "resource": {panelURL + mcpgateway.Path}}
		if len(change) == 2 {
			f.Set(change[0], change[1])
		}
		return f
	}
	for _, change := range [][]string{{"client_id", "other"}, {"redirect_uri", "http://localhost/callback"}, {"code_verifier", "wrong"}, {"code", "wrong"},
		{"grant_type", "password"}, {"resource", "https://other.example.com"}} {
		if w := anonymous.post(mcpgateway.TokenPath, exchange(change...)); w.Code != 400 {
			t.Errorf("wrong %s: got %d", change[0], w.Code)
		}
	}

	type tokens struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
	}
	redeem := func(f url.Values, want int) (v tokens) {
		t.Helper()
		w := anonymous.post(mcpgateway.TokenPath, f)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("token response: %d, want %d: %s", w.Code, want, w.Body)
		}
		json.Unmarshal(w.Body.Bytes(), &v)
		return v
	}
	// A code that is used twice was stolen, so what it gave out stops working.
	form := exchange()
	first := redeem(form, 200)
	if ping(owner.h, first.Access) != 200 || ping(owner.h, first.Refresh) != 401 {
		t.Error("only the access token should give access")
	}
	redeem(form, 400)
	if ping(owner.h, first.Access) != 401 {
		t.Error("access survived reuse of its code")
	}

	// The same goes for refresh tokens, except right after use.
	refresh := func(token string) url.Values {
		return url.Values{"grant_type": {"refresh_token"}, "refresh_token": {token}, "client_id": {registered.ID}}
	}
	first = redeem(exchange(), 200)
	second := redeem(refresh(first.Refresh), 200)
	redeem(refresh(first.Refresh), 400)
	if ping(owner.h, second.Access) != 200 {
		t.Error("an immediate retry ended access")
	}
	if _, err := s.Pool.Exec(context.Background(), `UPDATE mcp_tokens SET used_at = now() - interval '1 hour' WHERE used_at IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	redeem(refresh(first.Refresh), 400)
	if ping(owner.h, second.Access) != 401 {
		t.Error("access survived reuse of an old refresh token")
	}

	// Nothing usable is stored, and cleanup removes what has expired.
	var readable int
	if err := s.Pool.QueryRow(context.Background(), `SELECT count(*) FROM mcp_tokens WHERE position($1::bytea IN token_hash) > 0`, second.Access).Scan(&readable); err != nil || readable != 0 {
		t.Errorf("tokens stored readably: %d %v", readable, err)
	}
	if _, err := s.Pool.Exec(context.Background(), `UPDATE mcp_tokens SET expires_at = now() - interval '2 days'; UPDATE mcp_grants SET created_at = now() - interval '2 days'; UPDATE mcp_clients SET created_at = now() - interval '2 days'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AI.DeleteExpired(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := s.Pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM mcp_tokens) + (SELECT count(*) FROM mcp_grants) + (SELECT count(*) FROM mcp_clients)`).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d rows left after cleanup, %v", left, err)
	}
}

func TestAIRegistrationIsRateLimited(t *testing.T) {
	_, owner, _ := aiSetup(t)
	for range 20 {
		owner.expect(400, "POST", mcpgateway.RegisterPath, "{}")
	}
	owner.expect(429, "POST", mcpgateway.RegisterPath, "{}")
}
