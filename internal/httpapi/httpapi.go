// Package httpapi exposes the versioned REST API.
package httpapi

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/devsnurul/simple_panel/internal/agentproto"
	"github.com/devsnurul/simple_panel/internal/audit"
	"github.com/devsnurul/simple_panel/internal/config"
	"github.com/devsnurul/simple_panel/internal/identity"
	"github.com/devsnurul/simple_panel/internal/maintenance"
	"github.com/devsnurul/simple_panel/internal/mcpgateway"
	"github.com/devsnurul/simple_panel/internal/secret"
	"github.com/devsnurul/simple_panel/internal/servers"
	"github.com/devsnurul/simple_panel/internal/tasks"
)

//go:embed openapi.json
var openAPI []byte

const maxBody = 64 << 10

type Server struct {
	Config config.Config
	Pool   *pgxpool.Pool
	Users  *identity.Service
	Tasks  *tasks.Queue
	Fleet  *servers.Service
	AI     *mcpgateway.Gateway
	Log    *slog.Logger
	Web    http.Handler

	limits limiter
}

// request carries what every handler needs. Actor and token are empty on public routes.
type request struct {
	*http.Request
	ip    netip.Addr
	actor identity.Actor
	token string
}

type handler func(w http.ResponseWriter, r request) (any, error)

type route struct {
	pattern string
	access  identity.Permission
	handle  handler
}

// Access levels for routes that need no specific permission.
const (
	public   identity.Permission = "public"
	signedIn identity.Permission = "signed-in"
)

func (s *Server) routes() []route {
	return []route{
		{"POST /api/v1/auth/login", public, s.login},
		{"POST /api/v1/auth/logout", signedIn, s.logout},
		{"GET /api/v1/auth/me", signedIn, s.me},
		{"POST /api/v1/auth/password", signedIn, s.changePassword},
		{"POST /api/v1/auth/two-factor", signedIn, s.startTwoFactor},
		{"POST /api/v1/auth/two-factor/confirm", signedIn, s.confirmTwoFactor},
		{"POST /api/v1/auth/two-factor/disable", signedIn, s.disableTwoFactor},
		{"GET /api/v1/auth/sessions", signedIn, s.listSessions},
		{"DELETE /api/v1/auth/sessions", signedIn, s.endOtherSessions},
		{"DELETE /api/v1/auth/sessions/{id}", signedIn, s.endSession},
		{"GET /api/v1/users", identity.ReadUsers, s.listUsers},
		{"POST /api/v1/users", identity.ManageUsers, s.createUser},
		{"PATCH /api/v1/users/{id}", identity.ManageUsers, s.updateUser},
		{"DELETE /api/v1/users/{id}/two-factor", identity.ManageUsers, s.resetTwoFactor},
		{"GET /api/v1/servers", identity.ReadServers, s.listServers},
		{"POST /api/v1/servers", identity.ManageServers, s.createServer},
		{"GET /api/v1/servers/{id}", identity.ReadServers, s.getServer},
		{"DELETE /api/v1/servers/{id}", identity.ManageServers, s.deleteServer},
		{"POST /api/v1/servers/{id}/enrollment", identity.ManageServers, s.issueEnrollment},
		{"GET /api/v1/servers/{id}/metrics", identity.ReadServers, s.serverMetrics},
		{"GET /api/v1/servers/{id}/services", identity.Permission(agentproto.ListServices.Permission), s.serverServices},
		{"POST /api/v1/servers/{id}/rotate-credentials", identity.Permission(agentproto.RotateCredentials.Permission), s.rotateCredentials},
		{"POST " + agentproto.EnrollPath, public, s.enrollAgent},
		{"GET /api/v1/ai", identity.ConnectAI, s.aiOverview},
		{"PATCH /api/v1/ai", identity.ManageAI, s.aiSettings},
		{"PATCH /api/v1/ai/tools/{name}", identity.ManageAI, s.aiTool},
		{"GET /api/v1/ai/clients", identity.ConnectAI, s.aiClients},
		{"DELETE /api/v1/ai/clients/{id}", identity.ConnectAI, s.aiDisconnect},
		{"GET /api/v1/ai/activity", identity.ConnectAI, s.aiActivity},
		{"POST /api/v1/ai/authorization/check", identity.ConnectAI, s.aiDescribe},
		{"POST /api/v1/ai/authorization", identity.ConnectAI, s.aiDecide},
		{"GET /api/v1/audit-logs", identity.ReadAudit, s.listAudit},
		{"GET /api/v1/tasks", identity.ReadTasks, s.listTasks},
		{"GET /api/v1/tasks/{id}", identity.ReadTasks, s.getTask},
		{"POST /api/v1/tasks/{id}/cancel", identity.ManageTasks, s.cancelTask},
		{"POST /api/v1/maintenance/cleanup", identity.ManageTasks, s.startCleanup},
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok\n")) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := s.Pool.Ping(ctx); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /api/v1/openapi.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(openAPI)
	})
	for _, rt := range s.routes() {
		mux.Handle(rt.pattern, s.serve(rt))
	}
	mux.HandleFunc("GET "+agentproto.ConnectPath, func(w http.ResponseWriter, r *http.Request) {
		if !s.limits.allow("agent:"+network(clientIP(r, s.Config.TrustedProxies)), 300, time.Minute) {
			writeError(w, errRateLimited)
			return
		}
		s.Fleet.ServeAgent(w, r)
	})
	s.AI.Register(mux, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			from, limit, per := network(clientIP(r, s.Config.TrustedProxies)), 300, time.Minute
			if r.URL.Path == mcpgateway.RegisterPath {
				limit, per = 20, time.Hour // each registration is stored
			}
			if !s.limits.allow("ai:"+r.URL.Path+":"+from, limit, per) {
				writeError(w, errRateLimited)
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, apiError{status: http.StatusNotFound, Code: "not_found", Message: "No such endpoint."})
	})
	mux.Handle("/", s.Web)

	crossOrigin := http.NewCrossOriginProtection()
	crossOrigin.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, apiError{status: http.StatusForbidden, Code: "cross_origin", Message: "Cross-origin requests are not allowed."})
	}))
	return s.logRequests(securityHeaders(crossOrigin.Handler(mux)))
}

