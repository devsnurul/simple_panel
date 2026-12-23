# Database design

PostgreSQL 16 or newer. The SQL in `internal/database/migrations` is the source of
truth; this page explains intent.

## Conventions

- Primary keys are `bigint` identities. They are never relied on for secrecy;
  every request is authorized.
- Times are `timestamptz`. States are `text` with a `CHECK` constraint, which is
  easier to migrate than an enum type.
- Secrets are never stored in plain text. Tokens are hashed; credentials that must
  be recovered will be encrypted (see the [threat model](../security/threat-model.md)).
- Migrations are forward only. Recovery from a bad migration is restore from backup.

## Phase 1 tables

| Table | Purpose | Notes |
|---|---|---|
| `users` | Accounts | Unique on `lower(email)`. Deactivated, never deleted, so audit entries keep their subject. |
| `sessions` | Logins | Keyed by token hash. Deleted on logout, deactivation, password change and expiry. |
| `audit_logs` | Who did what | No update path in code. Pruned after the retention period. |
| `tasks` | Queue and history | Partial index on claimable rows. Unique idempotency key. |
| `task_logs` | Task output | Cascades with the task. |

## Planned tables

Added in the phase that uses them, not before.

| Phase | Tables |
|---|---|
| 2 | `servers`, `agents`, `enrollment_tokens`, `metrics` (partitioned by day, with rollups) |
| 3 | `projects`, `applications`, `environment_variables`, `deployments` |
| 4 | `domains`, `certificates`, `proxy_routes` |
| 5 | `database_instances`, `storage_buckets`, `backups`, `backup_schedules` |
| 6 | `kubernetes_clusters` |

Containers, images and Kubernetes objects get no tables. Their runtime is the
source of truth, and a copy would only go stale.
