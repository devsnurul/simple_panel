# Contributing

## Setup

Follow [Running from source](docs/installation/from-source.md). For work on the
interface, keep `simplepanel serve` running and start the development server, which
forwards API calls to it:

```bash
cd web && npm ci && npm run dev    # http://localhost:3000
```

## Checks

```bash
export TEST_DATABASE_URL='postgres://simplepanel:development@127.0.0.1:5432/postgres'
make lint test
```

Go tests create and drop their own databases on that server. **Without
`TEST_DATABASE_URL` the database tests are skipped**, except in CI, where they fail.

On Windows, `next build` misnames some prefetch files (a Next.js bug). The interface
works but the browser logs 404 errors. Build releases on Linux.

## Conventions

- Branch from `main` as `feature/…`, `fix/…`, `refactor/…` or `docs/…`.
- Use [Conventional Commits](https://www.conventionalcommits.org), one logical change
  each.
- A new route needs a permission in `internal/httpapi/httpapi.go` and an entry in
  `openapi.json`.
- Never edit a migration that has been merged; add a new one.
- Changes to authentication, authorization, the agent or command execution need a
  matching update to the [threat model](docs/security/threat-model.md).
- Record significant choices in [DECISIONS.md](DECISIONS.md).

Pull requests should state the problem, the solution, security considerations, the
tests performed and any breaking change, with screenshots for interface changes.

## Testing the installer

With Docker, in a clean checkout: `make release VERSION=v0.0.0-test`, then
`installers/test/run.sh debian:13`. It installs, breaks, upgrades and removes the panel on a fresh
systemd machine in a privileged container. CI does this for every supported system.

## Releasing

1. On a `release/*` branch, move the entries under *Unreleased* in `CHANGELOG.md` to a section
   named `## VERSION - DATE`, and merge it into `main`.
2. When CI has passed on `main`, tag that commit and push the tag:
   `git tag -a vVERSION -m vVERSION && git push origin vVERSION`

The release workflow tests the tag again, builds the archives and the installer and publishes them. A version
with a suffix such as `-alpha.1` becomes a pre-release. Never move or reuse a tag.