func (s *Server) serve(rt route) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, hr *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		r := request{Request: hr, ip: clientIP(hr, s.Config.TrustedProxies)}
		body, err := s.run(rt, w, r)
		if err != nil {
			e := toAPIError(err)
			if e.status == http.StatusInternalServerError {
				s.Log.Error("request failed", "route", rt.pattern, "error", err)
			}
			writeError(w, e)
			return
		}
		if body == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		status := http.StatusOK
		if c, ok := body.(created); ok {
			status, body = http.StatusCreated, c.data
		}
		if _, ok := body.(page); !ok {
			body = map[string]any{"data": body}
		}
		writeJSON(w, status, body)
	})
}

func (s *Server) run(rt route, w http.ResponseWriter, r request) (any, error) {
	if !s.limits.allow("api:"+network(r.ip), 600, time.Minute) {
		return nil, errRateLimited
	}
	if rt.access != public {
		cookie, err := r.Cookie(s.cookieName())
		if err != nil {
			return nil, identity.ErrUnauthenticated
		}
		user, err := s.Users.Authenticate(r.Context(), cookie.Value)
		if err != nil {
			return nil, err
		}
		if rt.access != signedIn && !user.Role.Can(rt.access) {
			return nil, identity.ErrForbidden
		}
		r.token, r.actor = cookie.Value, identity.Actor{User: user, IP: r.ip}
	}
	return rt.handle(w, r)
}

// Responses and errors

type created struct{ data any }

type page struct {
	Data       any    `json:"data"`
	NextCursor string `json:"next_cursor,omitempty"`
}

