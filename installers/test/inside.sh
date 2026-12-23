#!/usr/bin/env bash
# Runs inside the test machine. See run.sh.
set -euo pipefail

email=owner@example.com
log=/root/install.log
step() { printf '\n### %s (%ss)\n' "$*" "$SECONDS"; }
# GitHub shows "::error::" lines without opening the log.
fail() { echo "::error::FAILED: $*"; tail -n 40 "$log" >&2 || true; exit 1; }
# Piped, as people run it.
installer() { bash -s -- "$@" < /dist/install.sh > "$log" 2>&1; }
refused() {
  local message=$1; shift
  if installer "$@"; then fail "was not refused: $*"; fi
  grep -q -- "$message" "$log" || fail "expected the message: $message"
}
query() { (cd / && runuser -u postgres -- psql -XAtq -d simplepanel -c "$1"); }
api() { curl -sS --max-time 10 -H "Cookie: $cookie" "http://127.0.0.1:$port/api/v1/$1"; }
sign_in() {
  cookie=$(curl -sS -D - -o /dev/null --max-time 10 -H 'Content-Type: application/json' \
    -d "{\"email\":\"$email\",\"password\":\"$password\"}" "http://127.0.0.1:$port/api/v1/auth/login" |
    sed -n 's/^[Ss]et-[Cc]ookie: \([^;]*\).*/\1/p')
  [ -n "$cookie" ] || fail "sign-in"
}
server_is_healthy() {
  local start=$SECONDS
  # After a longer outage the agent waits up to a minute between attempts.
  for _ in {1..75}; do
    if api servers | grep '"status":"healthy"' >/dev/null; then echo "healthy after $((SECONDS - start))s"; return; fi
    sleep 1
  done
  api servers; journalctl -u simplepanel-agent -n 15 --no-pager -o cat; fail "the server is not healthy"
}

for _ in {1..120}; do
  case "$(systemctl is-system-running 2>/dev/null)" in running | degraded) break ;; esac
  sleep 0.5
done
# shellcheck source=/dev/null
system=$(. /etc/os-release && echo "$ID$VERSION_ID")

case "$system" in
  ubuntu22.04 | debian12)
    step "panel is refused on $system, before any change"
    refused 'or newer' --from /dist --email "$email"
    if id simplepanel >/dev/null 2>&1; then fail "a user was created"; fi

    step "agent refuses to run without a token"
    refused 'not enrolled' agent --from /dist

    step "agent runs as a service and connects to a panel"
    # The panel runs elsewhere: a stand-in accepts the enrollment and nothing else.
    apt-get -q update >/dev/null && apt-get -qy install python3-minimal >/dev/null
    cat > /panel.py <<'PY'
from http.server import BaseHTTPRequestHandler, HTTPServer
class Panel(BaseHTTPRequestHandler):
    def do_POST(self):
        self.rfile.read(int(self.headers["Content-Length"]))
        self.send_response(200); self.send_header("Content-Type", "application/json"); self.end_headers()
        self.wfile.write(b'{"data":{"server_id":1}}')
    def do_GET(self):
        open("/connected", "w").close()
        self.send_error(503)
    def log_message(self, *args): pass
HTTPServer(("127.0.0.1", 8080), Panel).serve_forever()
PY
    python3 /panel.py & sleep 1
    installer agent --from /dist --url http://127.0.0.1:8080 --token TESTTOKEN || fail "agent"
    for _ in {1..15}; do [ -f /connected ] && break; sleep 1; done
    [ -f /connected ] || { journalctl -u simplepanel-agent --no-pager; fail "the agent did not connect"; }
    [ "$(stat -c '%a %U' /var/lib/simplepanel-agent/state.json)" = "600 simplepanel-agent" ] || fail "key permissions"

    step "agent upgrade keeps the key"
    key=$(sha256sum /var/lib/simplepanel-agent/state.json)
    installer agent --from /dist || fail "agent upgrade"
    [ "$key" = "$(sha256sum /var/lib/simplepanel-agent/state.json)" ] || fail "the key changed"
    installer uninstall-agent || fail "uninstall-agent"
    [ ! -e /var/lib/simplepanel-agent ] || fail "the key is still there"
    step "passed on $system"
    exit 0
    ;;
esac

step "bad input is refused before any change"
refused 'must be a name' --from /dist --domain 'https://panel.example.com'
refused 'must be a name' --from /dist --domain $'panel.example.com\n:81 {'
refused 'between 1024' --from /dist --port 80
refused 'with --email' --from /dist
refused 'unknown option' --from /dist --what now
[ ! -e /etc/simplepanel ] || fail "the refused runs changed something"

step "damaged download is refused"
cp -R /dist /damaged
for f in /damaged/simplepanel_*_amd64.tar.gz /damaged/simplepanel_*_arm64.tar.gz; do echo x >> "$f"; done
refused 'damaged' --from /damaged --email "$email"
[ ! -e /etc/simplepanel ] && [ ! -d /etc/postgresql ] || fail "the damaged download changed something"

