# AI access through MCP

Simple Panel has a built-in [Model Context Protocol](https://modelcontextprotocol.io)
server. Connect an AI assistant and ask it about your servers in your own words.

This is phase 1: every tool is read-only. An assistant cannot change anything. The later
phases are in the [roadmap](../../ROADMAP.md#ai-and-mcp).

## Set up

1. Put the panel behind HTTPS and set `SIMPLEPANEL_PUBLIC_URL` to its address, for example
   `https://panel.example.com`. See [configuration](../configuration/README.md).
2. As an owner or administrator, open **AI & MCP** and turn on AI access. It is off by default.
3. Add `https://panel.example.com/mcp` to the AI application as a remote MCP server or
   custom connector. For Claude Code:

   ```bash
   claude mcp add --transport http simple-panel https://panel.example.com/mcp
   ```

4. The application opens the panel in your browser. Sign in, choose which servers it may
   see and connect it.

An assistant that runs in the cloud must be able to reach the panel over the internet. Multi-factor
authentication does not exist yet, so consider that before exposing the panel.

## What a client may do

All of these must allow a call, and they are checked again on every request:

- AI access is on, and the client has not been disconnected.
- The user who connected it is active, and their current role has the tool's permission.
- The tool is not blocked on the AI & MCP page.
- The server is one the user chose for this client. Others look as if they did not exist.

A client cannot change any of this: no tool touches permissions or settings.

Access ends at once when the client is disconnected or its user is deactivated or changes their
password. Changing `SIMPLEPANEL_PUBLIC_URL` also ends all connections.

## Tools

MCP names use underscores where the product specification uses dots: `server.list` is
`server_list`. Clients receive the full JSON schemas for input and output from `tools/list`.
Their source is [tools.go](../../internal/mcpgateway/tools.go).

| Tool | Input | Output |
|---|---|---|
| `server_list` | none | `servers`: id, name, status, OS, last contact |
| `server_get` | `server_id` | The same, plus kernel, CPUs, agent version and latest readings |
| `server_health` | `server_id` | Status and `problems` |
| `server_metrics` | `server_id`, `period` (`1h`, `24h`, `7d`) | `points`: CPU, memory and disk percent over time |
| `server_services` | `server_id`, `state` (`active`, `failed`, `all`) | `services`, read live from the server |
| `server_disk_usage` | `server_id` | Used, free and total bytes of the root file system |
| `server_network_usage` | `server_id`, `period` | `points`: bytes per second received and sent |
| `monitoring_overview` | none | Counts by status and the servers that need attention |
| `monitoring_cpu`, `monitoring_memory`, `monitoring_disk` | none | Servers ranked by current use |

All of them are in the `read` category and need the `servers.read` permission. Tools for applications,
containers, databases, domains and the rest are added together with those features.

## Activity

Every tool call by a connected client is recorded with its time, user, client, tool, server, category,
approval, result, duration and shortened input. Values whose names look like secrets are
removed. If a call cannot be recorded, its result is withheld. Managers see all activity,
others their own. It is kept as long as the audit log.

Connecting, disconnecting and changing settings also appear in the audit log. Revocation by the
client itself does not.

## Protocol

- Streamable HTTP, stateless, answering with JSON. Local STDIO is planned for phase 3.
- OAuth 2.1 authorization code flow with PKCE (S256). Access tokens last one hour. Refresh tokens
  last 30 days and work once. Using an old one again ends the connection.
- Clients identify themselves with a client ID metadata document or register dynamically.
  Redirects must use HTTPS, or HTTP to the user's own computer.
- Clients that run inside a web page of another site are not supported.

| Address | Purpose |
|---|---|
| `/mcp` | MCP endpoint |
| `/.well-known/oauth-protected-resource/mcp` | Resource metadata (RFC 9728) |
| `/.well-known/oauth-authorization-server` | Authorization server metadata (RFC 8414) |
| `/connect` | Consent page (authorization endpoint) |
| `/oauth/token`, `/oauth/register`, `/oauth/revoke` | Tokens, registration (RFC 7591), revocation (RFC 7009) |

## Client compatibility

| Client | Protocol versions | State |
|---|---|---|
| Official Go SDK 1.9 | 2025-03-26, 2025-06-18, 2025-11-25, 2026-07-28 | Automated tests, and checked by hand in a browser |
| Claude, Claude Code, ChatGPT, VS Code, Cursor and others | | **Not tested yet** |

If you try one, please report the result.
