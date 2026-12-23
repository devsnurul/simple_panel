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
`simplepanel create-owner` requires access to the machine. The installer will
call it.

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
