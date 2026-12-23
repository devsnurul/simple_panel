// Package tasks is a durable background task queue stored in PostgreSQL.
//
// Delivery is at least once: a task whose process dies is run again, so every
// handler must be safe to repeat.
package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/devsnurul/simple_panel/internal/audit"
)

const (
	leaseLength  = 30 * time.Second
	heartbeat    = 5 * time.Second
	pollInterval = 5 * time.Second
	maxBackoff   = 10 * time.Minute
	maxLogLines  = 1000
)

var (
	ErrNotFound    = errors.New("task not found")
	ErrFinished    = errors.New("task has already finished")
	errCanceled    = errors.New("canceled")
	errInterrupted = errors.New("control plane stopped")
	errLeaseLost   = errors.New("task lease lost")
)

// Task is the public view of a task. The payload is left out because it may
// hold sensitive input.
type Task struct {
	ID              int64      `json:"id"`
	Kind            string     `json:"kind"`
	Status          string     `json:"status"`
	Progress        int        `json:"progress"`
	Error           string     `json:"error"`
	Attempts        int        `json:"attempts"`
	MaxAttempts     int        `json:"max_attempts"`
	CancelRequested bool       `json:"cancel_requested"`
	CreatedBy       *int64     `json:"created_by"`
	ServerID        *int64     `json:"server_id"`
	CreatedAt       time.Time  `json:"created_at"`
	FinishedAt      *time.Time `json:"finished_at"`
}

const taskColumns = `id, kind, status, progress, error, attempts, max_attempts, cancel_requested,
	created_by, server_id, created_at, finished_at`

type LogLine struct {
	ID        int64     `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	Message   string    `json:"message"`
}

// Handler does the work of one task. It must stop when ctx is done.
type Handler func(ctx context.Context, run *Run) error

type Kind struct {
	Handler     Handler
	Timeout     time.Duration
	MaxAttempts int
}

type Queue struct {
	pool    *pgxpool.Pool
	log     *slog.Logger
	kinds   map[string]Kind
	wake    chan struct{}
	backoff func(attempt int) time.Duration
}

func NewQueue(pool *pgxpool.Pool, log *slog.Logger, kinds map[string]Kind) *Queue {
	return &Queue{pool: pool, log: log, kinds: kinds, wake: make(chan struct{}, 1), backoff: func(attempt int) time.Duration {
		return min(5*time.Second<<min(attempt, 10), maxBackoff)
	}}
}

// Request describes a task to add. A repeated IdempotencyKey returns the
// existing task.
type Request struct {
	Kind           string
	Payload        any
	IdempotencyKey string
	CreatedBy      *int64
	ServerID       *int64
	IP             netip.Addr
}

// Enqueue stores a task, and an audit entry when a user asked for it.
func (q *Queue) Enqueue(ctx context.Context, r Request) (t Task, err error) {
	kind, ok := q.kinds[r.Kind]
	if !ok {
		return Task{}, fmt.Errorf("unknown task kind %q", r.Kind)
	}
	if r.Payload == nil {
		r.Payload = struct{}{}
	}
	payload, err := json.Marshal(r.Payload)
	if err != nil {
		return Task{}, err
	}
	err = pgx.BeginFunc(ctx, q.pool, func(tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, `INSERT INTO tasks (kind, payload, idempotency_key, created_by, max_attempts, server_id)
			VALUES ($1, $2, NULLIF($3, ''), $4, $5, $6) ON CONFLICT (idempotency_key) DO NOTHING
			RETURNING `+taskColumns, r.Kind, payload, r.IdempotencyKey, r.CreatedBy, kind.MaxAttempts, r.ServerID)
		t, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Task])
		if errors.Is(err, pgx.ErrNoRows) {
			rows, _ := tx.Query(ctx, `SELECT `+taskColumns+` FROM tasks WHERE idempotency_key = $1`, r.IdempotencyKey)
			t, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Task])
			return err
		}
		if err != nil || r.CreatedBy == nil {
			return err
		}
		details := map[string]any{"kind": r.Kind}
		if r.ServerID != nil {
			details["server_id"] = *r.ServerID
		}
		return audit.Write(ctx, tx, audit.Entry{ActorID: r.CreatedBy, Action: "task.create", TargetType: "task",
			TargetID: &t.ID, IP: r.IP, Details: details})
	})
	if err == nil {
		q.signal()
	}
	return t, err
}

func (q *Queue) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// List returns tasks with an ID below before, newest first. A serverID limits
// it to that server.
func (q *Queue) List(ctx context.Context, serverID *int64, before int64, limit int) ([]Task, error) {
	rows, err := q.pool.Query(ctx, `SELECT `+taskColumns+` FROM tasks
		WHERE id < $1 AND ($3::bigint IS NULL OR server_id = $3) ORDER BY id DESC LIMIT $2`, before, limit, serverID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Task])
}

func (q *Queue) Get(ctx context.Context, id int64) (Task, []LogLine, error) {
	rows, _ := q.pool.Query(ctx, `SELECT `+taskColumns+` FROM tasks WHERE id = $1`, id)
	t, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Task])
	if errors.Is(err, pgx.ErrNoRows) {
		return t, nil, ErrNotFound
	} else if err != nil {
		return t, nil, err
	}
	rows, _ = q.pool.Query(ctx, `SELECT id, created_at, message FROM task_logs WHERE task_id = $1 ORDER BY id LIMIT $2`, id, maxLogLines)
	lines, err := pgx.CollectRows(rows, pgx.RowToStructByPos[LogLine])
	return t, lines, err
}

// Cancel stops a queued task at once and asks a running one to stop.
func (q *Queue) Cancel(ctx context.Context, id, actorID int64, ip netip.Addr) error {
	return pgx.BeginFunc(ctx, q.pool, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `SELECT status FROM tasks WHERE id = $1 FOR UPDATE`, id).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status != "queued" && status != "running" {
			return ErrFinished
		}
		if _, err := tx.Exec(ctx, `UPDATE tasks SET cancel_requested = true,
				status = CASE status WHEN 'queued' THEN 'canceled' ELSE status END,
				finished_at = CASE status WHEN 'queued' THEN now() END
			WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{ActorID: &actorID, Action: "task.cancel", TargetType: "task", TargetID: &id, IP: ip})
	})
}

