#!/usr/bin/env bash
# Exercise the actual standalone script gates without touching an installed service.
set -euo pipefail
cd "$(dirname "$0")/.."
for script in upgrade-server.sh upgrade-agent.sh; do
  # The two standalone upgraders must not depend on another local script.
  eval "$(sed -n '/^supported_beta_source() {$/,/^}$/p' "$script")"
  target=$(sed -n 's/^tag=//p' "$script")
  target_number=${target##*.}
  for ((v=1; v<target_number; v++)); do
    supported_beta_source "v0.1.0-beta.$v" "$target" 1
    if ((v >= 9)); then
      supported_beta_source "v0.1.0-beta.$v" "$target" 9
    elif supported_beta_source "v0.1.0-beta.$v" "$target" 9; then
      echo "OpenRC accepted pre-OpenRC beta.$v" >&2; exit 1
    fi
  done
  for bad in "$target" "v0.1.0-beta.$((target_number+1))" v0.1.0-beta.0 v0.1.0-beta.018 \
    v0.1.0-beta.-1 v0.1.0-beta.18-extra v0.1.0-beta.9999999999999 v0.2.0-beta.18 v0.1.0 dev; do
    if supported_beta_source "$bad" "$target" 1; then
      echo "$script accepted invalid old version $bad" >&2; exit 1
    fi
  done
  # A later release does not need another hand-maintained list.
  supported_beta_source v0.1.0-beta.41 v0.1.0-beta.42 1
  if supported_beta_source v0.1.0-beta.18 v0.2.0-beta.20 1; then exit 1; fi
done
grep -Fq 'supported_beta_source "$or_old" "$tag" 9' deploy/openrc/agent.sh
echo "Server, systemd Agent and OpenRC source-version gates verified"
