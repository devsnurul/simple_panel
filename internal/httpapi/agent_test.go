package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devsnurul/simple_panel/internal/agent"
	"github.com/devsnurul/simple_panel/internal/agentproto"
	"github.com/devsnurul/simple_panel/internal/identity"
	"github.com/devsnurul/simple_panel/internal/servers"
	"github.com/devsnurul/simple_panel/internal/tasks"
)

// These tests run the real agent against the real control plane. Only the
// readings that need Linux are replaced.

func parse[T any](t *testing.T, body string) T {
	t.Helper()
	var v struct{ Data T }
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	return v.Data
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for: %s", what)
}

type fakeServer struct {
	t      *testing.T
	owner  *client
	url    string
	dir    string
	id     int64
	name   string
	metric agentproto.Metrics
}

func addServer(t *testing.T, owner *client, url, name string) *fakeServer {
	t.Helper()
	e := parse[servers.Enrollment](t, owner.expect(201, "POST", "/api/v1/servers", `{"name":"`+name+`"}`))
	if e.Server.Status != servers.Pending {
		t.Errorf("new server is %s", e.Server.Status)
	}
	f := &fakeServer{t: t, owner: owner, url: url, dir: t.TempDir(), id: e.Server.ID, name: name,
		metric: agentproto.Metrics{CPUPercent: 12.5, MemoryTotal: 100, MemoryUsed: 40, DiskTotal: 100, DiskUsed: 50}}
	if err := agent.Enroll(context.Background(), f.dir, url, e.Token); err != nil {
		t.Fatal(err)
	}
	if err := agent.Enroll(context.Background(), t.TempDir(), url, e.Token); err == nil {
		t.Error("enrollment token worked twice")
	}
	return f
}

func (f *fakeServer) run(disabled ...string) (stop func()) {
	a := &agent.Agent{Dir: f.dir, Version: "test", Log: slog.New(slog.DiscardHandler), Disabled: disabled,
		System:  agentproto.SystemInfo{Hostname: f.name, OS: "TestOS"},
		Collect: func(context.Context) (agentproto.Metrics, error) { return f.metric, nil },
		Services: func(context.Context) (agentproto.ServiceList, error) {
			return agentproto.ServiceList{{Name: "nginx", Active: "active", Sub: "running"}}, nil
		}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- a.Run(ctx) }()
	stopped := false
	stop = func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		if err := <-done; err != nil {
			f.t.Error(err)
		}
	}
	f.t.Cleanup(stop)
	return stop
}

func (f *fakeServer) path(suffix string) string {
	return fmt.Sprintf("/api/v1/servers/%d%s", f.id, suffix)
}

func (f *fakeServer) get() servers.Server {
	f.t.Helper()
	return parse[servers.Server](f.t, f.owner.expect(200, "GET", f.path(""), ""))
}

func (f *fakeServer) waitFor(status servers.Status) {
	f.t.Helper()
	eventually(f.t, f.name+" "+string(status), func() bool {
		v := f.get()
		return v.Status == status && (v.Metrics != nil || status == servers.Offline)
	})
}

func fleet(t *testing.T) (*Server, *client, string) {
	s, owner := setup(t)
	web := httptest.NewServer(owner.h)
	t.Cleanup(web.Close)
	return s, owner, web.URL
}

func TestSeveralServersReportHealth(t *testing.T) {
	_, owner, url := fleet(t)
	a, b := addServer(t, owner, url, "alpha"), addServer(t, owner, url, "beta")
	b.metric.DiskUsed = 95
	stop := a.run()
	b.run()
	a.waitFor(servers.Healthy)
	b.waitFor(servers.Warning)

	v := a.get()
	if v.System.OS != "TestOS" || v.AgentVersion != "test" || len(v.Capabilities) != 2 || v.LastSeenAt == nil {
		t.Errorf("incomplete server: %+v", v)
	}
	points := parse[[]servers.Point](t, owner.expect(200, "GET", a.path("/metrics?period=24h"), ""))
	if len(points) != 1 || points[0].CPU != 12.5 || points[0].Memory != 40 {
		t.Errorf("history: %+v", points)
	}
	owner.expect(400, "GET", a.path("/metrics?period=1y"), "")
	if body := owner.expect(200, "GET", a.path("/services"), ""); !strings.Contains(body, "nginx") {
		t.Errorf("services: %s", body)
	}

	stop()
	a.waitFor(servers.Offline)
	owner.expect(409, "GET", a.path("/services"), "")
	if b.get().Status != servers.Warning {
		t.Error("stopping one agent affected another")
	}
	a.run()
	a.waitFor(servers.Healthy)
}

