# Roadmap

Current state is in [PROJECT_STATUS.md](PROJECT_STATUS.md). Milestones are built in
order, and each must be usable before the next one starts.

| Milestone | Outcome | Contents |
|---|---|---|
| MVP 1: Core platform | See the health of every server in one place | Control plane, dashboard, accounts and roles, agent, enrollment, multiple servers, health monitoring |
| MVP 2: Application hosting | Put an application online with a domain and HTTPS | Docker, Git, Dockerfile and Compose deployment, profiles for Node.js, Next.js, PHP, Laravel and Python, reverse proxy, domains, automatic TLS |
| MVP 3: Infrastructure services | Run what applications depend on, safely | PostgreSQL, MySQL, Redis, persistent volumes, backup and restore, deployment templates |
| MVP 4: Advanced capabilities | Grow beyond the basics | Rust and Go profiles, object storage, Kubernetes, advanced monitoring, resource-level permissions, integrations |
| Production release | Safe to depend on | External security review, upgrade and recovery testing, release automation |

## Next tasks, in order

1. Multi-factor authentication and a session list. **Required before any operation
   that changes a managed server.**
2. Installer and signed releases for the control plane and agent, tested on clean
   Ubuntu LTS and Debian machines.
3. Restricted root executor for the agent.
4. Encrypted secret storage, needed for environment variables and registry logins.
5. Docker provider: detect, list, inspect, logs, start, stop, restart.
6. Deployment from an image, then a Dockerfile, Git and Compose.
7. Reverse proxy provider, domains and certificates.
8. Runtime profiles, starting with Node.js.

## AI and MCP

Official module, built alongside the milestones. A tool is added with the feature it
uses, never before.

| Phase | Contents | Depends on |
|---|---|---|
| 1 | Remote server, OAuth, tool registry, server and monitoring tools, dashboard | Done, except application inspection, which needs applications |
| 2 | Docker, deployment, log, database, domain and certificate tools; more detailed permissions | MVP 2 and 3, multi-factor authentication, basic approvals |
| 3 | Configurable approval policies, local STDIO server, prompts, Kubernetes and backup tools, more audit tools | Phase 2, MVP 3 and 4 |
| 4 | Workflows, resources, third-party integrations, wider client support | Phase 3 |

No tool that changes something is released without approvals, even if its phase has begun.

Invitations and self-service password reset follow once email delivery exists.
