#!/usr/bin/env bash
# Installs, upgrades and removes Simple Panel and its agent. Safe to run again.
# Each release contains a copy that installs exactly that release.
set -euo pipefail

VERSION=@VERSION@
RELEASE=https://github.com/devsnurul/simple_panel/releases/download/$VERSION
BIN=/usr/local/bin/simplepanel
ADMIN=/usr/local/sbin/simplepanel-admin
CONFIG=/etc/simplepanel/simplepanel.env
UNIT=/etc/systemd/system/simplepanel.service
BACKUPS=/var/backups/simplepanel
DATABASE_URL='postgres:///simplepanel?host=/var/run/postgresql'
CADDYFILE=/etc/caddy/Caddyfile
CADDY_SITE=/etc/caddy/simplepanel.caddy
AGENT_BIN=/usr/local/bin/simplepanel-agent
AGENT_UNIT=/etc/systemd/system/simplepanel-agent.service
AGENT_STATE=/var/lib/simplepanel-agent

COMMAND=panel DOMAIN='' EMAIL='' NAME='' PORT='' URL='' TOKEN='' FROM='' PURGE='' YES=''
TMP='' DUMP='' ROLLBACK='' STARTED=''

usage() {
  cat <<'USAGE'
Usage: install.sh [COMMAND] [OPTIONS]

  panel              install or upgrade the panel on this server (default)
    --email EMAIL      first owner; asked for when missing
    --name NAME        the owner's name
    --domain DOMAIN    serve the panel at https://DOMAIN; opens it to the internet
    --port PORT        local port of the panel (default 8080)
  agent              install or upgrade the agent on this server
    --url URL --token TOKEN   from "Add server" in the panel; not needed to upgrade
  diagnose           show the state of an installation
  uninstall          remove the panel; keep its database and configuration
    --purge            delete those too, after asking; --yes does not ask
  uninstall-agent    remove the agent

  --from DIR         use release files in DIR instead of downloading them
USAGE
}

say() { printf '==> %s\n' "$*"; }
warn() { printf 'Warning: %s\n' "$*" >&2; }
die() { printf 'Error: %s\n' "$*" >&2; exit 1; }

parse() {
  case "${1:-}" in
    panel | agent | diagnose | uninstall | uninstall-agent) COMMAND=$1; shift ;;
  esac
  while [ $# -gt 0 ]; do
    case "$1" in
      -h | --help) usage; exit 0 ;;
      --purge) PURGE=1; shift; continue ;;
      --yes) YES=1; shift; continue ;;
    esac
    [ $# -ge 2 ] || { usage >&2; die "unknown option or missing value: $1"; }
    case "$1" in
      --email) EMAIL=$2 ;;
      --name) NAME=$2 ;;
      --domain) DOMAIN=${2,,} ;;
      --port) PORT=$2 ;;
      --url) URL=$2 ;;
      --token) TOKEN=$2 ;;
      --from) FROM=$(cd "$2" && pwd) ;;
      *) usage >&2; die "unknown option: $1" ;;
    esac
    shift 2
  done
  [[ -z $DOMAIN || $DOMAIN =~ ^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]([a-z0-9-]*[a-z0-9])$ ]] ||
    die "--domain must be a name such as panel.example.com, without https://"
  [[ -z $PORT ]] || { [[ $PORT =~ ^[1-9][0-9]{0,4}$ ]] && [ "$PORT" -ge 1024 ] && [ "$PORT" -le 65535 ]; } ||
    die "--port must be between 1024 and 65535"
  [[ -z $EMAIL || $EMAIL =~ ^[^[:space:]@]+@[^[:space:]@]+$ ]] || die "--email is not an email address"
}

# --- Shared steps ---

check_machine() {
  [ -d /run/systemd/system ] || die "this needs a Linux server that runs systemd"
  case "$(uname -m)" in
    x86_64) ARCH=amd64 ;;
    aarch64) ARCH=arm64 ;;
    *) die "unsupported processor: $(uname -m); amd64 and arm64 are supported" ;;
  esac
  case "$VERSION" in @VERSION*) die "this copy is not from a release; see docs/installation/release.md" ;; esac
}

