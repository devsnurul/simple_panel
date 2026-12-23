# Changelog

Follows [Keep a Changelog](https://keepachangelog.com). Versions follow
[Semantic Versioning](https://semver.org). Before 1.0 anything may change.

## Unreleased

## 0.1.0 - 2026-12-23

First full release, with a one-command installer:

```bash
curl -fsSL https://github.com/devsnurul/simple_panel/releases/latest/download/install.sh | sudo bash
```

It shows the health of your servers, also to AI assistants. It cannot deploy applications or
change a server yet.

**Not tested yet:** a real VPS, a public domain with a real certificate, arm64, an active `ufw`
firewall, and commercial AI applications. The installer is tested in containers with Ubuntu 24.04
and 26.04 and Debian 13. Try it on a server you can afford to lose first.

### Added

- Installer for the panel on Ubuntu 24.04 and Debian 13 or newer: install, upgrade with backup and
  automatic return to the previous version, HTTPS through Caddy, diagnosis and removal.
- **Add server** shows one command that installs and connects the agent.
- `add-server` command, and `simplepanel-admin` to run commands with the installed configuration.

## 0.1.0-alpha.1 - 2026-12-23

First release, for evaluation only. It shows the health of your servers. It cannot change a
server or deploy applications, and there is no installer. Do not expose it to the
internet. It has not yet run as a service on a real VPS or been connected to a commercial AI
application.

### Added

- Control plane binary with embedded web interface and automatic database migrations.
- Sign-in, password change, and `create-owner` and `reset-password` commands.
- Two-factor sign-in with authenticator apps and recovery codes, and a
  `reset-two-factor` command.
- List of your sessions, with remote sign-out.
- `SIMPLEPANEL_SECRET_KEY` setting.
- User management with five fixed roles.
- Audit log with configurable retention.
- Durable background tasks with retries, cancellation, progress and output.
- Server agent for Linux with secure enrollment, key rotation and local restrictions.
- Multiple servers with status, live readings, services and seven days of history.
- MCP server for AI assistants with read-only server and monitoring tools, OAuth
  sign-in, access per server, tool blocking and an activity log.
- `SIMPLEPANEL_PUBLIC_URL` setting.
- OpenAPI description of the REST API.
