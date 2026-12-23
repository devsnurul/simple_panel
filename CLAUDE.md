# Working on Simple Panel

Open-source, Docker-first, multi-server VPS management. One Go control plane and one
agent per managed server. Read [ARCHITECTURE.md](ARCHITECTURE.md) first,
[PROJECT_STATUS.md](PROJECT_STATUS.md) for what exists and [ROADMAP.md](ROADMAP.md)
for what is next. [CONTRIBUTING.md](CONTRIBUTING.md) has setup and checks.

## Rules

- The agent never runs arbitrary commands. Every action is an operation in
  `internal/agentproto` with typed input and output, a permission and a timeout.
- Every API route declares its permission in `internal/httpapi/httpapi.go` and appears
  in `openapi.json`. The interface may hide things but never enforces anything.
- An MCP tool is an entry in `internal/mcpgateway/tools.go` that calls a domain package. It
  never has its own operations, and none may change anything until approvals exist.
- Changes and their audit entries are written in the same transaction.
- Slow or failure-prone work is a task, and task handlers are safe to repeat.
- Secrets never reach logs, task output, audit details or API responses.
- Provider interfaces arrive with their first real provider. No empty directories or
  placeholder code.
- Never edit a merged migration.

## Workflow

Requirement, design, security review, implementation, tests, documentation, diff
review, commit, status update.

- Conventional Commits, one logical change each, credited only to the person
  committing: no co-author or tool attribution lines.
- Never push to `main` directly or rewrite pushed history without explicit approval.
- A feature is done when it works end to end, its tests pass and `PROJECT_STATUS.md`
  is accurate. Say plainly what was not tested.
