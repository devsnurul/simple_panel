// Package servers manages enrolled servers and their agent connections.
package servers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/devsnurul/simple_panel/internal/agentproto"
	"github.com/devsnurul/simple_panel/internal/audit"
	"github.com/devsnurul/simple_panel/internal/identity"
	"github.com/devsnurul/simple_panel/internal/version"
)

const (
	enrollmentLifetime = 15 * time.Minute
	warningPercent     = 90
	maxChartPoints     = 120

	MetricsRetention = 7 * 24 * time.Hour
)

var (
	ErrNotFound      = errors.New("server not found")
	ErrNameTaken     = errors.New("server name already in use")
	ErrInvalidToken  = errors.New("enrollment token is invalid or has expired")
	ErrNotConfirmed  = errors.New("server name does not match")
	ErrOffline       = errors.New("server is offline")
	ErrUnsupported   = errors.New("the agent does not support this operation")
	ErrAgentTimedOut = errors.New("the agent did not answer in time")
)

type Status string

const (
	Pending Status = "pending" // never enrolled
	Offline Status = "offline"
	Warning Status = "warning"
	Healthy Status = "healthy"
)

type Server struct {
	ID           int64                  `json:"id"`
	Name         string                 `json:"name"`
	Status       Status                 `json:"status"`
	System       *agentproto.SystemInfo `json:"system"`
	AgentVersion string                 `json:"agent_version"`
	Capabilities []string               `json:"capabilities"`
	Metrics      *agentproto.Metrics    `json:"metrics"`
	LastSeenAt   *time.Time             `json:"last_seen_at"`
	CreatedAt    time.Time              `json:"created_at"`
}

// Problems says in words why the server needs attention.
func (s Server) Problems() []string {
	problems := []string{}
	switch s.Status {
	case Offline:
		problems = append(problems, "The server is offline.")
	case Warning:
		if p := s.Metrics.MemoryPercent(); p >= warningPercent {
			problems = append(problems, fmt.Sprintf("Memory is %.0f%% full.", p))
		}
		if p := s.Metrics.DiskPercent(); p >= warningPercent {
			problems = append(problems, fmt.Sprintf("The disk is %.0f%% full.", p))
		}
	}
	return problems
}

// Periods are the ranges History is offered for.
var Periods = map[string]time.Duration{"1h": time.Hour, "24h": 24 * time.Hour, "7d": MetricsRetention}

const serverColumns = `id, name, public_key IS NOT NULL, system, agent_version, capabilities, metrics, last_seen_at, created_at`

type Service struct {
	pool *pgxpool.Pool
	log  *slog.Logger

	mu     sync.Mutex
	conns  map[int64]*connection
	closed bool
}

func NewService(pool *pgxpool.Pool, log *slog.Logger) *Service {
	return &Service{pool: pool, log: log, conns: map[int64]*connection{}}
}

func (s *Service) scan(row pgx.CollectableRow) (Server, error) {
	var v Server
	var enrolled bool
	err := row.Scan(&v.ID, &v.Name, &enrolled, &v.System, &v.AgentVersion, &v.Capabilities, &v.Metrics, &v.LastSeenAt, &v.CreatedAt)
	switch {
	case !enrolled:
		v.Status = Pending
	case s.connection(v.ID) == nil:
		v.Status = Offline
	case v.Metrics != nil && (v.Metrics.MemoryPercent() >= warningPercent || v.Metrics.DiskPercent() >= warningPercent):
		v.Status = Warning
	default:
		v.Status = Healthy
	}
	return v, err
}

// Enrollment is shown once, when a token is issued.
type Enrollment struct {
	Server    Server    `json:"server"`
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	Installer string    `json:"installer_url"` // empty when this build is not a release
}

// Create registers a server and issues its enrollment token. An empty actor is the
// command line on the panel's own machine.
func (s *Service) Create(ctx context.Context, actor identity.Actor, name string) (e Enrollment, err error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 100 || !utf8.ValidString(name) || strings.ContainsRune(name, 0) {
		return e, identity.ValidationError{"name": "Enter a name of up to 100 characters."}
	}
	var actorID *int64
	if actor.ID != 0 {
		actorID = &actor.ID
	}
	e.Token, e.ExpiresAt, e.Installer = rand.Text(), time.Now().Add(enrollmentLifetime), version.InstallerURL()
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, `INSERT INTO servers (name, enrollment_token_hash, enrollment_expires_at)
			VALUES ($1, $2, $3) RETURNING `+serverColumns, name, hash(e.Token), e.ExpiresAt)
		e.Server, err = pgx.CollectExactlyOneRow(rows, s.scan)
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23505" {
			return ErrNameTaken
		}
		if err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{ActorID: actorID, Action: "server.create", TargetType: "server",
			TargetID: &e.Server.ID, IP: actor.IP, Details: map[string]any{"name": name}})
	})
	return e, err
}

