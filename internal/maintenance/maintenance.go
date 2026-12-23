// Package maintenance removes data that is past its retention period.
package maintenance

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/devsnurul/simple_panel/internal/identity"
	"github.com/devsnurul/simple_panel/internal/mcpgateway"
	"github.com/devsnurul/simple_panel/internal/servers"
	"github.com/devsnurul/simple_panel/internal/tasks"
)

const (
	CleanupKind   = "maintenance.cleanup"
	taskRetention = 30 * 24 * time.Hour
)

// Cleanup returns the cleanup task kind. The queue is passed as a function
// because it is built from the kinds it runs.
func Cleanup(pool *pgxpool.Pool, users *identity.Service, fleet *servers.Service, ai *mcpgateway.Gateway, queue func() *tasks.Queue, auditRetention time.Duration) tasks.Kind {
	return tasks.Kind{Timeout: 10 * time.Minute, MaxAttempts: 3, Handler: func(ctx context.Context, run *tasks.Run) error {
		steps := []struct {
			name string
			do   func() (int64, error)
		}{
			{"expired sessions", func() (int64, error) { return users.DeleteExpiredSessions(ctx) }},
			{"audit entries past retention", func() (int64, error) {
				tag, err := pool.Exec(ctx, `DELETE FROM audit_logs WHERE created_at < $1`, time.Now().Add(-auditRetention))
				return tag.RowsAffected(), err
			}},
			{"old server metrics", func() (int64, error) { return fleet.DeleteOldMetrics(ctx) }},
			{"expired AI access and activity records", func() (int64, error) { return ai.DeleteExpired(ctx, auditRetention) }},
			{"old finished tasks", func() (int64, error) {
				return queue().DeleteFinishedBefore(ctx, time.Now().Add(-taskRetention))
			}},
		}
		for i, step := range steps {
			n, err := step.do()
			if err != nil {
				return err
			}
			if err := run.Log(ctx, "Removed %d %s", n, step.name); err != nil {
				return err
			}
			if err := run.Progress(ctx, (i+1)*100/len(steps)); err != nil {
				return err
			}
		}
		return nil
	}}
}

// Schedule queues one cleanup per day until ctx is done. The dated key keeps
// restarts from queueing it again.
func Schedule(ctx context.Context, queue *tasks.Queue, log *slog.Logger) {
	for {
		key := CleanupKind + ":" + time.Now().UTC().Format(time.DateOnly)
		if _, err := queue.Enqueue(ctx, tasks.Request{Kind: CleanupKind, IdempotencyKey: key}); err != nil && ctx.Err() == nil {
			log.Error("schedule cleanup", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Hour):
		}
	}
}