type apiError struct {
	status  int
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func (e apiError) Error() string { return e.Message }

var errRateLimited = apiError{status: http.StatusTooManyRequests, Code: "rate_limited", Message: "Too many requests. Try again later."}

func badRequest(message string) error {
	return apiError{status: http.StatusBadRequest, Code: "bad_request", Message: message}
}

func toAPIError(err error) apiError {
	if e, ok := errors.AsType[apiError](err); ok {
		return e
	}
	if e, ok := errors.AsType[identity.ValidationError](err); ok {
		return apiError{status: http.StatusUnprocessableEntity, Code: "invalid_input", Message: "Check the highlighted fields.", Fields: e}
	}
	for _, m := range []struct {
		err error
		apiError
	}{
		{identity.ErrInvalidCredentials, apiError{status: http.StatusUnauthorized, Code: "invalid_credentials", Message: "The email or password is incorrect."}},
		{identity.ErrTwoFactorRequired, apiError{status: http.StatusUnauthorized, Code: "two_factor_required", Message: "Enter the code from your authenticator app."}},
		{identity.ErrTooManyCodes, apiError{status: http.StatusTooManyRequests, Code: "too_many_codes", Message: "Too many wrong codes. Wait 15 minutes or use a recovery code."}},
		{identity.ErrTwoFactorOn, apiError{status: http.StatusConflict, Code: "two_factor_on", Message: "Two-factor sign-in is already on."}},
		{identity.ErrTwoFactorOff, apiError{status: http.StatusConflict, Code: "two_factor_off", Message: "Two-factor sign-in is not set up."}},
		{identity.ErrSessionNotFound, apiError{status: http.StatusNotFound, Code: "not_found", Message: "Session not found."}},
		{secret.ErrNoKey, apiError{status: http.StatusConflict, Code: "secret_key_missing", Message: "Set SIMPLEPANEL_SECRET_KEY on the server first."}},
		{identity.ErrUnauthenticated, apiError{status: http.StatusUnauthorized, Code: "unauthenticated", Message: "Sign in to continue."}},
		{identity.ErrForbidden, apiError{status: http.StatusForbidden, Code: "forbidden", Message: "Your role does not allow this."}},
		{identity.ErrNotFound, apiError{status: http.StatusNotFound, Code: "not_found", Message: "User not found."}},
		{identity.ErrEmailTaken, apiError{status: http.StatusConflict, Code: "email_taken", Message: "This email is already in use.", Fields: map[string]string{"email": "This email is already in use."}}},
		{identity.ErrOwnAccount, apiError{status: http.StatusConflict, Code: "own_account", Message: "You cannot change your own role or status."}},
		{identity.ErrLastOwner, apiError{status: http.StatusConflict, Code: "last_owner", Message: "At least one active owner is required."}},
		{servers.ErrNotFound, apiError{status: http.StatusNotFound, Code: "not_found", Message: "Server not found."}},
		{servers.ErrNameTaken, apiError{status: http.StatusConflict, Code: "name_taken", Message: "This name is already in use.", Fields: map[string]string{"name": "This name is already in use."}}},
		{servers.ErrInvalidToken, apiError{status: http.StatusUnauthorized, Code: "invalid_token", Message: "The enrollment token is invalid or has expired."}},
		{servers.ErrNotConfirmed, apiError{status: http.StatusConflict, Code: "not_confirmed", Message: "Type the exact server name to confirm."}},
		{servers.ErrOffline, apiError{status: http.StatusConflict, Code: "server_offline", Message: "The server is offline."}},
		{servers.ErrUnsupported, apiError{status: http.StatusConflict, Code: "unsupported", Message: "The agent on this server does not support this."}},
		{servers.ErrAgentTimedOut, apiError{status: http.StatusGatewayTimeout, Code: "agent_timeout", Message: "The server did not answer in time."}},
		{mcpgateway.ErrDisabled, apiError{status: http.StatusConflict, Code: "ai_disabled", Message: "AI access is turned off on this panel."}},
		{mcpgateway.ErrNotConfigured, apiError{status: http.StatusConflict, Code: "ai_not_configured", Message: "Set SIMPLEPANEL_PUBLIC_URL on the server first."}},
		{mcpgateway.ErrNotFound, apiError{status: http.StatusNotFound, Code: "not_found", Message: "AI client not found."}},
		{mcpgateway.ErrUnknownTool, apiError{status: http.StatusNotFound, Code: "not_found", Message: "Tool not found."}},
		{tasks.ErrNotFound, apiError{status: http.StatusNotFound, Code: "not_found", Message: "Task not found."}},
		{tasks.ErrFinished, apiError{status: http.StatusConflict, Code: "task_finished", Message: "This task has already finished."}},
	} {
		if errors.Is(err, m.err) {
			return m.apiError
		}
	}
	if e, ok := errors.AsType[mcpgateway.RequestError](err); ok {
		return apiError{status: http.StatusBadRequest, Code: "invalid_request", Message: e.Error()}
	}
	if e, ok := errors.AsType[servers.AgentError](err); ok {
		return apiError{status: http.StatusBadGateway, Code: "agent_error", Message: "The server reported a problem: " + e.Message}
	}
	return apiError{status: http.StatusInternalServerError, Code: "internal", Message: "Something went wrong. Check the server log."}
}

func writeError(w http.ResponseWriter, e apiError) {
	writeJSON(w, e.status, map[string]any{"error": e})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// Request parsing

func decode(w http.ResponseWriter, r request, v any) error {
	if t, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); t != "application/json" {
		return apiError{status: http.StatusUnsupportedMediaType, Code: "unsupported_media_type", Message: "Send JSON."}
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return badRequest("The request body is not valid.")
	}
	if _, err := d.Token(); err != io.EOF {
		return badRequest("The request body is not valid.")
	}
	return nil
}

func pathID(r request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, badRequest("The ID is not valid.")
	}
	return id, nil
}

