# Running from source

There is no installer or release yet. These steps are for evaluation and
development, not production.

Requirements: Go 1.27, Node.js 22.13 or newer, PostgreSQL 16 or newer, and `make`.

```bash
git clone https://github.com/devsnurul/simple_panel.git
cd simple_panel
make build
make db    # optional: a development PostgreSQL in Docker

export SIMPLEPANEL_DATABASE_URL='postgres://simplepanel:development@127.0.0.1:5432/simplepanel'
export SIMPLEPANEL_SECRET_KEY="$(openssl rand -base64 32)"   # keep it: use the same one every time
./bin/simplepanel create-owner -email you@example.com -name "Your Name"
./bin/simplepanel serve
```

Open <http://localhost:8080> and sign in with the printed password, then change it
and set up two-factor sign-in under Settings.

Every command applies pending database migrations. Migrations cannot be undone, so
back up the database with `pg_dump` before running a newer version.

## Troubleshooting

- **Forgotten password:** `./bin/simplepanel reset-password -email you@example.com`
- **Lost authenticator and recovery codes:** a user with a higher role can turn two-factor
  sign-in off under Users & access, or run
  `./bin/simplepanel reset-two-factor -email you@example.com`
- **Correct two-factor codes are refused:** check that the clocks of the server and the phone are right.
- **Sign-in seems to work but returns to the login page:** the browser dropped the
  secure cookie because the page was opened over plain HTTP on an address other
  than `localhost`. Use HTTPS.
- **"Too many requests" for everyone behind a proxy:** set
  `SIMPLEPANEL_TRUSTED_PROXIES`.
- **Health checks:** `/healthz` reports that the process is up, `/readyz` that it
  can reach the database.