step "install"
port=8090
installer --from /dist --email "$email" --port $port || fail "install"
password=$(sed -n "s/^Password for $email: //p" "$log")
[ -n "$password" ] || fail "no password was shown"
if journalctl --no-pager | grep -F "$password" >/dev/null; then fail "the password is in the journal"; fi
[ "$(stat -c '%a %U' /etc/simplepanel/simplepanel.env)" = "600 root" ] || fail "configuration permissions"
[ -z "$(ss -ltnH "sport = :$port" | grep -v "127.0.0.1:$port")" ] || fail "the panel listens on more than localhost"
[ "$(ps -o user= -C simplepanel)" != root ] || fail "the panel runs as root"
sign_in
server_is_healthy

step "running it again keeps the data and makes a backup"
secret=$(grep SECRET_KEY /etc/simplepanel/simplepanel.env)
installer --from /dist || fail "second run"
[ "$(query 'SELECT count(*) FROM users')" = 1 ] || fail "users"
[ "$secret" = "$(grep SECRET_KEY /etc/simplepanel/simplepanel.env)" ] || fail "the secret key changed"
[ "$(stat -c %a /var/backups/simplepanel/*.dump)" = 600 ] || fail "backup permissions"
refused 'only for a new' --from /dist --port 8091
server_is_healthy

step "failed upgrade goes back, even after damaging the database"
version=$(simplepanel version)
mkdir /broken
sed 's/^VERSION=.*/VERSION=v99.0.0/' /dist/install.sh > /broken/install.sh
for f in /dist/simplepanel_*.tar.gz; do
  old=$(basename "$f" .tar.gz) new=simplepanel_v99.0.0_linux_${f##*_}
  tar -xzf "$f" -C /broken
  mv "/broken/$old" "/broken/${new%.tar.gz}"
  # shellcheck disable=SC2016
  printf '#!/bin/sh\n[ "$1" = version ] && { echo v99.0.0; exit; }\npsql -h /var/run/postgresql simplepanel -c "DROP TABLE servers CASCADE"\nexit 1\n' > "/broken/${new%.tar.gz}/simplepanel"
  tar -czf "/broken/$new" -C /broken "${new%.tar.gz}"
done
(cd /broken && sha256sum -- *.tar.gz > SHA256SUMS)
if bash /broken/install.sh --from /broken > "$log" 2>&1; then fail "the broken upgrade succeeded"; fi
grep -q 'table "servers" does not exist' "$log" || fail "the broken version did not reach the database"
grep -q 'previous version is running again' "$log" || fail "not rolled back"
[ "$(simplepanel version)" = "$version" ] || fail "wrong version after rollback"
sign_in
server_is_healthy

step "older version is refused"
sed -i 's/v99.0.0/v0.0.0-aaa/' /broken/install.sh
for f in /broken/simplepanel_v99*.tar.gz; do cp "$f" "${f/v99.0.0/v0.0.0-aaa}"; done
for d in /broken/simplepanel_v99*64; do mv "$d" "${d/v99.0.0/v0.0.0-aaa}"; tar -czf "${d/v99.0.0/v0.0.0-aaa}.tar.gz" -C /broken "$(basename "${d/v99.0.0/v0.0.0-aaa}")"; done
(cd /broken && sha256sum -- *.tar.gz > SHA256SUMS)
if bash /broken/install.sh --from /broken > "$log" 2>&1; then fail "the older version was installed"; fi
grep -q 'newer than' "$log" || fail "downgrade message"

step "HTTPS with Caddy, keeping its other sites"
echo '127.0.0.1 panel.local' >> /etc/hosts # .local makes Caddy use its own authority
installer --from /dist --domain panel.local || fail "--domain"
[ "$(curl -ks --max-time 10 https://panel.local/healthz)" = ok ] || fail "no answer over HTTPS"
grep -q '^:80' /etc/caddy/Caddyfile || fail "the default site is gone"
installer --from /dist || fail "run without --domain"
[ "$(curl -ks --max-time 10 https://panel.local/healthz)" = ok ] || fail "HTTPS was lost"

step "administration and diagnosis"
password=$(simplepanel-admin reset-password -email "$email" | sed -n "s/^Password for $email: //p")
sign_in
installer diagnose || fail "diagnose"
grep -q 'panel and its database answer' "$log" || fail "health in diagnose"
if grep -qF "${secret#*=}" "$log"; then fail "diagnose shows the secret key"; fi

step "uninstall keeps the data"
installer uninstall || fail "uninstall"
[ ! -e /usr/local/bin/simplepanel ] && ! systemctl is-active --quiet simplepanel || fail "still installed"
if grep -q simplepanel /etc/caddy/Caddyfile; then fail "the proxy route is still there"; fi
systemctl is-active --quiet caddy || fail "Caddy stopped"
installer --from /dist || fail "install over kept data"
sign_in
server_is_healthy

step "purge"
refused 'needs --yes' uninstall --purge
installer uninstall --purge --yes || fail "purge"
[ ! -e /etc/simplepanel ] && ! id simplepanel >/dev/null 2>&1 || fail "purge left something"
ls /var/backups/simplepanel/*.dump >/dev/null || fail "purge deleted the backups"
installer uninstall-agent || fail "uninstall-agent"

step "new install that asks for the email address in a terminal"
port=8080
script -qec 'cat /dist/install.sh | bash -s -- --from /dist' /dev/null <<< "$email" > "$log" 2>&1 || fail "install with a question"
grep -q 'Email address of the first owner' "$log" || fail "no question"
password=$(tr -d '\r' < "$log" | sed -n "s/^Password for $email: //p")
sign_in
server_is_healthy
step "passed on $system"
