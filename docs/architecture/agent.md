# Server agent

`simplepanel-agent` runs on each managed server. It connects out to the control plane,
reports health and performs a fixed set of operations. Parts marked *(planned)* do
not exist yet. **Today the agent only reads: no operation can change the server.**

## Enrollment

1. An administrator adds a server and gets a single-use token, valid for 15 minutes.
   Only its hash is stored.
2. The agent creates an Ed25519 key pair. The private key never leaves the server.
3. The agent sends the token, its public key and a signature proving it holds the
   private key. The token is consumed and the key is bound to that server.

Issuing a new token for a server allows its agent to be replaced. The old key works
until the new agent enrolls, and is then disconnected. Removing a server revokes its
key and closes its connection at once.

## Connection

The agent requires HTTPS, except to the same machine. It opens a WebSocket to
`/api/v1/agent/connect`:

| Step | Direction | Message |
|---|---|---|
| 1 | to agent | `challenge` with a random nonce |
| 2 | to panel | `hello` with server ID, signature over nonce and ID, version, capabilities, system facts |
| 3 | to agent | `welcome`, or the connection is closed as unauthorized |
| 4 | to panel | `heartbeat` with metrics, every 15 seconds |
| 5 | both | `request` and `response`, matched by a random ID |

- **Replay:** a nonce is used once, so a recorded `hello` cannot open another
  connection. TLS prevents replay and reordering inside a connection.
- **Request authentication:** requests are accepted only on a connection the agent
  opened itself, to a host whose certificate it verified.
- **Offline detection:** the control plane drops a connection after 45 silent seconds.
  The agent pings after each heartbeat to detect a dead control plane.
- **Reconnection:** exponential backoff from 1 to 60 seconds with jitter.
- A server has one connection. A newer one replaces the older.

## Credential rotation

The agent creates a new key, saves it beside the current one and returns the public
half. The control plane stores it as pending and reconnects the agent. The first
sign-in with the pending key makes it current and invalidates the old one. If any step
fails, the current key still works.

## Operations

Defined in `internal/agentproto`. Each has an identifier, typed and validated input and
output, a permission, and a timeout enforced on both sides.

| Operation | Permission | Timeout | Effect |
|---|---|---|---|
| `system.services.list` | `servers.read` | 15 s | Lists systemd services and their state |
| `agent.credentials.rotate` | `servers.manage` | 15 s | Prepares a new agent key |

The agent advertises the operations it supports as its capabilities, and the control
plane refuses to send others. An operator can switch operations off on the server with
`SIMPLEPANEL_AGENT_DISABLED_OPERATIONS`, which the control plane cannot override.

Rules for new operations:

- No operation accepts a command, script or shell fragment.
- Programs run by absolute argument list, never through a shell.
- Inputs that name things are matched against a strict pattern; paths must stay inside
  directories the agent owns.
- Results come from a possibly compromised server, so the control plane validates and
  limits them.
- Anything that changes a server runs as a task, is audited and is safe to repeat.

## Privileges

The agent runs as an unprivileged user under a hardened systemd unit.

*(planned)* Privileged work goes to a small root executor that listens on a local
socket, accepts only the agent's user and exposes only typed operations. Control over
Docker equals root, so Docker access belongs there too.

*(planned)* Firewall and SSH changes roll back automatically unless the agent
reconnects and confirms them.

## Health

Metrics come from `/proc` and the root filesystem. A server is `offline` without a
connection, `warning` when memory or disk use is at least 90%, and otherwise `healthy`.
CPU is shown but does not affect health, because short peaks are normal.
