package mcpgateway

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/devsnurul/simple_panel/internal/identity"
)

// Activity is the record of one tool call.
type Activity struct {
	ID         int64          `json:"id"`
	CreatedAt  time.Time      `json:"created_at"`
	UserEmail  string         `json:"user_email"`
	ClientName string         `json:"client_name"`
	Tool       string         `json:"tool"`
	Category   string         `json:"category"`
	ServerID   *int64         `json:"server_id"`
	Approval   string         `json:"approval"`
	Status     string         `json:"status"`
	TaskID     *int64         `json:"task_id"`
	Input      map[string]any `json:"input"`
	Result     string         `json:"result"`
	Error      string         `json:"error"`
	DurationMS int            `json:"duration_ms"`
}

func (g *Gateway) saveActivity(ctx context.Context, c *caller, a Activity) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := g.pool.Exec(ctx, `INSERT INTO mcp_activity (user_id, grant_id, client_name, tool, category, server_id,
			approval, status, task_id, input, result, error, duration_ms)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		c.user.ID, c.grantID, c.clientName, a.Tool, a.Category, a.ServerID, a.Approval, a.Status, a.TaskID, a.Input, a.Result, a.Error, a.DurationMS)
	return err
}

// Filter narrows activity. Empty fields match everything.
type Filter struct {
	Search string // part of a tool, client or user name
	Status string
}

// Activity lists calls newest first: the actor's own, or everyone's for those
// who manage AI access.
func (g *Gateway) Activity(ctx context.Context, actor identity.Actor, f Filter, before int64, limit int) ([]Activity, error) {
	pattern := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(shorten(f.Search)) + "%"
	rows, err := g.pool.Query(ctx, `SELECT a.id, a.created_at, u.email, a.client_name, a.tool, a.category, a.server_id,
			a.approval, a.status, a.task_id, a.input, a.result, a.error, a.duration_ms
		FROM mcp_activity a JOIN users u ON u.id = a.user_id
		WHERE a.id < $1 AND (a.user_id = $3 OR $4) AND ($5 = '' OR a.status = $5)
			AND (a.tool ILIKE $6 OR a.client_name ILIKE $6 OR u.email ILIKE $6)
		ORDER BY a.id DESC LIMIT $2`, before, limit, actor.ID, actor.Role.Can(identity.ManageAI), f.Status, pattern)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Activity])
}

// shorten limits text to about 200 bytes.
func shorten(s string) string {
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return storable(s)
}

// storable drops what PostgreSQL does not accept as text.
func storable(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\x00", "")
}
