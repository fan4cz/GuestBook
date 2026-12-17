#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

if [[ -f "$ROOT_DIR/.env" ]]; then
  set -a
  source "$ROOT_DIR/.env"
  set +a
fi

: "${YDB_DSN:?YDB_DSN is required}"

if [[ -z "${YDB_SA_KEY_FILE:-}" && -z "${YDB_ACCESS_TOKEN:-}" ]]; then
  export YDB_ACCESS_TOKEN="$(yc iam create-token)"
fi

(
  cd "$ROOT_DIR/backend"
  go run . --init-db
)
