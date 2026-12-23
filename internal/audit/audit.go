// Package audit records and lists security-relevant actions.
package audit

import (
	"context"
	"net/netip"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/devsnurul/simple_panel/internal/database"
)

// Entry describes one action. Details must never contain secrets.
type Entry struct {
	ActorID    *int64
	Action     string
	TargetType string
	TargetID   *int64
	IP         netip.Addr
	Details    map[string]any
}

type Record struct {
	ID         int64          `json:"id"`
	CreatedAt  time.Time      `json:"created_at"`
	ActorID    *int64         `json:"actor_id"`
	ActorEmail *string        `json:"actor_email"`
	Action     string         `json:"action"`
	TargetType string         `json:"target_type"`
	TargetID   *int64         `json:"target_id"`
	IP         *netip.Addr    `json:"ip"`
	Details    map[string]any `json:"details"`
}

// Write stores an entry. Pass the transaction of the change being recorded so
// that neither exists without the other.
func Write(ctx context.Context, db database.DB, e Entry) error {
	if e.Details == nil {
		e.Details = map[string]any{}
	}
	var ip *netip.Addr
	if e.IP.IsValid() {
		ip = &e.IP
	}
	_, err := db.Exec(ctx, `INSERT INTO audit_logs (actor_id, action, target_type, target_id, ip, details)
		VALUES ($1, $2, $3, $4, $5, $6)`, e.ActorID, e.Action, e.TargetType, e.TargetID, ip, e.Details)
	return err
}

// List returns records with an ID below before, newest first.
func List(ctx context.Context, db database.DB, before int64, limit int) ([]Record, error) {
	rows, err := db.Query(ctx, `SELECT a.id, a.created_at, a.actor_id, u.email AS actor_email,
			a.action, a.target_type, a.target_id, a.ip, a.details
		FROM audit_logs a LEFT JOIN users u ON u.id = a.actor_id
		WHERE a.id < $1 ORDER BY a.id DESC LIMIT $2`, before, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Record])
}
