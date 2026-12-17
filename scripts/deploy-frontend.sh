#!/usr/bin/env bash
set -euo pipefail

VERSION="${1:-1.0.0}"
FUNCTION_NAME="${YC_FUNCTION_NAME:-guestbook-frontend}"

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT
TMP_ZIP="$TMP_DIR/frontend.zip"

(
  cd "$ROOT_DIR/frontend"
  zip -q "$TMP_ZIP" handler.go index.html
)

yc serverless function version create \
  --function-name="$FUNCTION_NAME" \
  --runtime=golang123 \
  --entrypoint=handler.Handler \
  --memory=128m \
  --execution-timeout=60s \
  --source-path="$TMP_ZIP" \
  --environment="FRONTEND_VERSION=$VERSION"

echo "Deployed frontend: function=$FUNCTION_NAME version=$VERSION"
