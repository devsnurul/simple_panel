package servers

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/jackc/pgx/v5"

	"github.com/devsnurul/simple_panel/internal/agentproto"
	"github.com/devsnurul/simple_panel/internal/tasks"
)

const (
	authTimeout  = 10 * time.Second
	writeTimeout = 10 * time.Second
	// minHeartbeatGap keeps a misbehaving agent from flooding the database.
	minHeartbeatGap = agentproto.HeartbeatInterval / 3
)

var errUnauthorized = errors.New("unauthorized agent")

// connection is one authenticated agent.
type connection struct {
	serverID     int64
	key          []byte
	capabilities []string
	ws           *websocket.Conn

	mu      sync.Mutex
	pending map[string]chan agentproto.Message
}

func (s *Service) connection(id int64) *connection {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conns[id]
}

func (s *Service) disconnect(id int64) {
	if c := s.connection(id); c != nil {
		c.ws.CloseNow()
	}
}

// Close ends every agent connection and refuses new ones.
func (s *Service) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	for _, c := range s.conns {
		c.ws.CloseNow()
	}
}

// ServeAgent handles the agent's WebSocket for as long as it lasts.
func (s *Service) ServeAgent(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return // Accept has answered the request
	}
	defer ws.CloseNow()
	ws.SetReadLimit(agentproto.MaxMessageSize)
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	defer cancel()

	c, err := s.authenticate(ctx, ws)
	if err != nil {
		if errors.Is(err, errUnauthorized) {
			s.log.Warn("agent rejected", "remote", r.RemoteAddr)
			ws.Close(websocket.StatusPolicyViolation, "unauthorized")
		} else {
			s.log.Warn("agent sign-in failed", "error", err)
		}
		return
	}
	if !s.register(c) {
		return
	}
	s.log.Info("agent connected", "server_id", c.serverID)
	err = s.read(ctx, c)
	s.unregister(c)
	s.log.Info("agent disconnected", "server_id", c.serverID, "reason", err)
}

func (s *Service) authenticate(ctx context.Context, ws *websocket.Conn) (*connection, error) {
	ctx, cancel := context.WithTimeout(ctx, authTimeout)
	defer cancel()
	nonce := rand.Text()
	if err := write(ctx, ws, agentproto.Message{Type: agentproto.Challenge}, agentproto.ChallengePayload{Nonce: nonce}); err != nil {
		return nil, err
	}
	var m agentproto.Message
	if err := wsjson.Read(ctx, ws, &m); err != nil {
		return nil, err
	}
	hello, err := agentproto.Decode[agentproto.HelloPayload](m.Payload)
	if m.Type != agentproto.Hello || err != nil {
		return nil, errUnauthorized
	}
	var current, next []byte
	err = s.pool.QueryRow(ctx, `SELECT public_key, next_public_key FROM servers WHERE id = $1`, hello.ServerID).Scan(&current, &next)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errUnauthorized
	} else if err != nil {
		return nil, err
	}
	key, proof := current, agentproto.ConnectionProof(nonce, hello.ServerID)
	if agentproto.Verify(next, proof, hello.Signature) {
		key = next
	} else if !agentproto.Verify(current, proof, hello.Signature) {
		return nil, errUnauthorized
	}
	// Signing in with the pending key completes a rotation.
	tag, err := s.pool.Exec(ctx, `UPDATE servers SET public_key = $2,
			next_public_key = CASE WHEN next_public_key = $2 THEN NULL ELSE next_public_key END,
			system = $3, agent_version = $4, capabilities = $5, last_seen_at = now()
		WHERE id = $1 AND (public_key = $2 OR next_public_key = $2)`,
		hello.ServerID, key, hello.System, hello.Version, append([]string{}, hello.Capabilities...))
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, errUnauthorized
	}
	return &connection{serverID: hello.ServerID, key: key, capabilities: hello.Capabilities, ws: ws,
		pending: map[string]chan agentproto.Message{}}, write(ctx, ws, agentproto.Message{Type: agentproto.Welcome}, nil)
}

// register makes c the server's only connection.
func (s *Service) register(c *connection) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	if old := s.conns[c.serverID]; old != nil {
		old.ws.CloseNow()
	}
	s.conns[c.serverID] = c
	return true
}

func (s *Service) unregister(c *connection) {
	s.mu.Lock()
	if s.conns[c.serverID] == c {
		delete(s.conns, c.serverID)
	}
	s.mu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, reply := range c.pending {
		close(reply)
	}
	c.pending = nil
}