// paginate reads cursor and limit, fetches one extra row and uses it to decide
// whether another page exists.
func paginate[T any](r request, id func(T) int64, list func(ctx context.Context, before int64, limit int) ([]T, error)) (any, error) {
	before, limit := int64(math.MaxInt64), 50
	var err error
	if c := r.URL.Query().Get("cursor"); c != "" {
		if before, err = strconv.ParseInt(c, 10, 64); err != nil {
			return nil, badRequest("The cursor is not valid.")
		}
	}
	if l := r.URL.Query().Get("limit"); l != "" {
		if limit, err = strconv.Atoi(l); err != nil || limit < 1 || limit > 200 {
			return nil, badRequest("The limit must be between 1 and 200.")
		}
	}
	items, err := list(r.Context(), before, limit+1)
	if err != nil {
		return nil, err
	}
	p := page{Data: items}
	if len(items) > limit {
		p.Data, p.NextCursor = items[:limit], strconv.FormatInt(id(items[limit-1]), 10)
	}
	return p, nil
}

// clientIP returns the peer address, or the nearest untrusted address in
// X-Forwarded-For when the peer is a trusted proxy.
func clientIP(r *http.Request, trusted []netip.Prefix) netip.Addr {
	isTrusted := func(ip netip.Addr) bool {
		return slices.ContainsFunc(trusted, func(p netip.Prefix) bool { return p.Contains(ip) })
	}
	peer, _ := netip.ParseAddrPort(r.RemoteAddr)
	ip := peer.Addr().Unmap()
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for _, hop := range slices.Backward(hops) {
		if !isTrusted(ip) {
			break
		}
		next, err := netip.ParseAddr(strings.TrimSpace(hop))
		if err != nil {
			break
		}
		ip = next.Unmap()
	}
	return ip.WithZone("")
}

// Middleware

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw, start := &statusWriter{w, http.StatusOK}, time.Now()
		next.ServeHTTP(sw, r)
		level := slog.LevelInfo
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			level = slog.LevelDebug
		}
		s.Log.Log(r.Context(), level, "request", "method", r.Method, "path", r.URL.Path, "status", sw.status,
			"duration_ms", time.Since(start).Milliseconds(), "ip", clientIP(r, s.Config.TrustedProxies))
	})
}

// Handlers

func (s *Server) cookieName() string {
	if s.Config.CookieSecure {
		return "__Host-simplepanel" // the prefix makes browsers enforce Secure and Path
	}
	return "simplepanel"
}

func (s *Server) setCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: s.cookieName(), Value: token, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: s.Config.CookieSecure, SameSite: http.SameSiteStrictMode})
}

type account struct {
	identity.User
	Permissions []identity.Permission `json:"permissions"`
}

func toAccount(u identity.User) account { return account{u, u.Role.Permissions()} }

func (s *Server) login(w http.ResponseWriter, r request) (any, error) {
	var in identity.Credentials
	if err := decode(w, r, &in); err != nil {
		return nil, err
	}
	from := network(r.ip)
	if !s.limits.allow("login:"+from, 20, 15*time.Minute) ||
		!s.limits.allow("login:"+from+":"+strings.ToLower(strings.TrimSpace(in.Email)), 10, 15*time.Minute) {
		return nil, errRateLimited
	}
	token, user, err := s.Users.Login(r.Context(), in, r.ip, r.UserAgent())
	if err != nil {
		return nil, err
	}
	s.setCookie(w, token, int(identity.SessionLifetime.Seconds()))
	return toAccount(user), nil
}

func (s *Server) logout(w http.ResponseWriter, r request) (any, error) {
	if err := s.Users.Logout(r.Context(), r.token); err != nil {
		return nil, err
	}
	s.setCookie(w, "", -1)
	return nil, nil
}

func (s *Server) me(_ http.ResponseWriter, r request) (any, error) {
	return toAccount(r.actor.User), nil
}

func (s *Server) changePassword(w http.ResponseWriter, r request) (any, error) {
	var in struct {
		Current string `json:"password"`
		New     string `json:"new_password"`
	}
	if err := decode(w, r, &in); err != nil {
		return nil, err
	}
	if !s.allowPassword(r) {
		return nil, errRateLimited
	}
	return nil, s.Users.ChangePassword(r.Context(), r.actor, r.token, in.Current, in.New)
}

