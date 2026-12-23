// Package mcpgateway lets AI applications use the control plane through the
// Model Context Protocol. It adds no operations of its own: tools call the same
// services as the dashboard, with the rights of the user who connected the
// application.
package mcpgateway

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/devsnurul/simple_panel/internal/audit"
	"github.com/devsnurul/simple_panel/internal/identity"
	"github.com/devsnurul/simple_panel/internal/servers"
)

const (
	Path             = "/mcp"
	AuthorizePath    = "/connect" // a page of the web interface
	TokenPath        = "/oauth/token"
	RegisterPath     = "/oauth/register"
	RevokePath       = "/oauth/revoke"
	ServerMetadata   = "/.well-known/oauth-authorization-server"
	ResourceMetadata = "/.well-known/oauth-protected-resource"

	// scopeRead is the only scope while every tool is read-only.
	scopeRead = "read"
)

var (
	ErrDisabled      = errors.New("AI access is turned off")
	ErrNotConfigured = errors.New("the public address is not configured")
	ErrNotFound      = errors.New("AI client not found")
	ErrUnknownTool   = errors.New("unknown tool")
)

type Gateway struct {
	pool    *pgxpool.Pool
	fleet   *servers.Service
	log     *slog.Logger
	issuer  string // public address of the panel, without a trailing slash
	schemas *mcp.SchemaCache
	fetch   func(ctx context.Context, url string) ([]byte, error)
}

// New returns a gateway. An empty publicURL keeps it unavailable, because
// tokens must be bound to a known address.
func New(pool *pgxpool.Pool, fleet *servers.Service, log *slog.Logger, publicURL string, fetch func(ctx context.Context, url string) ([]byte, error)) *Gateway {
	return &Gateway{pool: pool, fleet: fleet, log: log, issuer: publicURL, schemas: mcp.NewSchemaCache(), fetch: fetch}
}

func (g *Gateway) resource() string { return g.issuer + Path }

// caller is the authenticated origin of an MCP request.
type caller struct {
	user       identity.User
	grantID    int64
	clientName string
	serverIDs  []int64 // nil means all
	disabled   []string
}

func (c *caller) maySee(serverID int64) bool {
	return c.serverIDs == nil || slices.Contains(c.serverIDs, serverID)
}

func (c *caller) mayUse(t *tool) bool {
	return c.user.Role.Can(t.Permission) && !slices.Contains(c.disabled, t.Name)
}

// Enabled reports whether the gateway answers requests.
func (g *Gateway) Enabled(ctx context.Context) error {
	if g.issuer == "" {
		return ErrNotConfigured
	}
	var on bool
	if err := g.pool.QueryRow(ctx, `SELECT enabled FROM mcp_settings`).Scan(&on); err != nil {
		return err
	}
	if !on {
		return ErrDisabled
	}
	return nil
}

// Register adds the protocol endpoints. wrap is applied to each of them.
func (g *Gateway) Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	handle := func(pattern string, h http.Handler) {
		mux.Handle(pattern, wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			err := g.Enabled(r.Context())
			if errors.Is(err, ErrDisabled) || errors.Is(err, ErrNotConfigured) {
				http.NotFound(w, r)
				return
			} else if err != nil {
				g.log.Error("read AI settings", "error", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
			h.ServeHTTP(w, r)
		})))
	}
	protected := auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
		Resource: g.resource(), AuthorizationServers: []string{g.issuer}, ScopesSupported: []string{scopeRead},
		BearerMethodsSupported: []string{"header"}, ResourceName: "Simple Panel",
	})
	handle("GET "+ResourceMetadata, protected)
	handle("GET "+ResourceMetadata+Path, protected)
	handle("GET "+ServerMetadata, http.HandlerFunc(g.serveMetadata))
	handle("POST "+TokenPath, http.HandlerFunc(g.serveToken))
	handle("POST "+RegisterPath, http.HandlerFunc(g.serveRegister))
	handle("POST "+RevokePath, http.HandlerFunc(g.serveRevoke))

	stream := mcp.NewStreamableHTTPHandler(g.serverFor, &mcp.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true, MaxRequestBodyBytes: 256 << 10, PropagateRequestCancellation: true,
		// The check compares Host with the local address and would refuse every
		// request from a reverse proxy on this machine. Origin is checked for the
		// whole control plane, and a bearer token is always required.
		DisableLocalhostProtection: true,
	})
	handle(Path, auth.RequireBearerToken(g.verify, &auth.RequireBearerTokenOptions{
		ResourceMetadataURL: g.issuer + ResourceMetadata + Path, Scopes: []string{scopeRead},
	})(stream))
}