func TestLocalPolicyOverridesControlPlane(t *testing.T) {
	_, owner, url := fleet(t)
	f := addServer(t, owner, url, "alpha")
	f.run(agentproto.ListServices.Name)
	f.waitFor(servers.Healthy)
	if body := owner.expect(409, "GET", f.path("/services"), ""); !strings.Contains(body, "unsupported") {
		t.Errorf("got %s", body)
	}
	a := &agent.Agent{Dir: f.dir, Log: slog.New(slog.DiscardHandler), Disabled: []string{"system.services.lst"}}
	if err := a.Run(context.Background()); err == nil {
		t.Error("a misspelled disabled operation was ignored")
	}
}

func TestCredentialRotation(t *testing.T) {
	s, owner, url := fleet(t)
	f := addServer(t, owner, url, "alpha")
	stop := f.run()
	f.waitFor(servers.Healthy)
	oldState, err := os.ReadFile(filepath.Join(f.dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Tasks.Work(ctx, 1); close(done) }()
	defer func() { cancel(); <-done }()
	task := parse[tasks.Task](t, owner.expect(201, "POST", f.path("/rotate-credentials"), ""))
	eventually(t, "rotation", func() bool {
		return strings.Contains(owner.expect(200, "GET", fmt.Sprintf("/api/v1/tasks/%d", task.ID), ""), `"succeeded"`)
	})
	if list := parse[[]tasks.Task](t, owner.expect(200, "GET", fmt.Sprintf("/api/v1/tasks?server_id=%d", f.id), "")); len(list) != 1 {
		t.Errorf("task history of the server: %+v", list)
	}
	f.waitFor(servers.Healthy)

	// Someone holding a copy of the old key must not get in.
	stop()
	f.waitFor(servers.Offline)
	newDir := f.dir
	f.dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(f.dir, "state.json"), oldState, 0o600); err != nil {
		t.Fatal(err)
	}
	stop = f.run()
	time.Sleep(1500 * time.Millisecond)
	if f.get().Status != servers.Offline {
		t.Error("the old key still works")
	}
	stop()
	f.dir = newDir
	f.run()
	f.waitFor(servers.Healthy)
}

func TestReplacingAndRemovingAnAgent(t *testing.T) {
	s, owner, url := fleet(t)
	f := addServer(t, owner, url, "alpha")
	f.run()
	f.waitFor(servers.Healthy)

	e := parse[servers.Enrollment](t, owner.expect(201, "POST", f.path("/enrollment"), ""))
	if f.get().Status != servers.Healthy {
		t.Error("issuing a token interrupted the current agent")
	}
	if err := agent.Enroll(context.Background(), t.TempDir(), url, e.Token); err != nil {
		t.Fatal(err)
	}
	f.waitFor(servers.Offline)

	owner.expect(409, "DELETE", f.path("?confirm=wrong"), "")
	owner.expect(204, "DELETE", f.path("?confirm=alpha"), "")
	owner.expect(404, "GET", f.path(""), "")
	_, err := servers.Call(context.Background(), s.Fleet, f.id, agentproto.ListServices, agentproto.Empty{})
	if !errors.Is(err, servers.ErrNotFound) {
		t.Errorf("call after removal: %v", err)
	}
}

// The installer adds the panel's own server from the command line, where nobody is signed in.
func TestServerAddedWithoutAnActor(t *testing.T) {
	s, _, url := fleet(t)
	ctx := context.Background()
	e, err := s.Fleet.Create(ctx, identity.Actor{}, "panel")
	if err != nil {
		t.Fatal(err)
	}
	if err := agent.Enroll(ctx, t.TempDir(), url, e.Token); err != nil {
		t.Error(err)
	}
	var n int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE action = 'server.create' AND actor_id IS NULL`).Scan(&n); err != nil || n != 1 {
		t.Errorf("%d audit entries, %v", n, err)
	}
}

func TestEnrollmentRefusals(t *testing.T) {
	s, owner, url := fleet(t)
	ctx := context.Background()
	e := parse[servers.Enrollment](t, owner.expect(201, "POST", "/api/v1/servers", `{"name":"alpha"}`))
	owner.expect(409, "POST", "/api/v1/servers", `{"name":"ALPHA"}`)
	owner.expect(422, "POST", "/api/v1/servers", `{"name":" "}`)
	owner.expect(401, "POST", agentproto.EnrollPath, `{"token":"`+e.Token+`","public_key":"AAAA","signature":"AAAA"}`)
	if _, err := s.Pool.Exec(ctx, `UPDATE servers SET enrollment_expires_at = now()`); err != nil {
		t.Fatal(err)
	}
	if err := agent.Enroll(ctx, t.TempDir(), url, e.Token); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Errorf("expired token: %v", err)
	}
	for _, bad := range []string{"http://panel.example.com", "ftp://localhost", "https://user:pw@example.com", "https://example.com/path", "example.com"} {
		if err := agent.Enroll(ctx, t.TempDir(), bad, "x"); err == nil || !strings.Contains(err.Error(), "URL") {
			t.Errorf("%s: %v", bad, err)
		}
	}
}
