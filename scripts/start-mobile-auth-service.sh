#!/usr/bin/env bash
set -euo pipefail

container_name=mobile-auth-service
image=mobile-auth-service:latest
network=routerunner-net
database_host=${DATABASE_HOST:-host.docker.internal}

: "${DATABASE_URL:?DATABASE_URL is required}"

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
  --hostname mobile-auth-service \
  --network "$network" \
  --add-host "host.docker.internal:host-gateway" \
  --restart unless-stopped \
  --env "DATABASE_URL=${database_url}" \
  --env "LISTEN_ADDR=:8080" \
  --env "APP_ENV=${APP_ENV:-production}" \
  --env "MOBILE_SESSION_TTL=${MOBILE_SESSION_TTL:-720h}" \
  --env "OTP_PEPPER=${OTP_PEPPER:-}" \
  --env "SMS_PROVIDER_URL=${SMS_PROVIDER_URL:-}" \
  --env "SMS_PROVIDER_BEARER_TOKEN=${SMS_PROVIDER_BEARER_TOKEN:-}" \
  "$image"
