# Agent design

**Status: planned for Phase 2. Nothing here is implemented.**

## Enrollment

1. An administrator adds a server. The control plane issues a single-use token,
   valid for 15 minutes, and stores only its hash.
2. The agent generates an Ed25519 key pair locally. The private key never leaves
   the server.
3. The agent sends the token, its public key and a signature over both. The token
   is consumed and the key is bound to that server.
4. Removing a server revokes the key and closes its connection.

The enrollment command includes the control plane's certificate fingerprint when
the panel uses a self-signed certificate, so the first connection is
authenticated too.

## Connection

The agent opens one outbound WebSocket over TLS and authenticates by signing a
server-provided nonce. It reconnects with exponential backoff and jitter.
Heartbeats every 30 seconds decide online and offline status.

## Operations

There is no "run a command" message. Each operation is a named, versioned Go type
with its own validation, for example `service.restart {name}`.

- The control plane validates before sending; the agent validates again. The agent
  does not trust the control plane to have checked.
- Programs are run with an argument list, never through a shell.
- Paths must resolve inside directories the agent owns.
- Every operation carries the task ID, so a repeated delivery is recognized.
- An operator can disable groups of operations in a local file that the control
  plane cannot change.

## Privileges

The connection handler runs as an unprivileged user. A small root helper listens on
a local socket, accepts only that user, and exposes only the typed operations.
Someone who can control Docker is effectively root, so Docker access lives in the
helper.

## Metrics

CPU, memory, disk and network are read from `/proc` every 15 seconds and sent in
batches. Raw samples are kept for 24 hours, then as 5-minute and 1-hour rollups.
Target: under 30 MB of memory and 1% of one core.

## Avoiding lockout

Firewall and SSH changes are applied with an automatic rollback timer. The change
is kept only if the agent reconnects and confirms it.
