# Roadmap

Current state is in [PROJECT_STATUS.md](PROJECT_STATUS.md). A phase starts when the
previous one is usable.

| Phase | Outcome | Contents |
|---|---|---|
| 0 | Technical foundation | Audit, architecture, database, agent and security design |
| 1 | Working application foundation | API, database, authentication, roles, audit, tasks, dashboard |
| 2 | Manage a VPS | MFA, agent, enrollment, metrics, service health, live updates, first installer |
| 3 | Host applications | Git deployment, runtimes, environment variables, build logs, rollback |
| 4 | Containers and traffic | Docker, Compose, reverse proxy, domains, TLS |
| 5 | Data | PostgreSQL, MySQL, Redis, MongoDB, object storage, backup and restore |
| 6 | Advanced infrastructure | Kubernetes, load balancing, advanced monitoring |
| 7 | Production release | Security audit, upgrade and recovery testing, release automation |

Two changes from the original brief:

- **The installer starts in Phase 2, not at the end.** It is central to the product
  and needs testing against real servers from the first agent onwards.
- **Phase 3 will build applications as containers**, so basic container support
  moves there from Phase 4. Runtimes then never conflict with each other or with the
  host. Phase 4 adds the container management UI.

## Next tasks, in order

1. Invitations and password reset, session list, multi-factor authentication.
2. WebSocket endpoint for task progress.
3. Agent enrollment and connection.
4. Metrics collection, rollups and server pages.
5. Installer for Ubuntu LTS and Debian, tested on clean machines in CI.
