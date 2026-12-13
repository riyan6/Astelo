#!/usr/bin/env bash
# Run from a checkout with an already-built web UI.
set -euo pipefail
cd "$(dirname "$0")/.."
tag=${1:?usage: scripts/package.sh vX.Y.Z[-prerelease]}
[[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[a-zA-Z0-9.-]+)?$ ]] || exit 2
test -s dist/index.html
for script in install.sh upgrade-server.sh upgrade-agent.sh; do
  grep -Fxq "tag=$tag" "$script" || { echo "$script must match release tag" >&2; exit 1; }
done
out="$PWD/release"
mkdir -p "$out"
cp install.sh upgrade-server.sh upgrade-agent.sh "$out/"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export CGO_ENABLED=0 GOOS=linux
if command -v sha256sum >/dev/null; then
  agent_sha=$(sha256sum upgrade-agent.sh | cut -d" " -f1)
  installer_sha=$(sha256sum install.sh | cut -d" " -f1)
else
  agent_sha=$(shasum -a 256 upgrade-agent.sh | cut -d" " -f1)
  installer_sha=$(shasum -a 256 install.sh | cut -d" " -f1)
fi
for arch in amd64 arm64; do
  name=astelo-$tag-linux-$arch
  dest="$tmp/$name"
  mkdir -p "$dest"
  for role in server agent; do
    GOARCH="$arch" go build -trimpath -ldflags="-s -w -X astral/internal/protocol.BuildVersion=$tag -X astral/internal/protocol.InstallerSHA256=$installer_sha -X astral/internal/protocol.AgentUpgradeSHA256=$agent_sha" \
      -o "$dest/astelo-$role" "./cmd/$role"
  done
  cp -R dist deploy "$dest/"
  cp docs/deployment.md "$dest/"
  cp -R docs "$dest/"
  cp README.md install.sh upgrade-server.sh upgrade-agent.sh "$dest/"
  printf '%s\n' "$tag" > "$dest/VERSION"
  COPYFILE_DISABLE=1 tar -czf "$out/$name.tar.gz" -C "$tmp" "$name"
done
cd "$out"
if command -v sha256sum >/dev/null; then
  sha256sum astelo-"$tag"-linux-{amd64,arm64}.tar.gz install.sh upgrade-server.sh upgrade-agent.sh > SHA256SUMS
else
  shasum -a 256 astelo-"$tag"-linux-{amd64,arm64}.tar.gz install.sh upgrade-server.sh upgrade-agent.sh > SHA256SUMS
fi
cat SHA256SUMS
