// Package agent runs on a managed server. It connects to the control plane,
// reports health and performs registered operations, never arbitrary commands.
package agent

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math/rand/v2"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/devsnurul/simple_panel/internal/agentproto"
)

const (
	dialTimeout   = 20 * time.Second
	maxBackoff    = time.Minute
	maxConcurrent = 4
)

var errRejected = errors.New("the control plane rejected this agent's key; the server may have been removed or enrolled again")

// httpClient never follows redirects, which could carry a token to another host.
var httpClient = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// checkURL requires HTTPS unless the control plane is on this machine.
func checkURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || strings.Trim(u.Path, "/") != "" {
		return "", errors.New("the URL must look like https://panel.example.com")
	}
	ip, _ := netip.ParseAddr(u.Hostname())
	local := u.Hostname() == "localhost" || ip.IsLoopback()
	if u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return "", errors.New("the URL must use https")
	}
	return u.Scheme + "://" + u.Host, nil
}

// Enroll binds a new key to the server the token was issued for.
func Enroll(ctx context.Context, dir, rawURL, token string) error {
	base, err := checkURL(rawURL)
	if err != nil {
		return err
	}
	// Find out about permission problems before using up the token.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	probe, err := os.CreateTemp(dir, ".state-*")
	if err != nil {
		return err
	}
	probe.Close()
	os.Remove(probe.Name())

	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		return err
	}
	body, err := json.Marshal(agentproto.EnrollRequest{Token: token, PublicKey: public,
		Signature: ed25519.Sign(private, agentproto.EnrollmentProof(token, public))})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+agentproto.EnrollPath, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var answer struct {
		Data  agentproto.EnrollResponse `json:"data"`
		Error struct{ Message string }  `json:"error"`
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&answer)
	if resp.StatusCode != http.StatusOK || err != nil || answer.Data.ServerID == 0 {
		if answer.Error.Message != "" {
			return errors.New(answer.Error.Message)
		}
		return fmt.Errorf("unexpected answer from %s: %s", base, resp.Status)
	}
	return state{URL: base, ServerID: answer.Data.ServerID, Key: private}.save(dir)
}

// Agent keeps one server connected. Its exported fields must be set before Run.
type Agent struct {
	Dir      string
	Version  string
	Log      *slog.Logger
	System   agentproto.SystemInfo
	Collect  func(context.Context) (agentproto.Metrics, error)
	Services func(context.Context) (agentproto.ServiceList, error)
	Disabled []string // operations this server's administrator does not allow

	minBackoff time.Duration
	state      state
	stateMu    sync.Mutex
	handlers   map[string]agentproto.Handler
}

// Run stays connected until ctx is done.
func (a *Agent) Run(ctx context.Context) (err error) {
	if a.state, err = loadState(a.Dir); err != nil {
		return err
	}
	if a.minBackoff == 0 {
		a.minBackoff = time.Second
	}
	a.handlers = map[string]agentproto.Handler{}
	add := func(name string, h agentproto.Handler) { a.handlers[name] = h }
	add(agentproto.Handle(agentproto.ListServices, func(ctx context.Context, _ agentproto.Empty) (agentproto.ServiceList, error) {
		return a.Services(ctx)
	}))
	add(agentproto.Handle(agentproto.RotateCredentials, a.rotate))
	for _, name := range a.Disabled {
		if a.handlers[name] == nil {
			return fmt.Errorf("cannot disable unknown operation %q", name) // a typo must not leave it enabled
		}
		delete(a.handlers, name)
	}

	backoff := a.minBackoff
	for ctx.Err() == nil {
		welcomed, err := a.session(ctx)
		if ctx.Err() != nil {
			break
		}
		if welcomed {
			backoff = a.minBackoff
		}
		wait := backoff/2 + rand.N(backoff/2+1)
		a.Log.Warn("disconnected", "reason", err, "retry_in", wait.String())
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
		backoff = min(backoff*2, maxBackoff)
	}
	return nil
}

// session connects, trying a pending key first, and serves until disconnected.
func (a *Agent) session(ctx context.Context) (welcomed bool, err error) {
	a.stateMu.Lock()
	s := a.state
	a.stateMu.Unlock()
	if s.NextKey != nil {
		ws, err := a.connect(ctx, s, s.NextKey)
		if err == nil {
			s.Key, s.NextKey = s.NextKey, nil
		} else if errors.Is(err, errRejected) {
			s.NextKey = nil // the control plane never learned about it
		} else {
			return false, err
		}
		if saveErr := a.replaceState(s); saveErr != nil {
			if ws != nil {
				ws.CloseNow()
			}
			return false, saveErr
		}
		if ws != nil {
			return true, a.serve(ctx, ws)
		}
	}
	ws, err := a.connect(ctx, s, s.Key)
	if err != nil {
		return false, err
	}
	return true, a.serve(ctx, ws)
}

