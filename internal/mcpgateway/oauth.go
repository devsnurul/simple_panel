package mcpgateway

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/devsnurul/simple_panel/internal/audit"
	"github.com/devsnurul/simple_panel/internal/identity"
)

// This file is the OAuth 2.1 authorization server for the panel's own MCP
// endpoint. All clients are public, so PKCE is mandatory and refresh tokens
// rotate. Tokens are random and looked up on use, which makes revocation instant.

const (
	codeLifetime    = 5 * time.Minute
	accessLifetime  = time.Hour
	refreshLifetime = 30 * 24 * time.Hour
	// reuseGrace separates a client repeating a lost request from a thief.
	reuseGrace = 30 * time.Second
)

var pkceChallenge = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

func (g *Gateway) serveMetadata(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*") // public information
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                         g.issuer,
		"authorization_endpoint":                         g.issuer + AuthorizePath,
		"token_endpoint":                                 g.issuer + TokenPath,
		"registration_endpoint":                          g.issuer + RegisterPath,
		"revocation_endpoint":                            g.issuer + RevokePath,
		"scopes_supported":                               []string{scopeRead},
		"response_types_supported":                       []string{"code"},
		"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":               []string{"S256"},
		"token_endpoint_auth_methods_supported":          []string{"none"},
		"revocation_endpoint_auth_methods_supported":     []string{"none"},
		"client_id_metadata_document_supported":          true,
		"authorization_response_iss_parameter_supported": true,
	})
}

// Clients

type clientInfo struct {
	id, name     string
	redirectURIs []string
}

// checkRedirect allows https, and http to the user's own machine.
func checkRedirect(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || strings.Contains(raw, "#") || len(raw) > 2000 {
		return nil, false
	}
	return u, u.Scheme == "https" || (u.Scheme == "http" && isLocal(u))
}

func isLocal(u *url.URL) bool {
	ip, _ := netip.ParseAddr(u.Hostname())
	return u.Hostname() == "localhost" || ip.IsLoopback()
}

// redirectAllowed compares exactly, except for the port of a local address,
// which native applications choose when they start (RFC 8252, section 7.3).
func redirectAllowed(registered []string, requested string) bool {
	want, ok := checkRedirect(requested)
	if !ok {
		return false
	}
	return slices.ContainsFunc(registered, func(raw string) bool {
		if raw == requested {
			return true
		}
		have, ok := checkRedirect(raw)
		return ok && have.Scheme == "http" && want.Scheme == "http" && have.Hostname() == want.Hostname() &&
			have.EscapedPath() == want.EscapedPath() && have.RawQuery == want.RawQuery
	})
}

func newClient(id string, m oauthex.ClientRegistrationMetadata) (clientInfo, error) {
	name := strings.TrimSpace(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) { // also drops characters that reorder text
			return -1
		}
		return r
	}, strings.ToValidUTF8(m.ClientName, "")))
	if runes := []rune(name); len(runes) > 60 {
		name = string(runes[:60])
	}
	if name == "" {
		name = "Unnamed application"
	}
	if len(m.RedirectURIs) == 0 || len(m.RedirectURIs) > 20 {
		return clientInfo{}, errors.New("between 1 and 20 redirect_uris are required")
	}
	for _, raw := range m.RedirectURIs {
		if _, ok := checkRedirect(raw); !ok {
			return clientInfo{}, errors.New("redirect_uris must use https, or http on localhost")
		}
	}
	return clientInfo{id, name, m.RedirectURIs}, nil
}

func (g *Gateway) saveClient(ctx context.Context, c clientInfo) error {
	_, err := g.pool.Exec(ctx, `INSERT INTO mcp_clients (client_id, name, redirect_uris) VALUES ($1, $2, $3)
		ON CONFLICT (client_id) DO UPDATE SET name = EXCLUDED.name, redirect_uris = EXCLUDED.redirect_uris`, c.id, c.name, c.redirectURIs)
	return err
}