// DeleteFinishedBefore removes old task history.
func (q *Queue) DeleteFinishedBefore(ctx context.Context, t time.Time) (int64, error) {
	tag, err := q.pool.Exec(ctx, `DELETE FROM tasks WHERE finished_at < $1`, t)
	return tag.RowsAffected(), err
}

// Work runs tasks with the given concurrency until ctx is done, then returns
// interrupted tasks to the queue.
func (q *Queue) Work(ctx context.Context, workers int) {
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for ctx.Err() == nil {
				run, err := q.claim(ctx)
				if run != nil {
					q.execute(ctx, run)
					continue
				}
				if err != nil && ctx.Err() == nil {
					q.log.Error("claim task", "error", err)
				}
				select {
				case <-ctx.Done():
				case <-q.wake:
				case <-time.After(pollInterval):
				}
			}
		})
	}
	wg.Wait()
}

// Run is one attempt at a task.
type Run struct {
	TaskID   int64
	Kind     string
	Payload  json.RawMessage
	ServerID *int64

	attempt, maxAttempts int
	pool                 *pgxpool.Pool
}

// Log adds a line to the task's output. Never pass secrets.
func (r *Run) Log(ctx context.Context, format string, args ...any) error {
	_, err := r.pool.Exec(ctx, `INSERT INTO task_logs (task_id, message) VALUES ($1, $2)`, r.TaskID, clean(fmt.Sprintf(format, args...)))
	return err
}

// clean makes arbitrary program output storable as PostgreSQL text.
func clean(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "\uFFFD")
}

func (r *Run) Progress(ctx context.Context, percent int) error {
	_, err := r.pool.Exec(ctx, `UPDATE tasks SET progress = $3 WHERE id = $1 AND status = 'running' AND attempts = $2`,
		r.TaskID, r.attempt, percent)
	return err
}

