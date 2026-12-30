#!/usr/bin/env bash
set -euo pipefail

container_name=outbox-service
image=outbox-service:latest
network=routerunner-net
database_host=${DATABASE_HOST:-host.docker.internal}

: "${DATABASE_URL:?DATABASE_URL is required}"
: "${EVENT_GRID_TOPIC_ENDPOINT:?EVENT_GRID_TOPIC_ENDPOINT is required}"

azure_credential_env=()
if [[ -n "${AZURE_TENANT_ID:-}" || -n "${AZURE_CLIENT_ID:-}" || -n "${AZURE_CLIENT_SECRET:-}" ]]; then
  : "${AZURE_TENANT_ID:?AZURE_TENANT_ID is required when using a local service principal}"
  : "${AZURE_CLIENT_ID:?AZURE_CLIENT_ID is required when using a local service principal}"
  : "${AZURE_CLIENT_SECRET:?AZURE_CLIENT_SECRET is required when using a local service principal}"
  azure_credential_env+=(
    --env "AZURE_TENANT_ID=${AZURE_TENANT_ID}"
    --env "AZURE_CLIENT_ID=${AZURE_CLIENT_ID}"
    --env "AZURE_CLIENT_SECRET=${AZURE_CLIENT_SECRET}"
  )
fi

database_url="$DATABASE_URL"
case "$database_url" in
  postgresql+asyncpg://*)
    database_url="postgres://${database_url#postgresql+asyncpg://}"
    ;;
esac
database_url="${database_url/@postgres:/@${database_host}:}"

docker container rm --force "$container_name" >/dev/null 2>&1 || true
docker run --detach \
  --name "$container_name" \
  --hostname outbox-service \
  --network "$network" \
  --add-host "host.docker.internal:host-gateway" \
  --restart unless-stopped \
  --env "DATABASE_URL=${database_url}" \
  --env "EVENT_GRID_TOPIC_ENDPOINT=${EVENT_GRID_TOPIC_ENDPOINT}" \
  --env "OUTBOX_POLL_INTERVAL=${OUTBOX_POLL_INTERVAL:-2s}" \
  --env "OUTBOX_BATCH_SIZE=${OUTBOX_BATCH_SIZE:-50}" \
  "${azure_credential_env[@]}" \
  "$image"
