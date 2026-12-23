# Changelog

Follows [Keep a Changelog](https://keepachangelog.com). There is no release yet.

## Unreleased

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
