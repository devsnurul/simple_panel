# Database design

PostgreSQL 16 or newer. The SQL in `internal/database/migrations` is the source of
truth; this page explains intent.

## Conventions

- Primary keys are `bigint` identities. They are never relied on for secrecy;
  every request is authorized.
- Times are `timestamptz`. States are `text` with a `CHECK` constraint, which is
  easier to migrate than an enum type.
- Secrets are never stored in plain text. Tokens are hashed; credentials that must
  be recovered are encrypted (see the [threat model](../security/threat-model.md)).
- Migrations are forward only. Recovery from a bad migration is restore from backup.

## Tables

| Table | Purpose | Notes |
|---|---|---|
| `users` | Accounts | Unique on `lower(email)`. Deactivated, never deleted, so audit entries keep their subject. Holds the encrypted two-factor secret, the last code used and the number of wrong ones. |
| `recovery_codes` | Replace a lost authenticator | Hashed. Deleted when used. |
| `sessions` | Logins | Keyed by token hash, with the address and browser that signed in. Deleted on logout, deactivation, password change and expiry. |
| `audit_logs` | Who did what | No update path in code. Pruned after the retention period. |
| `tasks` | Queue and history | Partial index on claimable rows. Unique idempotency key. |
| `task_logs` | Task output | Cascades with the task. |
| `servers` | Managed servers | Holds the agent's public key, a pending key during rotation, a hashed enrollment token and the latest readings. Online status is not stored; it is whether a connection exists. |
| `server_metrics` | History | One row per server and minute, kept for seven days. |
| `mcp_settings` | AI access switch and blocked tools | A single row. |
| `mcp_clients` | AI applications | Self-registered. Removed when unused for a day. |
| `mcp_grants` | One user's consent for one client | `server_ids` is null for all servers. Revoked by password change and deactivation. |
| `mcp_tokens` | Codes, access and refresh tokens | Hashed. Used refresh tokens stay until they expire, to detect copies. |
| `mcp_activity` | AI tool calls | Pruned with the audit log. |

## Planned tables

Added in the milestone that uses them, not before.

| Milestone | Tables |
|---|---|
| MVP 2 | `secrets`, `applications`, `environment_variables`, `deployments`, `domains`, `certificates`, `proxy_routes` |
| MVP 3 | `database_instances`, `volumes`, `backups`, `backup_schedules` |
| MVP 4 | `storage_buckets`, `kubernetes_clusters`, resource-level grants |

Templates are files in the repository, not rows.

Containers, images and Kubernetes objects get no tables. Their runtime is the
source of truth, and a copy would only go stale.
