# Project status

Updated: 2026-12-23. Release status: **pre-alpha, no release**.

## Completed

- **Phase 0:** audit, architecture, data, agent and security design, roadmap.
- **Phase 1, core:** configuration, migrations, sign-in, sessions, roles, user
  management, audit log, task queue, REST API, dashboard, light and dark themes, CI
  definition.

## Left in Phase 1

- Invitations and self-service password reset. For now an administrator sets the
  first password and shares it.
- Session list and multi-factor authentication. MFA must exist before the panel can
  manage a server.
- WebSocket updates. The interface polls every two seconds, only while a task runs.
- Browser tests in CI. The main flow has been checked by hand-run browser automation.

## Not started

Phases 2 to 7. In particular there is no agent, server management, deployment,
Docker, proxy, database, backup or installer support.

## Test coverage

| Area | Covered by |
|---|---|
| Accounts, sessions, roles, concurrent owner changes | Integration tests on PostgreSQL |
| Task retries, timeouts, cancellation, shutdown, crash recovery | Integration tests on PostgreSQL |
| Every route against every role, input, cross-origin, rate limits | API tests |
| Sign-in, navigation by permission, session expiry, field errors | Component tests |
| Command line, HTTP server startup and shutdown | Not automated |

## Known limitations and technical debt

- Rate limits are held in memory per process.
- Only the 1,000 oldest output lines of a task are shown.
- A task that keeps failing because its handler ignores cancellation blocks a worker.
- ESLint is held at version 9, which is no longer maintained, until the Next.js
  configuration is confirmed to work with version 10.
- Builds on Windows log 404 errors for prefetch files (Next.js bug).
