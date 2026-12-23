# Configuration

The control plane reads environment variables and refuses to start if any is
invalid.

| Variable | Default | Meaning |
|---|---|---|
| `SIMPLEPANEL_DATABASE_URL` | required | PostgreSQL connection URL. Contains a password: keep it out of shell history and world-readable files. |
| `SIMPLEPANEL_LISTEN_ADDR` | `127.0.0.1:8080` | Address to serve on. Traffic is plain HTTP, so keep it local and put a TLS proxy in front. |
| `SIMPLEPANEL_SECRET_KEY` | none | 32 random bytes in base64 that encrypt stored secrets. Create it with `openssl rand -base64 32`. Needed for two-factor sign-in. **Back it up apart from the database:** without it, authenticator codes stop working and only recovery codes or `reset-two-factor` let people in. |
| `SIMPLEPANEL_PUBLIC_URL` | none | Address people use to open the panel, for example `https://panel.example.com`. HTTPS, except on `localhost`. Needed for [AI access](../mcp/README.md). Changing it disconnects AI clients. |
| `SIMPLEPANEL_TRUSTED_PROXIES` | none | Comma-separated networks, for example `127.0.0.1/32`, whose `X-Forwarded-For` header is believed. Without it, everyone behind a proxy shares one rate limit. |
| `SIMPLEPANEL_COOKIE_SECURE` | `true` | Set to `false` only to use plain HTTP on something other than `localhost`. |
| `SIMPLEPANEL_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `SIMPLEPANEL_AUDIT_RETENTION_DAYS` | `365` | Older audit and AI activity entries are deleted by the daily cleanup. |
