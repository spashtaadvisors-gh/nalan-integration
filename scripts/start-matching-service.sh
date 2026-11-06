#!/usr/bin/env bash
set -euo pipefail

container_name=matching-service
image=matching-service:latest
network=routerunner-net
database_host=${DATABASE_HOST:-host.docker.internal}
kafka_ca_path=${KAFKA_CA_CERTIFICATE_PATH:-/home/settiy/kafka-broker_pubk.crt}
auth_off_local_mode=${AUTH_OFF_LOCAL_MODE:-false}
app_env=${APP_ENV:-development}

: "${DATABASE_URL:?DATABASE_URL is required}"
: "${KAFKA_MATCHING_SERVICE_PASSWORD:?KAFKA_MATCHING_SERVICE_PASSWORD is required}"
if [[ "$auth_off_local_mode" == "false" ]]; then
  : "${MATCHING_SERVICE_TOKEN:?MATCHING_SERVICE_TOKEN is required unless AUTH_OFF_LOCAL_MODE=true}"
elif [[ "$auth_off_local_mode" != "true" || "$app_env" != "development" ]]; then
  printf 'ERROR: AUTH_OFF_LOCAL_MODE requires APP_ENV=development\n' >&2
  exit 1
fi

if [[ ! -f "$kafka_ca_path" ]]; then
  printf 'ERROR: Kafka CA certificate not found: %s\n' "$kafka_ca_path" >&2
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
  --hostname matching-service \
  --user "$(id -u):$(id -g)" \
  --network "$network" \
  --add-host "host.docker.internal:host-gateway" \
  --restart unless-stopped \
  --mount "type=bind,source=${kafka_ca_path},target=/run/secrets/kafka/ca.crt,readonly" \
  --env "DATABASE_URL=${database_url}" \
  --env "APP_ENV=${app_env}" \
  --env "REDIS_URL=${REDIS_URL:-redis://redis:6379/0}" \
  --env "KAFKA_ENDPOINT=${KAFKA_ENDPOINT:-kafka:9092}" \
  --env "KAFKA_SSL_CA_FILE=/run/secrets/kafka/ca.crt" \
  --env "KAFKA_MATCHING_SERVICE_USERNAME=${KAFKA_MATCHING_SERVICE_USERNAME:-matching-service}" \
  --env "KAFKA_MATCHING_SERVICE_PASSWORD=${KAFKA_MATCHING_SERVICE_PASSWORD}" \
  --env "LISTEN_ADDR=:8081" \
  --env "INTERNAL_MTLS_ENABLED=false" \
  --env "AUTH_OFF_LOCAL_MODE=${auth_off_local_mode}" \
  --env "MATCHING_SERVICE_TOKEN=${MATCHING_SERVICE_TOKEN:-}" \
  --env "REDIS_PARTNER_GEO_KEY=${REDIS_PARTNER_GEO_KEY:-routerunner:partners:locations}" \
  --env "REDIS_PARTNER_LOCATION_TIMESTAMPS_KEY=${REDIS_PARTNER_LOCATION_TIMESTAMPS_KEY:-partner-location-updated-at}" \
  --env "REDIS_AVAILABLE_PARTNERS_KEY=${REDIS_AVAILABLE_PARTNERS_KEY:-available-partners}" \
  --env "PARTNER_LOCATION_MAX_AGE=${PARTNER_LOCATION_MAX_AGE:-2m}" \
  --env "OFFER_TTL=${OFFER_TTL:-60s}" \
  "$image"