// client finds a registered client, or reads the document its ID points to.
func (g *Gateway) client(ctx context.Context, id string, refresh bool) (c clientInfo, err error) {
	if refresh && strings.HasPrefix(id, "https://") && len(id) <= 500 {
		u, err := url.Parse(id)
		if err != nil || strings.Trim(u.Path, "/") == "" || u.Fragment != "" || hasDotSegment(u) {
			return c, RequestError("The application's address is not valid.")
		}
		data, err := g.fetch(ctx, id)
		if err != nil {
			g.log.Warn("fetch AI client description", "client_id", id, "error", err)
			return c, RequestError("The application's description could not be loaded from " + u.Hostname() + ".")
		}
		var doc oauthex.ClientRegistrationMetadata
		var self struct {
			ClientID string `json:"client_id"`
		}
		if json.Unmarshal(data, &self) != nil || json.Unmarshal(data, &doc) != nil || self.ClientID != id {
			return c, RequestError("The application's description is not valid.")
		}
		if c, err = newClient(id, doc); err != nil {
			return c, RequestError("The application's description is not valid.")
		}
		return c, g.saveClient(ctx, c)
	}
	err = g.pool.QueryRow(ctx, `SELECT client_id, name, redirect_uris FROM mcp_clients WHERE client_id = $1`, storable(id)).
		Scan(&c.id, &c.name, &c.redirectURIs)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, RequestError("This application is not registered here. Remove it in your AI application and add it again.")
	}
	return c, err
}

// hasDotSegment finds "." and "..", which could make two IDs name one document.
func hasDotSegment(u *url.URL) bool {
	return slices.ContainsFunc(strings.Split(u.Path, "/"), func(s string) bool { return s == "." || s == ".." })
}

func (g *Gateway) serveRegister(w http.ResponseWriter, r *http.Request) {
	var m oauthex.ClientRegistrationMetadata
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&m); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "The body must be a JSON object.")
		return
	}
	c, err := newClient("sp_"+rand.Text(), m)
	if err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_redirect_uri", err.Error())
		return
	}
	if err := g.saveClient(r.Context(), c); err != nil {
		g.internalError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"client_id": c.id, "client_id_issued_at": time.Now().Unix(), "client_name": c.name, "redirect_uris": c.redirectURIs,
		"token_endpoint_auth_method": "none", "grant_types": []string{"authorization_code", "refresh_token"},
		"response_types": []string{"code"}, "scope": scopeRead,
	})
}

// Authorization

// RequestError is a problem with an authorization request, worded for the user.
type RequestError string

func (e RequestError) Error() string { return string(e) }

// AuthorizationRequest holds the parameters an application sent to AuthorizePath.
type AuthorizationRequest struct {
	ResponseType        string `json:"response_type"`
	ClientID            string `json:"client_id"`
	RedirectURI         string `json:"redirect_uri"`
	State               string `json:"state"`
	Resource            string `json:"resource"`
	CodeChallenge       string `json:"code_challenge"`
	CodeChallengeMethod string `json:"code_challenge_method"`
}

// Consent is what the user needs to know before deciding.
type Consent struct {
	ClientName string `json:"client_name"`
	// VerifiedHost is set when the application proved control of this host.
	VerifiedHost string `json:"verified_host"`
	RedirectHost string `json:"redirect_host"`
	// Local means any program on the user's computer could be asking.
	Local bool       `json:"local"`
	Tools []ToolInfo `json:"tools"`
}

func (g *Gateway) check(ctx context.Context, r AuthorizationRequest, refresh bool) (c clientInfo, err error) {
	if err := g.Enabled(ctx); err != nil {
		return c, err
	}
	if c, err = g.client(ctx, r.ClientID, refresh); err != nil {
		return c, err
	}
	switch {
	case !redirectAllowed(c.redirectURIs, r.RedirectURI):
		return c, RequestError("The application asked to return to an address it did not register.")
	case r.ResponseType != "code":
		return c, RequestError("The application asked for an unsupported kind of access.")
	case r.CodeChallengeMethod != "S256" || !pkceChallenge.MatchString(r.CodeChallenge):
		return c, RequestError("The application does not support secure sign-in (PKCE with S256).")
	case !g.rightResource(r.Resource):
		return c, RequestError("The application asked for access to a different address than this panel's.")
	case len(r.State) > 4000:
		return c, RequestError("The application's request is too long.")
	}
	return c, nil
}