func (q *Queue) claim(ctx context.Context) (*Run, error) {
	// Tasks abandoned by a dead worker that must not be tried again.
	if _, err := q.pool.Exec(ctx, `UPDATE tasks SET finished_at = now(),
			status = CASE WHEN cancel_requested THEN 'canceled' ELSE 'failed' END,
			error = CASE WHEN cancel_requested THEN '' ELSE 'worker stopped responding' END
		WHERE status = 'running' AND lease_expires_at < now() AND (cancel_requested OR attempts >= max_attempts)`); err != nil {
		return nil, err
	}
	run := &Run{pool: q.pool}
	err := q.pool.QueryRow(ctx, `UPDATE tasks SET status = 'running', attempts = attempts + 1, progress = 0,
			error = '', lease_expires_at = now() + make_interval(secs => $1)
		WHERE id = (SELECT id FROM tasks
			WHERE (status = 'queued' AND run_after <= now()) OR (status = 'running' AND lease_expires_at < now())
			ORDER BY run_after, id LIMIT 1 FOR UPDATE SKIP LOCKED)
		RETURNING id, kind, payload, server_id, attempts, max_attempts`, leaseLength.Seconds()).
		Scan(&run.TaskID, &run.Kind, &run.Payload, &run.ServerID, &run.attempt, &run.maxAttempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return run, nil
}

func (q *Queue) execute(parent context.Context, run *Run) {
	kind, known := q.kinds[run.Kind]
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)

	var wg sync.WaitGroup
	wg.Go(func() { q.keepLease(ctx, cancel, run) })

	err := fmt.Errorf("unknown task kind %q", run.Kind)
	if known {
		timed, stop := context.WithTimeout(ctx, kind.Timeout)
		err = call(timed, kind.Handler, run)
		if err != nil && errors.Is(timed.Err(), context.DeadlineExceeded) {
			err = fmt.Errorf("timed out after %s: %w", kind.Timeout, err)
		}
		stop()
	}
	if err != nil && parent.Err() != nil {
		err = errInterrupted
	} else if err != nil && ctx.Err() != nil {
		err = context.Cause(ctx)
	}
	cancel(nil)
	wg.Wait()

	// The outcome must be stored even while shutting down.
	saveCtx, stop := context.WithTimeout(context.WithoutCancel(parent), 10*time.Second)
	defer stop()
	if saveErr := q.finish(saveCtx, run, err); saveErr != nil {
		q.log.Error("store task result", "task_id", run.TaskID, "error", saveErr)
	}
}

func call(ctx context.Context, h Handler, run *Run) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	return h(ctx, run)
}

// keepLease extends the lease and stops the run when it is canceled or taken over.
func (q *Queue) keepLease(ctx context.Context, cancel context.CancelCauseFunc, run *Run) {
	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()
	renewed := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		var cancelRequested bool
		err := q.pool.QueryRow(ctx, `UPDATE tasks SET lease_expires_at = now() + make_interval(secs => $3)
			WHERE id = $1 AND attempts = $2 AND status = 'running' RETURNING cancel_requested`,
			run.TaskID, run.attempt, leaseLength.Seconds()).Scan(&cancelRequested)
		switch {
		case err == nil && cancelRequested:
			cancel(errCanceled)
			return
		case err == nil:
			renewed = time.Now()
		case errors.Is(err, pgx.ErrNoRows), time.Since(renewed) > leaseLength-heartbeat:
			cancel(errLeaseLost)
			return
		}
	}
}

func (q *Queue) finish(ctx context.Context, run *Run, err error) error {
	// Matching the attempt number stops a worker that lost its lease from
	// overwriting its successor's result.
	const where = ` WHERE id = $1 AND attempts = $2 AND status = 'running'`
	var sqlErr error
	switch {
	case err == nil:
		_, sqlErr = q.pool.Exec(ctx, `UPDATE tasks SET status = 'succeeded', progress = 100, finished_at = now()`+where, run.TaskID, run.attempt)
	case errors.Is(err, errCanceled):
		_, sqlErr = q.pool.Exec(ctx, `UPDATE tasks SET status = 'canceled', finished_at = now()`+where, run.TaskID, run.attempt)
	case errors.Is(err, errInterrupted):
		// Stopping the control plane is not the task's fault, so the attempt is returned.
		_, sqlErr = q.pool.Exec(ctx, `UPDATE tasks SET status = 'queued', attempts = attempts - 1`+where, run.TaskID, run.attempt)
	case run.attempt >= run.maxAttempts:
		q.log.Warn("task failed", "task_id", run.TaskID, "kind", run.Kind, "error", err)
		_, sqlErr = q.pool.Exec(ctx, `UPDATE tasks SET status = 'failed', error = $3, finished_at = now()`+where, run.TaskID, run.attempt, clean(err.Error()))
	default:
		_, sqlErr = q.pool.Exec(ctx, `UPDATE tasks SET status = 'queued', error = $3, run_after = now() + make_interval(secs => $4)`+where,
			run.TaskID, run.attempt, clean(err.Error()), q.backoff(run.attempt).Seconds())
	}
	return sqlErr
}
