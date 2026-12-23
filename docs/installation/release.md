# Installing a release

Releases are on the [releases page](https://github.com/devsnurul/simple_panel/releases).
**Alpha releases are for evaluation.** Do not expose them to the internet or rely on them.

There is no installer yet. You need a Linux server on amd64 or arm64 and PostgreSQL 16 or
newer.

1. Download `simplepanel_VERSION_linux_ARCH.tar.gz` and `SHA256SUMS`, then check and unpack:

   ```bash
   sha256sum --check --ignore-missing SHA256SUMS
   tar -xzf simplepanel_*_linux_*.tar.gz
   cd simplepanel_*_linux_*/
   ```

   With the GitHub CLI you can also verify that GitHub built the file from this repository:
   `gh attestation verify FILE --repo devsnurul/simple_panel`.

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

4. Open <http://localhost:8080> on that machine, or through an SSH tunnel:
   `ssh -L 8080:127.0.0.1:8080 you@server`.

To monitor servers, install the [agent](agent.md) from the same release.

To upgrade, back up the database with `pg_dump`, then replace the program. It applies
database changes when it starts, and they cannot be undone.