func (a *Agent) replaceState(s state) error {
	a.stateMu.Lock()
	defer a.stateMu.Unlock()
	if err := s.save(a.Dir); err != nil {
		return err
	}
	a.state = s
	return nil
}

func (a *Agent) connect(ctx context.Context, s state, key ed25519.PrivateKey) (_ *websocket.Conn, err error) {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, s.URL+agentproto.ConnectPath, &websocket.DialOptions{HTTPClient: httpClient})
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			ws.CloseNow()
		}
	}()
	ws.SetReadLimit(agentproto.MaxMessageSize)
	var m agentproto.Message
	var challenge agentproto.ChallengePayload
	if err := wsjson.Read(ctx, ws, &m); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(m.Payload, &challenge); err != nil || m.Type != agentproto.Challenge {
		return nil, errors.New("unexpected greeting")
	}
	hello := agentproto.HelloPayload{ServerID: s.ServerID, Version: a.Version, System: a.System,
		Capabilities: slices.Sorted(maps.Keys(a.handlers)),
		Signature:    ed25519.Sign(key, agentproto.ConnectionProof(challenge.Nonce, s.ServerID))}
	if err := send(ctx, ws, agentproto.Message{Type: agentproto.Hello}, hello); err != nil {
		return nil, err
	}
	if err := wsjson.Read(ctx, ws, &m); websocket.CloseStatus(err) == websocket.StatusPolicyViolation {
		return nil, errRejected
	} else if err != nil {
		return nil, err
	}
	if m.Type != agentproto.Welcome {
		return nil, errors.New("unexpected answer to sign-in")
	}
	a.Log.Info("connected", "server_id", s.ServerID)
	return ws, nil
}

func (a *Agent) serve(ctx context.Context, ws *websocket.Conn) error {
	ctx, cancel := context.WithCancelCause(ctx)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel(nil)
	defer ws.CloseNow()
	wg.Go(func() { cancel(a.heartbeat(ctx, ws)) })

	slots := make(chan struct{}, maxConcurrent)
	for {
		var m agentproto.Message
		if err := wsjson.Read(ctx, ws, &m); err != nil {
			if cause := context.Cause(ctx); cause != nil {
				return cause
			}
			return err
		}
		if m.Type != agentproto.Request {
			return fmt.Errorf("unexpected message %q", m.Type)
		}
		answer := agentproto.Message{Type: agentproto.Response, ID: m.ID}
		select {
		case slots <- struct{}{}:
			wg.Go(func() {
				defer func() { <-slots }()
				result, err := a.perform(ctx, m)
				if err != nil {
					answer.Error, result = err.Error(), nil
				}
				if err := send(ctx, ws, answer, result); err != nil {
					cancel(err)
				}
			})
		default:
			answer.Error = "too many operations at once"
			if err := send(ctx, ws, answer, nil); err != nil {
				return err
			}
		}
	}
}

func (a *Agent) perform(ctx context.Context, m agentproto.Message) (result any, err error) {
	h := a.handlers[m.Operation]
	if h == nil {
		return nil, errors.New("operation is not allowed on this server")
	}
	defer func() {
		if p := recover(); p != nil {
			err = errors.New("operation crashed")
			a.Log.Error("operation crashed", "operation", m.Operation, "panic", p)
		}
	}()
	result, err = h(ctx, m.Payload)
	a.Log.Info("operation", "name", m.Operation, "id", m.ID, "error", err)
	return result, err
}

func (a *Agent) heartbeat(ctx context.Context, ws *websocket.Conn) error {
	ticker := time.NewTicker(agentproto.HeartbeatInterval)
	defer ticker.Stop()
	for {
		m, err := a.Collect(ctx)
		if err != nil {
			return fmt.Errorf("collect metrics: %w", err)
		}
		if err := send(ctx, ws, agentproto.Message{Type: agentproto.Heartbeat}, m); err != nil {
			return err
		}
		pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err = ws.Ping(pingCtx)
		cancel()
		if err != nil {
			return fmt.Errorf("control plane is not answering: %w", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (a *Agent) rotate(context.Context, agentproto.Empty) (agentproto.NewKey, error) {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		return agentproto.NewKey{}, err
	}
	a.stateMu.Lock()
	s := a.state
	a.stateMu.Unlock()
	s.NextKey = private
	return agentproto.NewKey{PublicKey: public}, a.replaceState(s)
}

func send(ctx context.Context, ws *websocket.Conn, m agentproto.Message, payload any) (err error) {
	if payload != nil {
		if m.Payload, err = json.Marshal(payload); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return wsjson.Write(ctx, ws, m)
}