// rightResource accepts a missing value, which older clients send. The token is
// bound to this panel in any case.
func (g *Gateway) rightResource(resource string) bool {
	return resource == "" || oauthex.MatchesResource([]string{g.resource()}, resource)
}

// Describe validates an authorization request for the consent page.
func (g *Gateway) Describe(ctx context.Context, actor identity.Actor, r AuthorizationRequest) (Consent, error) {
	c, err := g.check(ctx, r, true)
	if err != nil {
		return Consent{}, err
	}
	redirect, _ := checkRedirect(r.RedirectURI)
	consent := Consent{ClientName: c.name, RedirectHost: redirect.Host, Local: isLocal(redirect), Tools: []ToolInfo{}}
	if u, err := url.Parse(c.id); err == nil && u.Scheme == "https" {
		consent.VerifiedHost = u.Host
	}
	user := caller{user: actor.User}
	if err := g.pool.QueryRow(ctx, `SELECT disabled_tools FROM mcp_settings`).Scan(&user.disabled); err != nil {
		return consent, err
	}
	for _, t := range registry {
		if user.mayUse(t) {
			consent.Tools = append(consent.Tools, t.ToolInfo)
		}
	}
	return consent, nil
}

// Decide records the user's choice and returns where to send the browser.
// serverIDs limits the application to those servers; nil allows all.
func (g *Gateway) Decide(ctx context.Context, actor identity.Actor, r AuthorizationRequest, approve bool, serverIDs []int64) (string, error) {
	c, err := g.check(ctx, r, false)
	if err != nil {
		return "", err
	}
	redirect, _ := checkRedirect(r.RedirectURI)
	answer := redirect.Query()
	answer.Set("iss", g.issuer)
	if r.State != "" {
		answer.Set("state", r.State)
	}
	if !approve {
		answer.Set("error", "access_denied")
		redirect.RawQuery = answer.Encode()
		return redirect.String(), nil
	}
	if serverIDs != nil && (len(serverIDs) == 0 || len(serverIDs) > 1000) {
		return "", identity.ValidationError{"server_ids": "Choose at least one server."}
	}
	code := newToken()
	err = pgx.BeginFunc(ctx, g.pool, func(tx pgx.Tx) error {
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO mcp_grants (user_id, client_id, resource, server_ids) VALUES ($1, $2, $3, $4) RETURNING id`,
			actor.ID, c.id, g.resource(), serverIDs).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO mcp_tokens (token_hash, grant_id, kind, expires_at, code_challenge, redirect_uri)
			VALUES ($1, $2, 'code', $3, $4, $5)`, hash(code), id, time.Now().Add(codeLifetime), r.CodeChallenge, r.RedirectURI); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{ActorID: &actor.ID, Action: "mcp.connect", TargetType: "mcp_client", TargetID: &id,
			IP: actor.IP, Details: map[string]any{"client": c.name, "client_id": c.id, "server_ids": serverIDs}})
	})
	if err != nil {
		return "", err
	}
	answer.Set("code", code)
	redirect.RawQuery = answer.Encode()
	return redirect.String(), nil
}

// Tokens