func (s *Service) read(ctx context.Context, c *connection) error {
	var lastHeartbeat time.Time
	for {
		var m agentproto.Message
		readCtx, cancel := context.WithTimeout(ctx, agentproto.SilenceLimit)
		err := wsjson.Read(readCtx, c.ws, &m)
		cancel()
		if err != nil {
			return err
		}
		switch m.Type {
		case agentproto.Response:
			c.mu.Lock()
			reply := c.pending[m.ID]
			delete(c.pending, m.ID)
			c.mu.Unlock()
			if reply != nil {
				reply <- m
			}
		case agentproto.Heartbeat:
			if time.Since(lastHeartbeat) < minHeartbeatGap {
				continue
			}
			lastHeartbeat = time.Now()
			metrics, err := agentproto.Decode[agentproto.Metrics](m.Payload)
			if err != nil {
				return err
			}
			if err := s.record(ctx, c, metrics); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unexpected message %q", m.Type)
		}
	}
}

// record stores a heartbeat. Matching the key ends connections of agents that
// were removed or replaced while signing in.
func (s *Service) record(ctx context.Context, c *connection, m agentproto.Metrics) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	tag, err := s.pool.Exec(ctx, `UPDATE servers SET metrics = $3, last_seen_at = now() WHERE id = $1 AND public_key = $2`, c.serverID, c.key, m)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errUnauthorized
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO server_metrics (server_id, recorded_at, cpu, memory, disk, network_rx, network_tx)
		VALUES ($1, date_trunc('minute', now()), $2, $3, $4, $5, $6) ON CONFLICT DO NOTHING`,
		c.serverID, m.CPUPercent, m.MemoryPercent(), m.DiskPercent(), m.NetworkRx, m.NetworkTx)
	return err
}

// AgentError is a failure reported by the agent itself.
type AgentError struct{ Message string }

func (e AgentError) Error() string { return "agent: " + e.Message }

// Call performs an operation on a server and waits for the result. The caller
// must have checked op.Permission.
func Call[In, Out agentproto.Validator](ctx context.Context, s *Service, serverID int64, op agentproto.Operation[In, Out], in In) (out Out, err error) {
	if err := in.Validate(); err != nil {
		return out, err
	}
	c := s.connection(serverID)
	if c == nil {
		if _, err := s.Get(ctx, serverID); err != nil {
			return out, err
		}
		return out, ErrOffline
	}
	if !slices.Contains(c.capabilities, op.Name) {
		return out, ErrUnsupported
	}

	id, reply := rand.Text(), make(chan agentproto.Message, 1)
	c.mu.Lock()
	if c.pending == nil {
		c.mu.Unlock()
		return out, ErrOffline
	}
	c.pending[id] = reply
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(ctx, op.Timeout)
	defer cancel()
	if err := write(ctx, c.ws, agentproto.Message{Type: agentproto.Request, ID: id, Operation: op.Name}, in); err != nil {
		return out, ErrOffline
	}
	select {
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return out, ErrAgentTimedOut
		}
		return out, ctx.Err()
	case m, ok := <-reply:
		if !ok {
			return out, ErrOffline
		}
		if m.Error != "" {
			return out, AgentError{m.Error[:min(len(m.Error), 500)]}
		}
		if out, err = agentproto.Decode[Out](m.Payload); err != nil {
			return out, AgentError{"sent an invalid result"}
		}
		return out, nil
	}
}

func write(ctx context.Context, ws *websocket.Conn, m agentproto.Message, payload any) (err error) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	if payload != nil {
		if m.Payload, err = json.Marshal(payload); err != nil {
			return err
		}
	}
	return wsjson.Write(ctx, ws, m)
}

// Rotation returns the task kind that replaces an agent's key.
func (s *Service) Rotation() tasks.Kind {
	return tasks.Kind{Timeout: time.Minute, MaxAttempts: 3, Handler: func(ctx context.Context, run *tasks.Run) error {
		if run.ServerID == nil {
			return ErrNotFound // removed while the task was waiting
		}
		id := *run.ServerID
		key, err := Call(ctx, s, id, agentproto.RotateCredentials, agentproto.Empty{})
		if err != nil {
			return err
		}
		if _, err := s.pool.Exec(ctx, `UPDATE servers SET next_public_key = $2 WHERE id = $1`, id, key.PublicKey); err != nil {
			return err
		}
		if err := run.Log(ctx, "The agent created a new key. Reconnecting it."); err != nil {
			return err
		}
		s.disconnect(id)
		for {
			if c := s.connection(id); c != nil && bytes.Equal(c.key, key.PublicKey) {
				return run.Log(ctx, "The agent signed in with the new key. The old key no longer works.")
			}
			select {
			case <-ctx.Done():
				return fmt.Errorf("the agent did not reconnect with its new key: %w", ctx.Err())
			case <-time.After(200 * time.Millisecond):
			}
		}
	}}
}
