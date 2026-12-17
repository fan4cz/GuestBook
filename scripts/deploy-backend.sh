#!/usr/bin/env bash
set -euo pipefail

VERSION="${1:-1.0.0}"
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

if [[ -f "$ROOT_DIR/.env" ]]; then
  set -a
  source "$ROOT_DIR/.env"
  set +a
fi

: "${YC_REGISTRY_ID:?YC_REGISTRY_ID is required}"
: "${YDB_DSN:?YDB_DSN is required}"
: "${BACKEND_SA_ID:?BACKEND_SA_ID is required}"

CONTAINER_1_NAME="${CONTAINER_1_NAME:-guestbook-backend-1}"
CONTAINER_2_NAME="${CONTAINER_2_NAME:-guestbook-backend-2}"

IMAGE="cr.yandex/${YC_REGISTRY_ID}/guestbook-backend:${VERSION}"

echo "Building image: $IMAGE"
docker build --platform linux/amd64 --provenance=false --sbom=false -t "$IMAGE" "$ROOT_DIR/backend"

echo "Pushing image..."
docker push "$IMAGE"

deploy_replica() {
  local container_name="$1"
  local replica_name="$2"

  echo "Deploying $container_name ($replica_name)..."
  yc serverless container revision deploy \
    --container-name="$container_name" \
    --image="$IMAGE" \
    --cores=1 \
    --memory=128MB \
    --concurrency=4 \
    --execution-timeout=5s \
    --service-account-id="$BACKEND_SA_ID" \
    --environment="BACKEND_VERSION=$VERSION,REPLICA_NAME=$replica_name,YDB_DSN=$YDB_DSN"
}

deploy_replica "$CONTAINER_1_NAME" "replica-1"
deploy_replica "$CONTAINER_2_NAME" "replica-2"

echo "Backend deployed: version=$VERSION"
