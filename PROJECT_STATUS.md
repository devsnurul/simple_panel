# Project status

Updated: 2026-12-23. Release status: **early release (0.x)**, see the
[releases page](https://github.com/devsnurul/simple_panel/releases). Current milestone:
**MVP 1, core platform**.

## MVP 1

| Requirement | State |
|---|---|
| Control plane, database, API, background tasks | Done |
| Dashboard | Done |
| Authentication | Done, with optional two-factor sign-in, recovery codes and a session list |
| Initial roles | Done: five fixed roles |
| Server agent | Done for reading health and services. It cannot change a server. |
| Secure enrollment, key rotation, revocation | Done |
| Several servers from one panel | Done |
| Health monitoring | Done: status, current readings, seven days of CPU, memory and disk history |
| AI access through MCP, phase 1 | Done for servers and monitoring: 11 read-only tools, OAuth, dashboard, activity log. Application inspection waits for applications. |
| Releases | Built, tested and published by a workflow when a version tag is pushed |
| Installer | Done for the panel on Ubuntu 24.04+ and Debian 13+ and the agent on systemd 246+. Tested in containers, not on a real VPS or with a public domain. |

## Not started

MVP 2 to MVP 4: applications, Docker, proxy, domains, certificates, databases, storage,
backups, templates and Kubernetes, and MCP phases 2 to 4 (including approvals, prompts, resources and STDIO). See [ROADMAP.md](ROADMAP.md).

## Test coverage

| Area | Covered by |
|---|---|
| Accounts, sessions, two-factor sign-in, roles, concurrent owner changes | Integration tests on PostgreSQL |
| Task retries, timeouts, cancellation, shutdown, crash recovery | Integration tests on PostgreSQL |
| Every route against every role, input, cross-origin, rate limits | API tests |
| Enrollment, several servers, offline detection, key rotation, replacement, removal, local policy | The real agent against the real control plane, with simulated readings |
| Every MCP tool, four protocol versions, OAuth misuse, expiry, revocation, user and server isolation | The official SDK's client against the real control plane |
| Reading metrics | Fixtures, and the real kernel on Linux |
| Sign-in, two-factor setup, navigation, adding a server, chart gaps, AI consent and settings | Component tests |
| Install, rerun, upgrade, failed upgrade, HTTPS, diagnosis, removal, both services under systemd, live readings | `installers/test/run.sh` on clean Ubuntu and Debian containers, in CI |
| Public certificates, arm64, a real VPS | Not tested |

The main flows were also checked by hand-run browser automation on Windows. The release
archives were tried by hand on Ubuntu 24.04 in a container: panel, enrollment and live readings,
without systemd.

## Known limitations and technical debt

- **No commercial AI application has been connected yet.** See the
  [compatibility table](docs/mcp/README.md#client-compatibility).
- Two-factor sign-in is optional. Nobody can require it for other users yet.
- The secret key cannot be rotated without setting up two-factor sign-in again.
- Projects do not exist, so AI clients are limited by server but not by project.
- **Nothing has run on a real VPS yet.** The installer and both services are tested on systemd
  containers only, and HTTPS only with a local certificate.
- An agent and its panel must reach each other over HTTPS with a trusted certificate.
  The installer sets up that proxy on the panel's server when it is given a domain.
- Readings that arrive while the panel is down are lost, not buffered.
- Network history is stored but shown only as a current value, except to AI clients.
- Invitations and self-service password reset are missing. An administrator sets the
  first password.
- The interface polls: every 2 seconds while a task runs, every 15 seconds for servers.
- Rate limits are held in memory per process.
- Only the 1,000 oldest output lines of a task are shown.
- A task handler that ignores cancellation blocks a worker.
- ESLint is held at version 9, which is no longer maintained, until the Next.js
  configuration is confirmed to work with version 10.
- Builds on Windows log 404 errors for prefetch files (Next.js bug).
