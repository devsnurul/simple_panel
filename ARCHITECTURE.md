# Architecture

Simple Panel is a modular monolith plus one agent per managed server. Parts
marked *(planned)* are designed but not built.

```text
Browser ──HTTPS──> reverse proxy ──> simplepanel (control plane) ──> PostgreSQL
                                      ├─ embedded web UI
                                      ├─ REST API  /api/v1
                                      └─ task workers
                                             ▲
                                             │ outbound TLS connection (planned)
                                      simplepanel-agent, one per server (planned)
```

## Components

| Component | Technology | Responsibility |
|---|---|---|
| Web UI | Next.js static export, TypeScript, Tailwind, TanStack Query | Presentation only. It hides what a user may not do, but enforces nothing. |
| Control plane | Go, `net/http`, pgx | Authentication, authorization, business logic, audit, task coordination |
| Database | PostgreSQL | All durable state, including the task queue |
| Agent *(planned)* | Go | Metrics and a fixed set of typed operations. See [agent design](docs/architecture/agent.md). |

## Code layout

```text
cmd/simplepanel/     entry point and CLI commands
internal/config/     environment configuration
internal/database/   connection pool and embedded SQL migrations
internal/identity/   accounts, passwords, sessions, roles and permissions
internal/audit/      append-only audit trail
internal/tasks/      durable background task queue
internal/maintenance/ daily removal of expired data
internal/httpapi/    routing, middleware, handlers
internal/webui/      embedded web UI and its security headers
web/                 Next.js source
```

Each domain package owns its SQL. Handlers in `httpapi` authorize, validate and
call a domain package. Domain packages do not import `httpapi`, which keeps later
extraction into a separate service possible.

## Request path

Security headers → cross-origin check → rate limit → session → permission →
handler. A route declares its permission where it is registered, so a route
cannot be added without choosing one.

## Background tasks

Anything slow or liable to fail runs as a task: a database row with a kind,
payload, status, progress, attempts, timeout and optional idempotency key.

- Workers claim rows with `FOR UPDATE SKIP LOCKED` and hold a renewable lease. If
  the process dies, the lease expires and the task is retried.
- Delivery is therefore *at least once*, so every handler must be idempotent.
- Failures retry with exponential backoff up to the task's limit.
- Kinds are registered in code. The API cannot submit an arbitrary kind.

## Provider interfaces *(planned)*

Container runtime, proxy, database, storage, DNS and backup integrations will sit
behind interfaces. Each interface is introduced together with its first real
implementation, because an interface designed without one is usually wrong.

## API conventions

- Versioned under `/api/v1`, JSON only, described by an OpenAPI document.
- Success: `{"data": ..., "next_cursor": "..."}`.
- Failure: `{"error": {"code": "...", "message": "...", "fields": {...}}}`.
- Lists use cursor pagination, newest first.
