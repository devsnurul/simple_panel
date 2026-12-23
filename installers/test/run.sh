#!/usr/bin/env bash
# Tests the installer from dist-release/ on a clean systemd machine in a container.
# Needs Docker. Usage: installers/test/run.sh IMAGE, for example debian:13
set -euo pipefail
export MSYS_NO_PATHCONV=1 # Git Bash on Windows would rewrite container paths
image=${1:?usage: installers/test/run.sh IMAGE}
name=simplepanel-installer-test-${image//[:.]/-}
cd "$(dirname "$0")/../.."

docker build -q -t "$name" - <<DOCKERFILE
FROM $image
RUN apt-get -q update && apt-get -qy install systemd systemd-sysv dbus iproute2 curl ca-certificates && rm -rf /var/lib/apt/lists/*
CMD ["/sbin/init"]
DOCKERFILE
trap 'docker rm -fv "$name" >/dev/null; docker rmi "$name" >/dev/null' EXIT
# Privileged because systemd and the sandboxing of the services need it.
docker run -d --name "$name" --hostname test-server --privileged --cgroupns=private \
  --tmpfs /run --tmpfs /tmp "$name" >/dev/null
docker cp -q dist-release "$name:/dist"
docker cp -q installers/test/inside.sh "$name:/inside.sh"
docker exec "$name" bash /inside.sh
