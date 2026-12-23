package identity

import (
	"context"
	"errors"
	"net/netip"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/devsnurul/simple_panel/internal/audit"
)

var ErrSessionNotFound = errors.New("session not found")

// Session is a place where a user is signed in.
type Session struct {
	ID         int64       `json:"id"`
	CreatedAt  time.Time   `json:"created_at"`
	LastSeenAt time.Time   `json:"last_seen_at"`
	IP         *netip.Addr `json:"ip"` // where the sign-in came from
	UserAgent  string      `json:"user_agent"`
	Current    bool        `json:"current"`
}

// Sessions lists where the actor is signed in, newest first.
func (s *Service) Sessions(ctx context.Context, actor Actor, token string, before int64, limit int) ([]Session, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, created_at, last_seen_at, ip, user_agent, token_hash = $2 FROM sessions
		WHERE user_id = $1 AND id < $3 AND expires_at > now() AND last_seen_at > now() - make_interval(secs => $5)
		ORDER BY id DESC LIMIT $4`, actor.ID, hashToken(token), before, limit, sessionIdle.Seconds())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Session])
}

// EndSession signs the actor out in one place.
func (s *Service) EndSession(ctx context.Context, actor Actor, id int64) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM sessions WHERE id = $1 AND user_id = $2`, id, actor.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrSessionNotFound
		}
		return audit.Write(ctx, tx, audit.Entry{ActorID: &actor.ID, Action: "session.end", TargetType: "session", TargetID: &id, IP: actor.IP})
	})
}

// EndOtherSessions signs the actor out everywhere except here.
func (s *Service) EndOtherSessions(ctx context.Context, actor Actor, token string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1 AND token_hash <> $2`, actor.ID, hashToken(token))
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{ActorID: &actor.ID, Action: "session.end_others", TargetType: "user", TargetID: &actor.ID,
			IP: actor.IP, Details: map[string]any{"count": tag.RowsAffected()}})
	})
}
