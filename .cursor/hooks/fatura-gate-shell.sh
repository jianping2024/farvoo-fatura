#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
payload="$(cat)"
if ! err="$(printf '%s' "$payload" | bash "$ROOT/scripts/agent-gates/gate.sh" hook-commit 2>&1)"; then
  node -e 'process.stdout.write(JSON.stringify({ permission: "deny", user_message: process.argv[1], agent_message: process.argv[1] }) + "\n")' "$err"
  printf '%s\n' "$err" >&2
  exit 2
fi
printf '{"permission":"allow"}\n'
