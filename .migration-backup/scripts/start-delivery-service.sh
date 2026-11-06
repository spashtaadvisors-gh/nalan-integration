#!/usr/bin/env bash
set -euo pipefail

container_name=delivery-service
image=delivery-service:latest
network=routerunner-net
database_host=${DATABASE_HOST:-host.docker.internal}
auth_off_local_mode=${AUTH_OFF_LOCAL_MODE:-false}
app_env=${APP_ENV:-development}

: "${DATABASE_URL:?DATABASE_URL is required}"
if [[ "$auth_off_local_mode" == "false" ]]; then
  : "${GATEWAY_DELIVERY_TOKEN:?GATEWAY_DELIVERY_TOKEN is required unless AUTH_OFF_LOCAL_MODE=true}"
elif [[ "$auth_off_local_mode" != "true" || "$app_env" != "development" ]]; then
  printf 'ERROR: AUTH_OFF_LOCAL_MODE requires APP_ENV=development\n' >&2
  exit 1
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
  --hostname delivery-service \
  --user "$(id -u):$(id -g)" \
  --network "$network" \
  --add-host "host.docker.internal:host-gateway" \
  --restart unless-stopped \
  --env "DATABASE_URL=${database_url}" \
  --env "APP_ENV=${app_env}" \
  --env "LISTEN_ADDR=:8080" \
  --env "INTERNAL_MTLS_ENABLED=false" \
  --env "AUTH_OFF_LOCAL_MODE=${auth_off_local_mode}" \
  --env "GATEWAY_DELIVERY_TOKEN=${GATEWAY_DELIVERY_TOKEN:-}" \
  "$image"
