# Project status

Updated: 2026-12-23. Release status: **pre-alpha, no release**. Current milestone:
**MVP 1, core platform**.

## MVP 1

| Requirement | State |
|---|---|
| Control plane, database, API, background tasks | Done |
| Dashboard | Done |
| Authentication | Done, without multi-factor authentication or a session list |
| Initial roles | Done: five fixed roles |
| Server agent | Done for reading health and services. It cannot change a server. |
| Secure enrollment, key rotation, revocation | Done |
| Several servers from one panel | Done |
| Health monitoring | Done: status, current readings, seven days of CPU, memory and disk history |
| Installer and releases | Not started. Both programs are built from source and installed by hand. |

## Not started

MVP 2 to MVP 4: applications, Docker, proxy, domains, certificates, databases, storage,
backups, templates and Kubernetes. See [ROADMAP.md](ROADMAP.md).

## Test coverage

| Area | Covered by |
|---|---|
| Accounts, sessions, roles, concurrent owner changes | Integration tests on PostgreSQL |
| Task retries, timeouts, cancellation, shutdown, crash recovery | Integration tests on PostgreSQL |
| Every route against every role, input, cross-origin, rate limits | API tests |
| Enrollment, several servers, offline detection, key rotation, replacement, removal, local policy | The real agent against the real control plane, with simulated readings |
| Reading metrics | Fixtures, and the real kernel on Linux |
| Sign-in, navigation, adding a server, chart gaps | Component tests |
| Command line, startup and shutdown, systemd unit in use, `systemctl` output of a real server | Not automated |

The main flows were also checked by hand-run browser automation on Windows.

## Known limitations and technical debt

- **The agent has not yet run as a service on a real VPS.** CI checks the unit file only
  for validity.
- An agent and its panel must reach each other over HTTPS with a trusted certificate.
  Setting up that proxy is manual.
- Readings that arrive while the panel is down are lost, not buffered.
- Network history is stored but shown only as a current value.
- Invitations and self-service password reset are missing. An administrator sets the
  first password.
- The interface polls: every 2 seconds while a task runs, every 15 seconds for servers.
- Rate limits are held in memory per process.
- Only the 1,000 oldest output lines of a task are shown.
- A task handler that ignores cancellation blocks a worker.
- ESLint is held at version 9, which is no longer maintained, until the Next.js
  configuration is confirmed to work with version 10.
- Builds on Windows log 404 errors for prefetch files (Next.js bug).
