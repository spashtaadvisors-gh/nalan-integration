#!/usr/bin/env bash
set -euo pipefail

container_name=location-service
image=location-service:latest
network=routerunner-net
database_host=${DATABASE_HOST:-host.docker.internal}
auth_off_local_mode=${AUTH_OFF_LOCAL_MODE:-false}
app_env=${APP_ENV:-development}

: "${DATABASE_URL:?DATABASE_URL is required}"
if [[ "$auth_off_local_mode" == "true" ]]; then
  if [[ "$app_env" != "development" ]]; then
    printf 'ERROR: AUTH_OFF_LOCAL_MODE requires APP_ENV=development\n' >&2
    exit 1
  fi
  : "${LOCAL_TEST_USER_ID:?LOCAL_TEST_USER_ID is required unless AUTH_OFF_LOCAL_MODE=false}"
elif [[ "$auth_off_local_mode" != "false" ]]; then
  printf 'ERROR: AUTH_OFF_LOCAL_MODE must be true or false\n' >&2
  exit 1
fi

database_url="$DATABASE_URL"
case "$database_url" in
  postgresql+asyncpg://*)
    database_url="postgres://${database_url#postgresql+asyncpg://}"
    ;;
esac
database_url="${database_url/@postgres:/@${database_host}:}"

container_id="$(docker container ls --all --quiet --filter "name=^/${container_name}$")"
if [[ -n "$container_id" ]]; then
  docker container rm --force "$container_id"
fi

docker run --detach \
  --name "$container_name" \
  --network "$network" \
  --add-host "host.docker.internal:host-gateway" \
  --restart unless-stopped \
  --env "DATABASE_URL=${database_url}" \
  --env "APP_ENV=${app_env}" \
  --env "AUTH_OFF_LOCAL_MODE=${auth_off_local_mode}" \
  --env "LOCAL_TEST_USER_ID=${LOCAL_TEST_USER_ID:-}" \
  --env "LISTEN_ADDR=${LOCATION_SERVICE_LISTEN_ADDR:-:8081}" \
  --env "REDIS_URL=${REDIS_URL:-redis://redis:6379/0}" \
  --env "REDIS_PARTNER_GEO_KEY=${REDIS_PARTNER_GEO_KEY:-routerunner:partners:locations}" \
  --env "REDIS_PARTNER_LOCATION_TIMESTAMPS_KEY=${REDIS_PARTNER_LOCATION_TIMESTAMPS_KEY:-partner-location-updated-at}" \
  "$image"
