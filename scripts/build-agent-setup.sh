#!/usr/bin/env bash
# Deterministic public bootstrap: the pinned asset includes both child scripts.
set -euo pipefail
cd "$(dirname "$0")/.."
cat scripts/agent-setup.sh
for file in install.sh upgrade-agent.sh; do
  if [[ $file == install.sh ]]; then
    name=install
  else
    name=maintenance
  fi
  delim="ASTELO_${name^^}_PAYLOAD"
  if grep -Fxq "$delim" "$file" || [[ -n $(tail -c 1 "$file") ]]; then
    echo "Invalid payload delimiter or missing final newline: $file" >&2
    exit 1
  fi
  printf '\nastelo_%s_payload() {\n  cat <<\x27%s\x27\n' "$name" "$delim"
  cat "$file"
  printf '%s\n}\n' "$delim"
done
printf '\nmain "$@"\n'