// IssueToken lets a new agent take over the server. The current agent keeps
// working until that happens.
func (s *Service) IssueToken(ctx context.Context, actor identity.Actor, id int64) (e Enrollment, err error) {
	e.Token, e.ExpiresAt, e.Installer = rand.Text(), time.Now().Add(enrollmentLifetime), version.InstallerURL()
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, `UPDATE servers SET enrollment_token_hash = $2, enrollment_expires_at = $3
			WHERE id = $1 RETURNING `+serverColumns, id, hash(e.Token), e.ExpiresAt)
		if e.Server, err = pgx.CollectExactlyOneRow(rows, s.scan); err != nil {
			return notFound(err)
		}
		return audit.Write(ctx, tx, audit.Entry{ActorID: &actor.ID, Action: "server.enrollment_token", TargetType: "server",
			TargetID: &id, IP: actor.IP})
	})
	return e, err
}

// Enroll consumes a token and binds the agent's key to the server.
func (s *Service) Enroll(ctx context.Context, r agentproto.EnrollRequest, ip netip.Addr) (id int64, err error) {
	if !agentproto.Verify(r.PublicKey, agentproto.EnrollmentProof(r.Token, r.PublicKey), r.Signature) {
		return 0, ErrInvalidToken
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `UPDATE servers SET public_key = $2, next_public_key = NULL,
				enrollment_token_hash = NULL, enrollment_expires_at = NULL
			WHERE enrollment_token_hash = $1 AND enrollment_expires_at > now() RETURNING id`, hash(r.Token), r.PublicKey).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidToken
		} else if err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{Action: "server.enroll", TargetType: "server", TargetID: &id, IP: ip})
	})
	if err == nil {
		s.disconnect(id)
	}
	return id, err
}

// List returns servers with an ID below before, newest first.
func (s *Service) List(ctx context.Context, before int64, limit int) ([]Server, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+serverColumns+` FROM servers WHERE id < $1 ORDER BY id DESC LIMIT $2`, before, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, s.scan)
}

func (s *Service) Get(ctx context.Context, id int64) (Server, error) {
	rows, _ := s.pool.Query(ctx, `SELECT `+serverColumns+` FROM servers WHERE id = $1`, id)
	v, err := pgx.CollectExactlyOneRow(rows, s.scan)
	return v, notFound(err)
}

// Delete removes a server and revokes its agent. The caller must repeat the
// name, which guards against removing the wrong one.
func (s *Service) Delete(ctx context.Context, actor identity.Actor, id int64, confirmName string) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var name string
		if err := tx.QueryRow(ctx, `SELECT name FROM servers WHERE id = $1 FOR UPDATE`, id).Scan(&name); err != nil {
			return notFound(err)
		}
		if name != confirmName {
			return ErrNotConfirmed
		}
		if _, err := tx.Exec(ctx, `DELETE FROM servers WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{ActorID: &actor.ID, Action: "server.delete", TargetType: "server",
			TargetID: &id, IP: actor.IP, Details: map[string]any{"name": name}})
	})
	if err == nil {
		s.disconnect(id)
	}
	return err
}

// Point is an average over one chart interval.
type Point struct {
	Time      time.Time `json:"time"`
	CPU       float64   `json:"cpu"`
	Memory    float64   `json:"memory"`
	Disk      float64   `json:"disk"`
	NetworkRx float64   `json:"network_rx"`
	NetworkTx float64   `json:"network_tx"`
}

// History returns metrics for the given period, oldest first.
func (s *Service) History(ctx context.Context, id int64, period time.Duration) ([]Point, error) {
	if _, err := s.Get(ctx, id); err != nil {
		return nil, err
	}
	step := max(period/maxChartPoints, time.Minute)
	rows, err := s.pool.Query(ctx, `SELECT date_bin(make_interval(secs => $3), recorded_at, 'epoch') AS bucket,
			avg(cpu), avg(memory), avg(disk), avg(network_rx)::float8, avg(network_tx)::float8
		FROM server_metrics WHERE server_id = $1 AND recorded_at > $2
		GROUP BY bucket ORDER BY bucket`, id, time.Now().Add(-period), step.Seconds())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Point])
}

func (s *Service) DeleteOldMetrics(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM server_metrics WHERE recorded_at < $1`, time.Now().Add(-MetricsRetention))
	return tag.RowsAffected(), err
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func hash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
