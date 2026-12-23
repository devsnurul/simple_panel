#!/usr/bin/env bash
# Builds the release archives in dist-release/ from the current checkout.
# The web interface must already be exported: run it through "make release".
set -euo pipefail
version=${1:?usage: scripts/release.sh VERSION}
out=dist-release
flags="-s -w -X github.com/devsnurul/simple_panel/internal/version.Version=$version"
mkdir "$out" # fails if it exists, so old files cannot slip in

# Licenses of everything compiled into the programs require their text to be included.
# Left out: @img/* is an image library that the exported site does not contain, and
# client-only is an empty marker package without a license file.
notices=$out/THIRD_PARTY_NOTICES
{
  echo "Simple Panel includes the following software."
  printf '\n===== Go =====\n\n'
  cat "$(go env GOROOT)/LICENSE"
  GOOS=linux go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}{{"\t"}}{{.Dir}}{{end}}{{end}}' ./cmd/... | sort -u
  (cd web && npm ls --omit=dev --all --parseable --long | sed '1d' | grep -vE '/node_modules/(@img/|client-only:)' | awk -F: '{print $2 "\t" $1}' | sort -u)
} | while IFS=$'\t' read -r name dir; do
  if [ -z "${dir:-}" ]; then echo "$name"; continue; fi
  printf '\n===== %s =====\n\n' "$name"
  find "$dir" -maxdepth 1 -type f \( -iname 'license*' -o -iname 'copying*' -o -iname 'notice*' \) -exec cat {} + | grep . ||
    { echo "no license text found for $name" >&2; exit 1; }
done > "$notices"

for arch in amd64 arm64; do
  for program in simplepanel simplepanel-agent; do
    name=${program}_${version}_linux_${arch}
    mkdir "$out/$name"
    CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags "$flags" -o "$out/$name/$program" "./cmd/$program"
    cp LICENSE "$notices" "$out/$name/"
    if [ "$program" = simplepanel-agent ]; then cp installers/agent/simplepanel-agent.service "$out/$name/"
    else cp installers/panel/* "$out/$name/"; fi
    tar -C "$out" --owner=0 --group=0 --numeric-owner -czf "$out/$name.tar.gz" "$name"
  done
done
sed "s/@VERSION@/$version/" installers/install.sh > "$out/install.sh"
(cd "$out" && sha256sum -- *.tar.gz install.sh > SHA256SUMS && cat SHA256SUMS)
