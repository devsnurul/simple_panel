# Simple Panel

An open-source control panel that makes running a Linux VPS simple: deploy
applications, manage servers, databases, domains and backups from one web UI.

> **Status: pre-alpha.** Simple Panel can show the health of your servers. It cannot
> deploy applications or change a server yet. It is for evaluation, not for production. See [PROJECT_STATUS.md](PROJECT_STATUS.md) for exactly what works.

## What works today

- Install and upgrade with one command on Ubuntu and Debian.
- Connect several servers to one panel through a lightweight agent.
- See CPU, memory, disk, network, uptime and system services for each server.
- Connect an AI assistant through [MCP](docs/mcp/README.md) and ask about your servers. It is read-only.
- Accounts with two-factor sign-in and roles, an audit log and background tasks.

## What is planned

Docker-based application deployment from Git, images and Compose, reverse proxy and
automatic TLS, databases, templates, backups, object storage and optional Kubernetes. [ROADMAP.md](ROADMAP.md) has the phases and their order.

## Design in brief

- One Go binary serves the API, runs background tasks and contains the web UI.
- PostgreSQL is the only required service.
- Managed servers run a separate agent that connects outwards and accepts only a
  fixed set of validated operations, never arbitrary shell commands.

Read [ARCHITECTURE.md](ARCHITECTURE.md) and [DECISIONS.md](DECISIONS.md) for the
reasoning.

## Documentation

- [Architecture](ARCHITECTURE.md), [database](docs/architecture/database.md),
  [agent](docs/architecture/agent.md)
- [Threat model](docs/security/threat-model.md) and
  [reporting a vulnerability](SECURITY.md)
- [Installing, upgrading and removing](docs/installation/release.md)
- [Running from source](docs/installation/from-source.md),
  [installing the agent](docs/installation/agent.md) and
  [configuration](docs/configuration/README.md)
- [API](docs/api/README.md) and [AI access through MCP](docs/mcp/README.md)
- [Contributing](CONTRIBUTING.md)

## License

[Apache License 2.0](LICENSE)
