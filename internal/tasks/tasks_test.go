package tasks

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/devsnurul/simple_panel/internal/database/dbtest"
)

func start(t *testing.T, kind Kind) (*Queue, *pgxpool.Pool, context.CancelFunc) {
	t.Helper()
	t.Parallel()
	pool := dbtest.New(t)
	q := NewQueue(pool, slog.New(slog.DiscardHandler), map[string]Kind{"test": kind})
	q.backoff = func(int) time.Duration { return 0 }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { q.Work(ctx, 2); close(done) }()
	stop := func() { cancel(); <-done }
	t.Cleanup(stop)
	return q, pool, stop
}

func enqueue(t *testing.T, q *Queue, key string) Task {
	t.Helper()
	task, err := q.Enqueue(context.Background(), Request{Kind: "test", IdempotencyKey: key})
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func waitFor(t *testing.T, q *Queue, id int64, status string) Task {
	t.Helper()
	var task Task
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		var err error
		if task, _, err = q.Get(context.Background(), id); err != nil {
			t.Fatal(err)
		}
		if task.Status == status {
			return task
		}
	}
	t.Fatalf("task never became %s: %+v", status, task)
	return task
}

func TestSuccessWithLogs(t *testing.T) {
	q, _, _ := start(t, Kind{Timeout: time.Minute, MaxAttempts: 1, Handler: func(ctx context.Context, r *Run) error {
		return r.Log(ctx, "binary \x00\xff output")
	}})
	task := waitFor(t, q, enqueue(t, q, "").ID, "succeeded")
	_, lines, _ := q.Get(context.Background(), task.ID)
	if task.Progress != 100 || len(lines) != 1 {
		t.Errorf("got %+v, %v", task, lines)
	}
}

func TestIdempotencyKeyRunsOnce(t *testing.T) {
	var runs atomic.Int32
	q, _, _ := start(t, Kind{Timeout: time.Minute, MaxAttempts: 1, Handler: func(context.Context, *Run) error { runs.Add(1); return nil }})
	a, b := enqueue(t, q, "same"), enqueue(t, q, "same")
	waitFor(t, q, a.ID, "succeeded")
	if a.ID != b.ID || runs.Load() != 1 {
		t.Errorf("tasks %d and %d ran %d times", a.ID, b.ID, runs.Load())
	}
}

func TestFailuresRetryUpToLimit(t *testing.T) {
	for name, handler := range map[string]Handler{
		"error":   func(context.Context, *Run) error { return errors.New("broken") },
		"panic":   func(context.Context, *Run) error { panic("broken") },
		"timeout": func(ctx context.Context, _ *Run) error { <-ctx.Done(); return ctx.Err() },
	} {
		t.Run(name, func(t *testing.T) {
			q, _, _ := start(t, Kind{Timeout: 50 * time.Millisecond, MaxAttempts: 2, Handler: handler})
			task := waitFor(t, q, enqueue(t, q, "").ID, "failed")
			if task.Attempts != 2 || task.Error == "" {
				t.Errorf("got %+v", task)
			}
		})
	}
}

func TestCancelRunning(t *testing.T) {
	q, pool, _ := start(t, Kind{Timeout: time.Minute, MaxAttempts: 3, Handler: func(ctx context.Context, _ *Run) error { <-ctx.Done(); return ctx.Err() }})
	var actor int64
	if err := pool.QueryRow(context.Background(), `INSERT INTO users (email, name, password_hash, role)
		VALUES ('a@example.com', 'a', '', 'owner') RETURNING id`).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	task := waitFor(t, q, enqueue(t, q, "").ID, "running")
	if err := q.Cancel(context.Background(), task.ID, actor, netip.Addr{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, q, task.ID, "canceled")
	if err := q.Cancel(context.Background(), task.ID, actor, netip.Addr{}); !errors.Is(err, ErrFinished) {
		t.Errorf("second cancel: %v", err)
	}
}

func TestShutdownReturnsTaskToQueue(t *testing.T) {
	q, _, stop := start(t, Kind{Timeout: time.Minute, MaxAttempts: 1, Handler: func(ctx context.Context, _ *Run) error { <-ctx.Done(); return ctx.Err() }})
	id := enqueue(t, q, "").ID
	waitFor(t, q, id, "running")
	stop()
	if task := waitFor(t, q, id, "queued"); task.Attempts != 0 {
		t.Errorf("attempt was not returned: %+v", task)
	}
}

func TestAbandonedTasks(t *testing.T) {
	q, pool, stop := start(t, Kind{Timeout: time.Minute, MaxAttempts: 2, Handler: func(context.Context, *Run) error { return nil }})
	stop() // rows below look like leftovers of a crashed process
	add := func(attempts int) (id int64) {
		if err := pool.QueryRow(context.Background(), `INSERT INTO tasks (kind, status, attempts, max_attempts, lease_expires_at)
			VALUES ('test', 'running', $1, 2, now() - interval '1 second') RETURNING id`, attempts).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	retry, exhausted := add(1), add(2)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { q.Work(ctx, 1); close(done) }()
	defer func() { cancel(); <-done }()
	waitFor(t, q, retry, "succeeded")
	waitFor(t, q, exhausted, "failed")
}

func TestStaleWorkerCannotOverwriteResult(t *testing.T) {
	q, pool, stop := start(t, Kind{Timeout: time.Minute, MaxAttempts: 3})
	stop()
	id := enqueue(t, q, "").ID
	ctx := context.Background()
	old, err := q.claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE tasks SET lease_expires_at = now() - interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	if current, err := q.claim(ctx); err != nil || current == nil {
		t.Fatalf("got %v, %v", current, err)
	}
	if err := q.finish(ctx, old, nil); err != nil {
		t.Fatal(err)
	}
	if task, _, _ := q.Get(ctx, id); task.Status != "running" || task.Attempts != 2 {
		t.Errorf("got %+v", task)
	}
}