// verify looks the token up on every request, so revoking it, deactivating the
// user or changing a role takes effect immediately.
func (g *Gateway) verify(ctx context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
	c := &caller{}
	var expires time.Time
	var stale bool
	u := &c.user
	err := g.pool.QueryRow(ctx, `SELECT u.id, u.email, u.name, u.role, u.active, u.created_at, u.totp_enabled,
			g.id, c.name, g.server_ids, s.disabled_tools, t.expires_at,
			g.last_used_at IS NULL OR g.last_used_at < now() - interval '1 minute'
		FROM mcp_tokens t JOIN mcp_grants g ON g.id = t.grant_id JOIN users u ON u.id = g.user_id
			JOIN mcp_clients c ON c.client_id = g.client_id CROSS JOIN mcp_settings s
		WHERE t.token_hash = $1 AND t.kind = 'access' AND t.expires_at > now()
			AND g.revoked_at IS NULL AND g.resource = $2 AND u.active`, hash(token), g.resource()).
		Scan(&u.ID, &u.Email, &u.Name, &u.Role, &u.Active, &u.CreatedAt, &u.TwoFactor,
			&c.grantID, &c.clientName, &c.serverIDs, &c.disabled, &expires, &stale)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, auth.ErrInvalidToken
	}
	if err == nil && stale {
		_, err = g.pool.Exec(ctx, `UPDATE mcp_grants SET last_used_at = now() WHERE id = $1`, c.grantID)
	}
	if err != nil {
		g.log.Error("verify AI token", "error", err)
		return nil, errors.New("internal error") // sent to the client
	}
	return &auth.TokenInfo{Scopes: []string{scopeRead}, Expiration: expires, Extra: map[string]any{"caller": c}}, nil
}

// Settings and connected clients, used by the dashboard.

type Overview struct {
	Configured bool         `json:"configured"`
	Enabled    bool         `json:"enabled"`
	Endpoint   string       `json:"endpoint"`
	Tools      []ToolStatus `json:"tools"`
}

type ToolStatus struct {
	ToolInfo
	Enabled bool `json:"enabled"`
}

func (g *Gateway) Overview(ctx context.Context) (Overview, error) {
	o := Overview{Configured: g.issuer != ""}
	if o.Configured {
		o.Endpoint = g.resource()
	}
	var disabled []string
	if err := g.pool.QueryRow(ctx, `SELECT enabled, disabled_tools FROM mcp_settings`).Scan(&o.Enabled, &disabled); err != nil {
		return o, err
	}
	for _, t := range registry {
		o.Tools = append(o.Tools, ToolStatus{t.ToolInfo, !slices.Contains(disabled, t.Name)})
	}
	return o, nil
}

func (g *Gateway) SetEnabled(ctx context.Context, actor identity.Actor, on bool) error {
	if on && g.issuer == "" {
		return ErrNotConfigured
	}
	return g.changeSettings(ctx, actor, `UPDATE mcp_settings SET enabled = $1`, on, "mcp.settings", map[string]any{"enabled": on})
}

func (g *Gateway) SetToolEnabled(ctx context.Context, actor identity.Actor, name string, on bool) error {
	if findTool(name) == nil {
		return ErrUnknownTool
	}
	sql := `UPDATE mcp_settings SET disabled_tools = array_append(array_remove(disabled_tools, $1), $1)`
	if on {
		sql = `UPDATE mcp_settings SET disabled_tools = array_remove(disabled_tools, $1)`
	}
	return g.changeSettings(ctx, actor, sql, name, "mcp.tool", map[string]any{"tool": name, "enabled": on})
}