# Puts the checked, unpacked release of a program in $SRC.
fetch() {
  local name=${1}_${VERSION}_linux_${ARCH}
  local dir=$FROM
  if [ -z "$dir" ]; then
    dir=$TMP
    command -v curl >/dev/null || die "curl is required"
    say "Downloading $1 $VERSION"
    curl --proto '=https' -fsSL --retry 3 --connect-timeout 20 -o "$dir/SHA256SUMS" "$RELEASE/SHA256SUMS"
    curl --proto '=https' -fsSL --retry 3 --connect-timeout 20 -o "$dir/$name.tar.gz" "$RELEASE/$name.tar.gz"
  fi
  grep -F "  $name.tar.gz" "$dir/SHA256SUMS" > "$TMP/expected" || die "no checksum for $name.tar.gz"
  (cd "$dir" && sha256sum --check --strict --quiet "$TMP/expected") || die "$name.tar.gz is damaged or was changed"
  tar -xzf "$dir/$name.tar.gz" -C "$TMP" --no-same-owner
  SRC=$TMP/$name
}

ensure_user() {
  id "$1" >/dev/null 2>&1 || useradd --system --user-group --home-dir /nonexistent --shell /usr/sbin/nologin "$1"
}

# --- Panel ---

postgres() { runuser -u postgres -- "$@"; }
sql() { postgres psql -XAtq -v ON_ERROR_STOP=1 "$@"; }
get_setting() { sed -n "s/^SIMPLEPANEL_$1=//p" "$CONFIG" | tail -n 1; }

set_setting() {
  (umask 077; { grep -v "^SIMPLEPANEL_$1=" "$CONFIG" || true; printf 'SIMPLEPANEL_%s=%s\n' "$1" "$2"; } > "$CONFIG.new")
  mv "$CONFIG.new" "$CONFIG"
}

check_panel_machine() {
  local id version memory disk
  # shellcheck source=/dev/null
  read -r id version < <(. /etc/os-release && echo "$ID ${VERSION_ID:-0}")
  case "$id" in
    ubuntu) dpkg --compare-versions "$version" ge 24.04 || die "the panel needs Ubuntu 24.04 or newer; this is $version" ;;
    debian) dpkg --compare-versions "$version" ge 13 || die "the panel needs Debian 13 or newer; this is $version" ;;
    *) die "the panel installer supports Ubuntu and Debian; this is $id" ;;
  esac
  memory=$(awk '/^MemTotal:/ {print int($2 / 1024)}' /proc/meminfo)
  disk=$(df -Pm /var | awk 'NR == 2 {print $4}')
  say "$id $version on $ARCH: $(nproc) CPU, $memory MB memory, $disk MB free disk"
  [ "$memory" -ge 450 ] || die "at least 512 MB of memory is needed"
  [ "$disk" -ge 1500 ] || die "at least 1.5 GB of free disk space is needed"
}

