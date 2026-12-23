# Architecture

Simple Panel is Docker-first and manages many servers from one place: a control plane,
built as a modular monolith, plus one agent per managed server. Parts marked
*(planned)* are designed but not built. The reasoning is in [DECISIONS.md](DECISIONS.md).

```text
Browser ──HTTPS──> reverse proxy ──> simplepanel (control plane) ──> PostgreSQL
                        ▲             ├─ embedded web UI
                        │             ├─ REST API  /api/v1
                        │             ├─ MCP gateway /mcp  <── AI applications
                        │             ├─ agent hub
                        │             └─ task workers
                        │
                        └── outbound WebSocket over TLS ── simplepanel-agent, one per server
                                                            └─ root executor (planned)
                                                                └─ Docker, proxy, system (planned)
```

## Components

| Component | Technology | Responsibility |
|---|---|---|
| Web UI | Next.js static export, TypeScript, Tailwind, TanStack Query | Presentation only. It hides what a user may not do, but enforces nothing. |
| Control plane | Go, `net/http`, pgx | Authentication, authorization, business logic, audit, task coordination |
| Database | PostgreSQL | All durable state, including the task queue |
| Agent | Go | Health metrics and a fixed set of typed operations. See [agent](docs/architecture/agent.md). |

## Code layout

```text
cmd/simplepanel/       control plane entry point and CLI commands
cmd/simplepanel-agent/ agent entry point
internal/config/     environment configuration
internal/database/   connection pool and embedded SQL migrations
internal/identity/   accounts, passwords, two-factor sign-in, sessions, roles and permissions
internal/audit/      append-only audit trail
internal/agentproto/ messages and operations shared by control plane and agent
internal/secret/     encryption of stored secrets
internal/servers/    managed servers, enrollment, metrics, agent connections
internal/agent/      agent: key storage, connection, metrics, operations
internal/mcpgateway/ MCP tools for AI applications, their OAuth server and activity log
internal/safehttp/   fetching of addresses chosen by others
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

## Security boundaries

| Component | Runs as | May |
|---|---|---|
| Control plane | Unprivileged user | Reach its database and answer agents. It holds no login or key for any server. |
| Agent | Unprivileged user | Read system state and perform operations from the registry |
| Root executor *(planned)* | Root, local socket only | Perform typed privileged operations for the agent |
| Application containers *(planned)* | Unprivileged, resource-limited | Reach their own networks and volumes, never the Docker socket |
| Users | Role | What their permissions allow, checked by the control plane |

The agent does not rely on the control plane having validated a request.

## AI access

MCP is an official interface next to the REST API. A tool is an entry in one registry with
a name, category, permission and typed input and output. It calls the same domain packages as
the dashboard, and through them the same operation registry and agent. MCP has no
operations of its own.

```text
bearer token → user active? → tool allowed by role and settings? → server allowed? → domain package → activity log
```

Only the `read` category exists. Tools that change something come with approvals that a
person gives in the panel, never the client. See [AI access](docs/mcp/README.md).

## Application hosting *(planned)*

Docker is the default engine. A deployment starts from an image, a Dockerfile, a Compose
file or a Git repository. A profile per technology defines its build, start command,
port, health check, storage, limits and logging. Native deployment is an explicit choice
where it has a real benefit. Templates are versioned files that prefill a deployment;
they use the same path as any other.

## Providers *(planned)*

Container runtimes, proxies, databases, storage, Kubernetes, DNS, TLS, backup,
notification and monitoring sit behind interfaces with compiled-in providers. See
[decision 12](DECISIONS.md).

## API conventions

- Versioned under `/api/v1`, JSON only, described by an OpenAPI document.
- Success: `{"data": ..., "next_cursor": "..."}`.
- Failure: `{"error": {"code": "...", "message": "...", "fields": {...}}}`.
- Lists use cursor pagination, newest first.