func (g *Gateway) changeSettings(ctx context.Context, actor identity.Actor, sql string, arg any, action string, details map[string]any) error {
	return pgx.BeginFunc(ctx, g.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, sql, arg); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{ActorID: &actor.ID, Action: action, TargetType: "mcp", IP: actor.IP, Details: details})
	})
}

// Connection is a client that a user has connected.
type Connection struct {
	ID         int64      `json:"id"`
	ClientName string     `json:"client_name"`
	ClientID   string     `json:"client_id"`
	UserID     int64      `json:"user_id"`
	UserEmail  string     `json:"user_email"`
	ServerIDs  []int64    `json:"server_ids"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	Tools      []string   `json:"tools"`
}

// Connections lists clients that can still get in: the actor's own, or
// everyone's for those who manage AI access.
func (g *Gateway) Connections(ctx context.Context, actor identity.Actor, before int64, limit int) ([]Connection, error) {
	var disabled []string
	if err := g.pool.QueryRow(ctx, `SELECT disabled_tools FROM mcp_settings`).Scan(&disabled); err != nil {
		return nil, err
	}
	rows, err := g.pool.Query(ctx, `SELECT g.id, c.name, c.client_id, u.id, u.email, u.role, g.server_ids, g.created_at, g.last_used_at
		FROM mcp_grants g JOIN mcp_clients c USING (client_id) JOIN users u ON u.id = g.user_id
		WHERE g.id < $1 AND (g.user_id = $3 OR $4) AND g.revoked_at IS NULL AND EXISTS (
			SELECT FROM mcp_tokens t WHERE t.grant_id = g.id AND t.kind <> 'code' AND t.used_at IS NULL AND t.expires_at > now())
		ORDER BY g.id DESC LIMIT $2`, before, limit, actor.ID, actor.Role.Can(identity.ManageAI))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Connection, error) {
		c := Connection{Tools: []string{}}
		var role identity.Role
		err := row.Scan(&c.ID, &c.ClientName, &c.ClientID, &c.UserID, &c.UserEmail, &role, &c.ServerIDs, &c.CreatedAt, &c.LastUsedAt)
		user := caller{user: identity.User{Role: role}, disabled: disabled}
		for _, t := range registry {
			if user.mayUse(t) {
				c.Tools = append(c.Tools, t.Name)
			}
		}
		return c, err
	})
}

// Disconnect revokes a client's access at once.
func (g *Gateway) Disconnect(ctx context.Context, actor identity.Actor, id int64) error {
	return pgx.BeginFunc(ctx, g.pool, func(tx pgx.Tx) error {
		var name string
		err := tx.QueryRow(ctx, `UPDATE mcp_grants g SET revoked_at = now() FROM mcp_clients c
			WHERE c.client_id = g.client_id AND g.id = $1 AND g.revoked_at IS NULL AND (g.user_id = $2 OR $3) RETURNING c.name`,
			id, actor.ID, actor.Role.Can(identity.ManageAI)).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{ActorID: &actor.ID, Action: "mcp.disconnect", TargetType: "mcp_client",
			TargetID: &id, IP: actor.IP, Details: map[string]any{"client": name}})
	})
}

// DeleteExpired removes tokens and abandoned registrations, and activity older
// than retention.
func (g *Gateway) DeleteExpired(ctx context.Context, retention time.Duration) (deleted int64, err error) {
	for _, step := range []struct {
		sql  string
		args []any
	}{
		// Used refresh tokens stay until they expire, to recognize a stolen copy.
		{`DELETE FROM mcp_tokens WHERE expires_at < now() - interval '1 day'`, nil},
		{`DELETE FROM mcp_grants g WHERE created_at < now() - interval '1 day' AND NOT EXISTS (SELECT FROM mcp_tokens t WHERE t.grant_id = g.id)`, nil},
		{`DELETE FROM mcp_clients c WHERE created_at < now() - interval '1 day' AND NOT EXISTS (SELECT FROM mcp_grants g WHERE g.client_id = c.client_id)`, nil},
		{`DELETE FROM mcp_activity WHERE created_at < $1`, []any{time.Now().Add(-retention)}},
	} {
		tag, err := g.pool.Exec(ctx, step.sql, step.args...)
		if err != nil {
			return deleted, err
		}
		deleted += tag.RowsAffected()
	}
	return deleted, nil
}
