#!/usr/bin/env bash
set -euo pipefail

container_name=delivery-service
image=delivery-service:latest
network=routerunner-net
database_host=${DATABASE_HOST:-host.docker.internal}

: "${DATABASE_URL:?DATABASE_URL is required}"
: "${GATEWAY_DELIVERY_TOKEN:?GATEWAY_DELIVERY_TOKEN is required}"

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
  --hostname delivery-service \
  --user "$(id -u):$(id -g)" \
  --network "$network" \
  --add-host "host.docker.internal:host-gateway" \
  --restart unless-stopped \
  --env "DATABASE_URL=${database_url}" \
  --env "LISTEN_ADDR=:8080" \
  --env "INTERNAL_MTLS_ENABLED=false" \
  --env "GATEWAY_DELIVERY_TOKEN=${GATEWAY_DELIVERY_TOKEN}" \
  "$image"