check_ports() {
  local port=${PORT:-8080} users
  if [ -f "$CONFIG" ]; then
    port=$(get_setting LISTEN_ADDR)
    port=${port##*:}
    # The proxy and this server's agent use the port too.
    [ -z "$PORT" ] || [ "$PORT" = "$port" ] || die "--port works only for a new installation; this one uses $port"
  fi
  users=$(ss -ltnpH "sport = :$port")
  [ -z "$users" ] || [[ $users == *'"simplepanel"'* ]] || die "port $port is in use; choose another with --port"
  [ -n "$DOMAIN" ] || return 0
  users=$(ss -ltnpH "sport = :80 or sport = :443" | grep -v '"caddy"' || true)
  [ -z "$users" ] || die "--domain needs ports 80 and 443, but another program uses them: $users"
}

ask_email() {
  [ -z "$EMAIL" ] || return 0
  # Standard input is the script itself when it is piped to bash.
  if { true < /dev/tty; } 2>/dev/null; then
    read -r -p "Email address of the first owner: " EMAIL < /dev/tty
  fi
  [[ $EMAIL =~ ^[^[:space:]@]+@[^[:space:]@]+$ ]] || die "give the first owner's address with --email"
}

install_packages() {
  local packages=(ca-certificates curl postgresql)
  [ -z "$DOMAIN" ] || packages+=(caddy)
  if ! dpkg-query -W -f '${db:Status-Status}\n' "${packages[@]}" 2>/dev/null | awk -v n="${#packages[@]}" '$1 == "installed" {i++} END {exit i != n}'; then
    say "Installing ${packages[*]}"
    export DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=l
    apt-get -q -o DPkg::Lock::Timeout=300 update > "$TMP/apt.log" 2>&1 &&
      apt-get -qy -o DPkg::Lock::Timeout=300 install "${packages[@]}" >> "$TMP/apt.log" 2>&1 ||
      { tail -n 30 "$TMP/apt.log" >&2; die "could not install the packages"; }
  fi
  # Installing packages can make systemd restart itself, and it does not answer meanwhile.
  local tries=0
  until systemctl enable --quiet --now postgresql 2> "$TMP/systemctl.log"; do
    [ $((++tries)) -lt 15 ] || { cat "$TMP/systemctl.log" >&2; die "PostgreSQL did not start"; }
    sleep 1
  done
  for _ in {1..30}; do postgres pg_isready -q && break; sleep 1; done
  [ "$(sql -c 'SHOW server_version_num')" -ge 160000 ] || die "PostgreSQL 16 or newer is needed; the server on port 5432 is older"
}

database_exists() { [ "$(sql -c "SELECT count(*) FROM pg_database WHERE datname = 'simplepanel'")" = 1 ]; }
owner_exists() {
  [ "$(sql -d simplepanel -c "SELECT to_regclass('public.users') IS NOT NULL")" = t ] &&
    [ "$(sql -d simplepanel -c 'SELECT count(*) > 0 FROM users')" = t ]
}

prepare_panel() {
  ensure_user simplepanel
  if [ ! -f "$CONFIG" ]; then
    # A new secret key could not read what an existing database holds.
    ! database_exists || die "the database simplepanel exists but $CONFIG does not; restore that file first"
    install -d -m 700 /etc/simplepanel
    (
      umask 077
      exec > "$CONFIG.new"
      echo "# Read by simplepanel.service. Back up this file apart from the database."
      echo "SIMPLEPANEL_DATABASE_URL=$DATABASE_URL"
      echo "SIMPLEPANEL_LISTEN_ADDR=127.0.0.1:${PORT:-8080}"
      echo "SIMPLEPANEL_SECRET_KEY=$(head -c 32 /dev/urandom | base64 -w 0)"
    )
    mv "$CONFIG.new" "$CONFIG"
  fi
  [ "$(get_setting DATABASE_URL)" = "$DATABASE_URL" ] ||
    die "this panel uses a database of its own; upgrade it by hand as described in docs/installation/release.md"
  # The role has no password: PostgreSQL accepts only the system user of the same name.
  [ "$(sql -c "SELECT count(*) FROM pg_roles WHERE rolname = 'simplepanel'")" = 1 ] || sql -c 'CREATE ROLE simplepanel LOGIN'
  database_exists || new_database simplepanel
}

new_database() { postgres createdb --owner=simplepanel --template=template0 --encoding=UTF8 --locale=C.UTF-8 "$1"; }

backup() {
  install -d -m 700 "$BACKUPS"
  local file
  file=$BACKUPS/$(date -u +%Y%m%dT%H%M%SZ)-$("$BIN" version).dump
  (umask 077; postgres pg_dump --format=custom simplepanel > "$file.part")
  mv "$file.part" "$file"
  DUMP=$file
  say "Database backed up to $DUMP"
}

start_panel() {
  local port
  port=$(get_setting LISTEN_ADDR)
  systemctl daemon-reload
  systemctl enable --quiet simplepanel
  systemctl restart simplepanel
  for _ in {1..30}; do
    if curl -fs -o /dev/null --max-time 2 "http://127.0.0.1:${port##*:}/readyz"; then return 0; fi
    sleep 1
  done
  journalctl -u simplepanel -n 15 --no-pager -o cat >&2
  return 1
}

install_panel() {
  if [ -x "$BIN" ] && [ -f "$UNIT" ]; then
    local installed
    installed=$("$BIN" version)
    # "~" sorts before the final release, as "-" does in semantic versions.
    ! dpkg --compare-versions "$(tr - '~' <<< "${installed#v}")" gt "$(tr - '~' <<< "${VERSION#v}")" ||
      die "$installed is installed, which is newer than $VERSION"
    say "Upgrading $installed to $VERSION"
    cp -p "$BIN" "$UNIT" "$CONFIG" "$TMP/"
    ROLLBACK=1
    systemctl stop simplepanel
    backup
  else
    say "Installing the panel $VERSION"
  fi
  if [ -n "$DOMAIN" ]; then
    set_setting PUBLIC_URL "https://$DOMAIN"
    set_setting TRUSTED_PROXIES 127.0.0.1/32
  fi
  install -m 755 "$SRC/simplepanel" "$BIN"
  install -m 644 "$SRC/simplepanel.service" "$UNIT"
  install -m 755 "$SRC/simplepanel-admin" "$ADMIN"
  STARTED=1
  start_panel || die "the panel did not start"
  ROLLBACK=''
}

# Puts back the program, configuration and database from before a failed upgrade.
roll_back() {
  warn "the upgrade failed; going back to the previous version"
  systemctl stop simplepanel
  install -m 755 "$TMP/simplepanel" "$BIN" && install -m 644 "$TMP/simplepanel.service" "$UNIT" &&
    install -m 600 "$TMP/simplepanel.env" "$CONFIG" || return 1
  # The old database is dropped only after its replacement is complete.
  if [ -n "$STARTED" ]; then
    postgres dropdb --if-exists simplepanel_restore && new_database simplepanel_restore &&
      postgres pg_restore --exit-on-error --dbname=simplepanel_restore < "$DUMP" &&
      postgres dropdb --force simplepanel &&
      sql -c 'ALTER DATABASE simplepanel_restore RENAME TO simplepanel' || return 1
  fi
  start_panel
}

configure_https() {
  local port new=''
  port=$(get_setting LISTEN_ADDR)
  say "Setting up https://$DOMAIN"
  [ ! -f "$CADDY_SITE" ] || cp "$CADDY_SITE" "$TMP/site"
  printf '# Written by the Simple Panel installer.\n%s {\n\treverse_proxy 127.0.0.1:%s\n}\n' "$DOMAIN" "${port##*:}" > "$CADDY_SITE"
  chmod 644 "$CADDY_SITE"
  if ! grep -qxF "import $CADDY_SITE" "$CADDYFILE"; then
    new=1
    printf '\nimport %s\n' "$CADDY_SITE" >> "$CADDYFILE"
  fi
  if ! caddy validate --adapter caddyfile --config "$CADDYFILE" > "$TMP/caddy.log" 2>&1; then
    tail -n 3 "$TMP/caddy.log" >&2
    if [ -n "$new" ]; then remove_https; elif [ -f "$TMP/site" ]; then cp "$TMP/site" "$CADDY_SITE"; fi
    die "Caddy does not accept the configuration, so it was left as it was"
  fi
  systemctl enable --quiet caddy
  systemctl reload-or-restart caddy
  if command -v ufw >/dev/null && ufw status | grep '^Status: active' >/dev/null; then
    say "Opening ports 80 and 443 in the firewall"
    ufw allow 80/tcp >/dev/null
    ufw allow 443/tcp >/dev/null
  fi
  if ! getent ahosts "$DOMAIN" >/dev/null; then
    warn "$DOMAIN has no DNS record yet; point it at this server and Caddy will get a certificate"
    return
  fi
  for _ in {1..15}; do
    if curl -fs -o /dev/null --max-time 5 "https://$DOMAIN/healthz"; then return; fi
    sleep 2
  done
  warn "https://$DOMAIN does not answer yet; check its DNS record, ports 80 and 443, and: journalctl -u caddy"
}

remove_https() {
  [ -f "$CADDY_SITE" ] || return 0
  rm "$CADDY_SITE"
  sed -i "\|^import $CADDY_SITE\$|d" "$CADDYFILE"
}

# Shows this server in the new panel. The panel works without it, so problems only warn.
add_this_server() {
  local token port
  if [ -f "$AGENT_STATE/state.json" ]; then
    warn "this server already has an agent. To show it in this panel, use Add server and run the command it shows"
    return
  fi
  port=$(get_setting LISTEN_ADDR)
  token=$("$ADMIN" add-server -name "$(hostname)") &&
    (URL=http://127.0.0.1:${port##*:} TOKEN=$token; fetch simplepanel-agent && install_agent) ||
    warn "this server was not added; use Add server in the panel"
}

panel() {
  check_machine
  check_panel_machine
  command -v ss >/dev/null || die "ss is required; install the package iproute2"
  check_ports
  [ -f "$CONFIG" ] || ask_email
  fetch simplepanel
  install_packages
  prepare_panel
  local new=''
  owner_exists || { new=1; ask_email; }
  install_panel
  [ -z "$DOMAIN" ] || configure_https
  if [ -n "$new" ]; then
    add_this_server
    say "Creating the first owner"
    "$ADMIN" create-owner -email "$EMAIL" -name "${NAME:-${EMAIL%@*}}"
  fi

  local address port
  address=$(get_setting PUBLIC_URL)
  port=$(get_setting LISTEN_ADDR)
  port=${port##*:}
  echo
  say "Simple Panel $VERSION is running"
  if [ -n "$address" ]; then
    echo "Open $address and turn on two-factor sign-in under Settings."
  else
    echo "It is reachable only from this server. From your computer, run:"
    echo "  ssh -L $port:127.0.0.1:$port USER@THIS-SERVER"
    echo "and open http://localhost:$port. To use a domain instead, run this again with --domain."
  fi
  if [ -n "$new" ]; then
    echo "Back up $CONFIG: it holds the key that protects stored secrets."
  elif [ -x "$AGENT_BIN" ] && [ "$("$AGENT_BIN" version)" != "$VERSION" ]; then
    echo "The agent on this server is still $("$AGENT_BIN" version). Upgrade it with the command: agent"
  fi
}

# --- Agent ---

install_agent() {
  say "Installing the agent $VERSION"
  ensure_user simplepanel-agent
  install -d -o simplepanel-agent -g simplepanel-agent -m 700 "$AGENT_STATE"
  [ ! -x "$AGENT_BIN" ] || cp -p "$AGENT_BIN" "$TMP/previous-agent"
  install -m 755 "$SRC/simplepanel-agent" "$AGENT_BIN" &&
    install -m 644 "$SRC/simplepanel-agent.service" "$AGENT_UNIT" &&
    systemctl daemon-reload || return 1
  if [ -n "$TOKEN" ]; then
    runuser -u simplepanel-agent -- "$AGENT_BIN" enroll -url "$URL" -token "$TOKEN" >/dev/null || return 1
  fi
  systemctl enable --quiet simplepanel-agent
  systemctl restart simplepanel-agent
  sleep 3
  if ! systemctl is-active --quiet simplepanel-agent; then
    journalctl -u simplepanel-agent -n 15 --no-pager -o cat >&2
    if [ -f "$TMP/previous-agent" ]; then
      install -m 755 "$TMP/previous-agent" "$AGENT_BIN"
      systemctl restart simplepanel-agent
      warn "the previous agent was put back"
    fi
    return 1
  fi
}

agent() {
  check_machine
  [ "$(systemctl --version | awk 'NR == 1 {print int($2)}')" -ge 246 ] || die "the agent needs systemd 246 or newer"
  if [ -n "$URL$TOKEN" ]; then
    [ -n "$URL" ] && [ -n "$TOKEN" ] || die "--url and --token belong together"
  elif [ ! -f "$AGENT_STATE/state.json" ]; then
    die "this server is not enrolled: choose Add server in the panel and run the command it shows"
  fi
  fetch simplepanel-agent
  install_agent || die "the agent could not be started or connected"
  say "The agent is running"
}

# --- Diagnose and remove ---

diagnose() {
  local unit port
  (. /etc/os-release && echo "System:   $PRETTY_NAME, $(uname -m), kernel $(uname -r)")
  free -m | awk '/^Mem/ {print "Memory:   " $7 " MB available of " $2 " MB"}'
  df -Pm /var | awk 'NR == 2 {print "Disk:     " $4 " MB free of " $2 " MB"}'
  for unit in simplepanel postgresql caddy simplepanel-agent; do
    if systemctl cat "$unit" >/dev/null 2>&1; then printf 'Service:  %s is %s\n' "$unit" "$(systemctl is-active "$unit" || true)"; fi
  done
  if [ -x "$BIN" ]; then echo "Panel:    $("$BIN" version)"; fi
  if [ -x "$AGENT_BIN" ]; then echo "Agent:    $("$AGENT_BIN" version)"; fi
  if [ -f "$CONFIG" ]; then
    port=$(get_setting LISTEN_ADDR)
    if curl -fs -o /dev/null --max-time 5 "http://127.0.0.1:${port##*:}/readyz"; then
      echo "Health:   the panel and its database answer"
    else
      echo "Health:   the panel does not answer or cannot reach its database"
    fi
  fi
  for unit in simplepanel simplepanel-agent; do
    if systemctl cat "$unit" >/dev/null 2>&1; then
      printf '\nLast messages of %s:\n' "$unit"
      journalctl -u "$unit" -n 15 --no-pager -o short-iso
    fi
  done
}

uninstall() {
  local answer=''
  if [ -n "$PURGE" ] && [ -z "$YES" ]; then
    { true < /dev/tty; } 2>/dev/null || die "--purge needs --yes when there is no terminal"
    read -r -p "This deletes the panel's database and secret key. Type delete to continue: " answer < /dev/tty
    [ "$answer" = delete ] || die "nothing was removed"
  fi
  if [ -f "$UNIT" ]; then systemctl disable --quiet --now simplepanel; fi
  rm -f "$UNIT" "$BIN" "$ADMIN"
  systemctl daemon-reload
  if [ -f "$CADDY_SITE" ]; then
    remove_https
    systemctl reload-or-restart caddy || warn "Caddy did not reload; check: journalctl -u caddy"
  fi
  if [ -n "$PURGE" ]; then
    if id postgres >/dev/null 2>&1; then
      postgres dropdb --if-exists --force simplepanel
      postgres dropuser --if-exists simplepanel
    fi
    rm -rf /etc/simplepanel
    if id simplepanel >/dev/null 2>&1; then userdel simplepanel; fi
    say "The panel, its database and its configuration are removed"
  else
    say "The panel is removed. Its database and /etc/simplepanel are kept; install again to use them"
  fi
  if [ -d "$BACKUPS" ]; then echo "Backups are still in $BACKUPS."; fi
  if [ -x "$AGENT_BIN" ]; then echo "The agent is still installed; remove it with: uninstall-agent"; fi
}

uninstall_agent() {
  if [ -f "$AGENT_UNIT" ]; then systemctl disable --quiet --now simplepanel-agent; fi
  rm -f "$AGENT_UNIT" "$AGENT_BIN"
  rm -rf "$AGENT_STATE"
  systemctl daemon-reload
  if id simplepanel-agent >/dev/null 2>&1; then userdel simplepanel-agent; fi
  say "The agent and its key are removed. Remove the server in the panel too"
}

finish() {
  local status=$?
  trap - EXIT
  set +e
  if [ -n "$ROLLBACK" ]; then
    if roll_back; then
      warn "the previous version is running again"
    else
      warn "the previous version could not be restored. The database backup is: ${DUMP:-none, the database was not changed}"
    fi
  fi
  if [ -n "$TMP" ]; then rm -rf "$TMP"; fi
  if [ "$status" -ne 0 ] && [ "$COMMAND" != diagnose ]; then echo "Not finished. It is safe to run this again." >&2; fi
  exit "$status"
}

main() {
  parse "$@"
  [ "$(id -u)" = 0 ] || die "run this as root, for example with sudo"
  umask 022
  TMP=$(mktemp -d)
  trap finish EXIT
  trap 'exit 130' INT TERM HUP
  cd /
  "${COMMAND/-/_}"
}

# On one line and last, so that an incomplete download does nothing.
main "$@" < /dev/null