func (g *Gateway) serveToken(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "The body must be form-encoded.")
		return
	}
	f := r.PostForm
	if !g.rightResource(f.Get("resource")) {
		oauthError(w, http.StatusBadRequest, "invalid_target", "Tokens are issued only for "+g.resource())
		return
	}
	var kind, presented string
	switch f.Get("grant_type") {
	case "authorization_code":
		kind, presented = "code", f.Get("code")
	case "refresh_token":
		kind, presented = "refresh", f.Get("refresh_token")
	default:
		oauthError(w, http.StatusBadRequest, "unsupported_grant_type", "Use authorization_code or refresh_token.")
		return
	}
	grantID, err := g.redeem(r.Context(), kind, presented, f)
	if errors.Is(err, errInvalidGrant) {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "The code or token is invalid, expired or already used.")
		return
	} else if err != nil {
		g.internalError(w, err)
		return
	}
	access, refresh := newToken(), newToken()
	now := time.Now()
	// The lock makes a simultaneous revocation wait, or this find nothing.
	tag, err := g.pool.Exec(r.Context(), `INSERT INTO mcp_tokens (token_hash, grant_id, kind, expires_at)
		SELECT v.hash, g.id, v.kind, v.expires FROM mcp_grants g,
			(VALUES ($2::bytea, 'access', $3::timestamptz), ($4::bytea, 'refresh', $5::timestamptz)) v (hash, kind, expires)
		WHERE g.id = $1 AND g.revoked_at IS NULL FOR SHARE OF g`,
		grantID, hash(access), now.Add(accessLifetime), hash(refresh), now.Add(refreshLifetime))
	if err != nil {
		g.internalError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "Access was revoked.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"access_token": access, "token_type": "Bearer",
		"expires_in": int(accessLifetime.Seconds()), "refresh_token": refresh, "scope": scopeRead})
}

var errInvalidGrant = errors.New("invalid grant")

// redeem uses up a code or refresh token. A second use means a copy exists, so
// it revokes everything issued from it.
func (g *Gateway) redeem(ctx context.Context, kind, token string, f url.Values) (grantID int64, err error) {
	var challenge, redirectURI *string
	err = g.pool.QueryRow(ctx, `UPDATE mcp_tokens t SET used_at = now() FROM mcp_grants g JOIN users u ON u.id = g.user_id
		WHERE t.grant_id = g.id AND t.token_hash = $1 AND t.kind = $2 AND t.used_at IS NULL AND t.expires_at > now()
			AND g.revoked_at IS NULL AND g.resource = $3 AND u.active
			AND g.client_id = $4 -- some clients omit it at first and then retry
		RETURNING g.id, t.code_challenge, t.redirect_uri`, hash(token), kind, g.resource(), storable(f.Get("client_id"))).
		Scan(&grantID, &challenge, &redirectURI)
	if errors.Is(err, pgx.ErrNoRows) {
		tag, err := g.pool.Exec(ctx, `UPDATE mcp_grants g SET revoked_at = now() FROM mcp_tokens t
			WHERE t.grant_id = g.id AND t.token_hash = $1 AND t.kind = $2 AND g.revoked_at IS NULL
				AND (t.kind = 'code' OR t.used_at < now() - make_interval(secs => $3)) AND t.used_at IS NOT NULL`,
			hash(token), kind, reuseGrace.Seconds())
		if err != nil {
			return 0, err
		}
		if tag.RowsAffected() > 0 {
			g.log.Warn("AI client token used twice; access revoked", "kind", kind)
		}
		return 0, errInvalidGrant
	} else if err != nil {
		return 0, err
	}
	if kind == "code" {
		sum := sha256.Sum256([]byte(f.Get("code_verifier")))
		if subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(*challenge)) != 1 ||
			f.Get("redirect_uri") != *redirectURI {
			return 0, errInvalidGrant
		}
	}
	return grantID, nil
}

// serveRevoke ends the whole connection, whichever of its tokens is presented.
func (g *Gateway) serveRevoke(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "The body must be form-encoded.")
		return
	}
	if _, err := g.pool.Exec(r.Context(), `UPDATE mcp_grants g SET revoked_at = now() FROM mcp_tokens t
		WHERE t.grant_id = g.id AND t.token_hash = $1 AND t.kind <> 'code' AND g.revoked_at IS NULL`, hash(r.PostForm.Get("token"))); err != nil {
		g.internalError(w, err)
		return
	}
	w.WriteHeader(http.StatusOK) // also for unknown tokens (RFC 7009)
}

func newToken() string { return rand.Text() + rand.Text() }

func hash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func (g *Gateway) internalError(w http.ResponseWriter, err error) {
	g.log.Error("AI gateway", "error", err)
	oauthError(w, http.StatusInternalServerError, "server_error", "Something went wrong.")
}

func oauthError(w http.ResponseWriter, status int, code, description string) {
	writeJSON(w, status, map[string]string{"error": code, "error_description": description})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