// allowPassword limits guessing the password from a session that was left open.
func (s *Server) allowPassword(r request) bool {
	return s.limits.allow("password:"+strconv.FormatInt(r.actor.ID, 10), 10, 15*time.Minute)
}

func (s *Server) startTwoFactor(w http.ResponseWriter, r request) (any, error) {
	var in struct {
		Password string `json:"password"`
	}
	if err := decode(w, r, &in); err != nil {
		return nil, err
	}
	if !s.allowPassword(r) {
		return nil, errRateLimited
	}
	return s.Users.StartTwoFactor(r.Context(), r.actor, in.Password)
}

func (s *Server) confirmTwoFactor(w http.ResponseWriter, r request) (any, error) {
	var in struct {
		Code string `json:"code"`
	}
	if err := decode(w, r, &in); err != nil {
		return nil, err
	}
	codes, err := s.Users.ConfirmTwoFactor(r.Context(), r.actor, r.token, in.Code)
	return map[string][]string{"recovery_codes": codes}, err
}

func (s *Server) disableTwoFactor(w http.ResponseWriter, r request) (any, error) {
	var in struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := decode(w, r, &in); err != nil {
		return nil, err
	}
	if !s.allowPassword(r) {
		return nil, errRateLimited
	}
	return nil, s.Users.DisableTwoFactor(r.Context(), r.actor, in.Password, in.Code)
}

func (s *Server) resetTwoFactor(_ http.ResponseWriter, r request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return nil, s.Users.ResetTwoFactor(r.Context(), r.actor, id)
}

func (s *Server) listSessions(_ http.ResponseWriter, r request) (any, error) {
	return paginate(r, func(v identity.Session) int64 { return v.ID }, func(ctx context.Context, before int64, limit int) ([]identity.Session, error) {
		return s.Users.Sessions(ctx, r.actor, r.token, before, limit)
	})
}

func (s *Server) endSession(_ http.ResponseWriter, r request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return nil, s.Users.EndSession(r.Context(), r.actor, id)
}

func (s *Server) endOtherSessions(_ http.ResponseWriter, r request) (any, error) {
	return nil, s.Users.EndOtherSessions(r.Context(), r.actor, r.token)
}

func (s *Server) listUsers(_ http.ResponseWriter, r request) (any, error) {
	return paginate(r, func(u identity.User) int64 { return u.ID }, s.Users.List)
}

func (s *Server) createUser(w http.ResponseWriter, r request) (any, error) {
	var in identity.NewUser
	if err := decode(w, r, &in); err != nil {
		return nil, err
	}
	user, err := s.Users.Create(r.Context(), r.actor, in)
	return created{user}, err
}

func (s *Server) updateUser(w http.ResponseWriter, r request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var in identity.Changes
	if err := decode(w, r, &in); err != nil {
		return nil, err
	}
	return s.Users.Update(r.Context(), r.actor, id, in)
}

func (s *Server) listAudit(_ http.ResponseWriter, r request) (any, error) {
	return paginate(r, func(a audit.Record) int64 { return a.ID }, func(ctx context.Context, before int64, limit int) ([]audit.Record, error) {
		return audit.List(ctx, s.Pool, before, limit)
	})
}

func (s *Server) listTasks(_ http.ResponseWriter, r request) (any, error) {
	var serverID *int64
	if v := r.URL.Query().Get("server_id"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return nil, badRequest("The server ID is not valid.")
		}
		serverID = &id
	}
	return paginate(r, func(t tasks.Task) int64 { return t.ID }, func(ctx context.Context, before int64, limit int) ([]tasks.Task, error) {
		return s.Tasks.List(ctx, serverID, before, limit)
	})
}

func (s *Server) getTask(_ http.ResponseWriter, r request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	task, logs, err := s.Tasks.Get(r.Context(), id)
	return struct {
		tasks.Task
		Logs []tasks.LogLine `json:"logs"`
	}{task, logs}, err
}

func (s *Server) cancelTask(_ http.ResponseWriter, r request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return nil, s.Tasks.Cancel(r.Context(), id, r.actor.ID, r.ip)
}

func (s *Server) startCleanup(_ http.ResponseWriter, r request) (any, error) {
	task, err := s.Tasks.Enqueue(r.Context(), tasks.Request{Kind: maintenance.CleanupKind, CreatedBy: &r.actor.ID, IP: r.ip})
	return created{task}, err
}
