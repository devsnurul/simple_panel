# Installing Simple Panel

**This is early software**, tested in containers but not yet on a real VPS. Try it on a server you
can afford to lose, and prefer to keep the panel off the internet.

## With the installer

The panel needs Ubuntu 24.04 or newer or Debian 13 or newer, on amd64 or arm64, with
512 MB of memory and 1.5 GB of free disk space.

```bash
curl -fsSL https://github.com/devsnurul/simple_panel/releases/latest/download/install.sh | sudo bash
```

That installs the newest release. For another one, use the address of its `install.sh` on the
[releases page](https://github.com/devsnurul/simple_panel/releases).

It asks for your email address and prints your password at the end. To answer in advance, or
to choose more:

```bash
curl -fsSL https://github.com/devsnurul/simple_panel/releases/latest/download/install.sh | sudo bash -s -- --email you@example.com --domain panel.example.com
```

| Option | Meaning |
|---|---|
| `--email`, `--name` | The first owner |
| `--domain` | Serve the panel at `https://DOMAIN`. **This opens it to the internet.** The domain must point at this server. |
| `--port` | Local port, 8080 by default. Only for a new installation. |

Without `--domain` the panel answers only on the server itself. Open it through an SSH tunnel:
`ssh -L 8080:127.0.0.1:8080 you@server`, then <http://localhost:8080>. Other servers cannot
connect to a panel without a domain.

### What it does

1. Checks the system, memory, disk space and ports.
2. Downloads the release and compares it with the published checksums. Until here nothing changes.
3. Installs PostgreSQL, and Caddy with `--domain`, from the distribution's packages.
4. Creates the user `simplepanel`, its database and `/etc/simplepanel/simplepanel.env` with a
   new secret key. The database accepts that user only, so it has no password.
5. Starts `simplepanel.service` and checks that it answers.
6. With `--domain`: adds the site to Caddy, which gets a certificate, and opens ports 80 and
   443 if the `ufw` firewall is active. Your other Caddy sites stay as they are.
7. Installs the [agent](agent.md), so the panel shows its own server.
8. Creates the first owner.

It never turns a firewall on and never touches SSH. If it stops halfway, run it again.

**Back up `/etc/simplepanel/simplepanel.env` apart from the database.** Without its key,
authenticator codes stop working.

### Upgrading

Run the installer of the newer release. It stops the panel, saves the database in
`/var/backups/simplepanel`, installs the new version and checks it. If the new version does not start, the
installer puts back the old program, configuration and database. Add `--domain` to set up or change the domain.
Old backups are never deleted; remove them yourself. Older versions are refused, because database
changes cannot be undone.

The agent is upgraded on each server with the command `agent` and no further options:

```bash
curl -fsSL https://github.com/devsnurul/simple_panel/releases/latest/download/install.sh | sudo bash -s -- agent
```

### Problems and administration

```bash
curl -fsSL https://github.com/devsnurul/simple_panel/releases/latest/download/install.sh | sudo bash -s -- diagnose
sudo simplepanel-admin reset-password -email you@example.com
sudo simplepanel-admin reset-two-factor -email you@example.com
```

Read the output of `diagnose` before you share it: it contains log messages with addresses.

To restore a backup by hand:

```bash
sudo systemctl stop simplepanel
sudo -u postgres createdb --owner=simplepanel --template=template0 --encoding=UTF8 --locale=C.UTF-8 simplepanel_restore
sudo cat /var/backups/simplepanel/FILE.dump | sudo -u postgres pg_restore --exit-on-error -d simplepanel_restore
sudo -u postgres dropdb simplepanel
sudo -u postgres psql -c 'ALTER DATABASE simplepanel_restore RENAME TO simplepanel'
sudo systemctl start simplepanel
```

### Removing

`uninstall` removes the panel and keeps its database and configuration, so installing again
continues where you left off. `uninstall --purge` deletes those too, after asking. Backups,
PostgreSQL, Caddy and firewall rules stay. `uninstall-agent` removes the agent.

## By hand

For other distributions, or to use your own PostgreSQL 16 or newer.

1. Download `simplepanel_VERSION_linux_ARCH.tar.gz` and `SHA256SUMS`, then check and unpack:

   ```bash
   sha256sum --check --ignore-missing SHA256SUMS
   tar -xzf simplepanel_*_linux_*.tar.gz
   cd simplepanel_*_linux_*/
   ```

   With the GitHub CLI you can also verify that GitHub built a file, including `install.sh`, from this
   repository: `gh attestation verify FILE --repo devsnurul/simple_panel`.

2. Create a PostgreSQL database and set the [configuration](../configuration/README.md).
   Keep the secret key: use the same one every time.

   ```bash
   export SIMPLEPANEL_DATABASE_URL='postgres://USER:PASSWORD@127.0.0.1:5432/simplepanel'
   export SIMPLEPANEL_SECRET_KEY='the output of: openssl rand -base64 32'
   ```

3. Create the first owner and start:

   ```bash
   ./simplepanel create-owner -email you@example.com -name "Your Name"
   ./simplepanel serve
   ```

To upgrade, back up the database with `pg_dump`, then replace the program. It applies
database changes when it starts, and they cannot be undone.
