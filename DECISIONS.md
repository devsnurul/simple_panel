# Decisions

Newest last. Supersede an entry with a new one; do not rewrite it.

## 1. Go control plane as a modular monolith

One static binary is easy to install, uses little memory and shares its language
with the agent. Domain packages keep boundaries clear without the operating cost
of microservices.

## 2. The web UI is a static Next.js export inside the binary

Running a Next.js server would add a Node runtime and roughly 100 MB of memory to
every VPS. The dashboard sits behind a login and gains nothing from server
rendering. *Cost:* no Next.js server features, and dynamic routes use query
parameters.

## 3. PostgreSQL is the task queue; Redis is not required

Tasks need durability and transactional enqueueing, which PostgreSQL already
provides. Volume is low: infrastructure operations, not web traffic. *Cost:* rate
limits live in process memory, so they reset on restart and are per instance.
*Revisit* if the control plane must run as several instances.

## 4. Server-side sessions in a cookie, not JWT

Deactivating a user or changing a password must take effect immediately. The
browser holds a random token in an `HttpOnly`, `SameSite=Strict` cookie and the
database stores only its SHA-256 hash.

## 5. The first owner is created on the command line

A web setup page on a fresh server can be claimed by whoever finds it first.
`simplepanel create-owner` requires access to the machine. The installer
calls it.

## 6. Roles are fixed and defined in code

Five roles map to permissions in one Go file, which is reviewable and testable.
Database-defined roles add a privilege escalation surface with no current need.
Resource-level grants will be added with the resources they protect.

## 7. Standard library first

`net/http` routing, `http.CrossOriginProtection` and `log/slog` cover what a
framework would add. Direct Go dependencies are pgx and `golang.org/x/crypto`.
Migrations use a small embedded runner: forward only, one transaction each.

## 8. The agent connects to the control plane, never the reverse

Managed servers need no open inbound port and work behind NAT. See the
[agent design](docs/architecture/agent.md).

## 9. Apache License 2.0

Permissive, with an explicit patent grant. It allows others to offer Simple Panel
as a hosted service without sharing changes; AGPL-3.0 would prevent that. Changing
this after accepting outside contributions requires every contributor's consent.

## 10. One control plane manages many servers through agents

Official product decision. Each server has its own identity, key, status,
capabilities, metrics and task history. The machine running the control plane is
managed through an agent like any other.

## 11. Docker is the default way to run applications

Official product decision. Containers give the same environment on every
distribution, isolation, resource limits and simple rollback. Native deployment stays
possible where it has a real benefit, as an explicit choice. Kubernetes is optional
and nothing may depend on it.

## 12. Providers sit behind interfaces and are compiled in

Core code depends on an interface for container runtime, proxy, database, storage,
Kubernetes, DNS, TLS, backup, notification and monitoring. Each provider supplies
capability detection, configuration validation, health checks, version limits, tests
and documentation. An interface is written together with its first provider, because
one designed without an implementation is usually wrong. Third-party plugins are not
supported until there is a permission model and a security boundary for them.

## 13. Deployment templates are versioned data files

Templates are a core feature. They live in the repository as declarative files checked
against a schema in CI, not as code, so they can be reviewed and later supplied by
users without running anything untrusted. Built in MVP 3 on top of the deployment
engine from MVP 2.

## 14. Keep the Go layout; map the target structure onto it

The target structure is logical, not literal. Moving working code would add churn and
no benefit, and Go's `internal/` directory enforces boundaries that `apps/` does not.

| Target | Here |
|---|---|
| `apps/api`, `apps/agent` | `cmd/simplepanel`, `cmd/simplepanel-agent` and `internal/` |
| `apps/dashboard`, `packages/ui` | `web/` |
| `packages/schemas`, `packages/shared` | `internal/agentproto`, `internal/httpapi/openapi.json` |
| `providers/*` | `internal/providers/*`, with the first provider |
| `templates/`, `installers/` | Same names, when they have content |

## 15. The agent speaks JSON over one outbound WebSocket

It passes through ordinary HTTPS proxies, carries messages in both directions and is
easy to inspect. gRPC would add generated code and proxy problems for no gain at this
message rate. Agents sign a fresh challenge with an Ed25519 key for every connection,
so a recorded exchange is useless later. *Dependency:* `github.com/coder/websocket`,
which has none of its own.

## 16. All agent actions come from one operation registry

An operation is a Go value holding its identifier, typed input and output with
validation, permission and timeout. The control plane and agent compile against the
same definition and both validate. There is deliberately no generic command operation.

## 17. Metrics are one row per server and minute, kept for seven days

At most 10,080 small rows per server, so PostgreSQL needs neither an extension nor
rollups. Charts average rows into at most 120 points when read. *Revisit* when longer
history is needed.

## 18. MCP is a core interface built on the existing services

Official product decision. Tools call the same domain packages as the REST API, so a rule
cannot be missing from one of them. Tools exist only for features that exist. Protocol code stays in
`internal/mcpgateway`. *Dependency:* the official Go SDK,
`github.com/modelcontextprotocol/go-sdk`, which tracks a protocol that still changes.

## 19. The panel is its own OAuth authorization server

A self-hosted panel cannot assume an external identity provider. The server is small because
it supports one resource, public clients and one flow. Tokens are random and looked up on every
request, not signed: revocation is immediate, and one query costs little here. The
resource identifier comes from configuration, never from the request's host header.
Metadata documents are the recommended way for clients to identify themselves.
Dynamic registration is deprecated but still what many clients use, so both work.

## 20. AI clients are read-only until approvals exist

An assistant reads text that others control, such as service names, and can be misled by it. So
limits are enforced by the server and never by instructions to the model. Tools that
change something need multi-factor authentication for people and an approval step outside
the client first. AI access is off until an owner or administrator turns it on.

## 21. Two-factor sign-in uses authenticator app codes

They work offline, need no email or SMS service and take about 30 lines of standard library
code. Wrong codes are counted per account in the database, because an attacker who has
the password can change address. Turning it on is a personal choice for now. **Operations
that change a managed server must require it.** *Revisit:* passkeys, which also resist
phishing. *Dependency:* `qrcode.react`, which has none of its own.

## 22. Stored secrets are encrypted with a key from the environment

AES-256-GCM with a random nonce from the standard library, bound to the record a value
belongs to. The key lives outside the database, so a leaked dump is not enough. It is optional until a
feature needs it, so an existing installation still starts. The installer generates it.
*Revisit* when keys must be rotated: there is one key and no key identifier yet.

## 23. The installer is one script, pinned to its release

Each release publishes its own `install.sh`, which installs exactly that version and checks the
checksums. GitHub's "latest" address leads to the newest full release, so there is no domain to keep. The panel runs directly on
the host: it is one program, and running it in Docker would need a way back to the host anyway.
PostgreSQL and Caddy come from the distribution, which keeps their security updates in the
system's normal ones. That limits the panel to systems with PostgreSQL 16, Ubuntu 24.04 and
Debian 13 onwards, rather than adding a third-party package source. The database is reached
over a local socket as the system user, so there is no password to store. A panel is private
until its owner gives a domain. *Revisit* Caddy's place when the reverse proxy provider arrives.
