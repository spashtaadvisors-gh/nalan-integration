#!/usr/bin/env bash
set -euo pipefail

container_name=location-service
image=location-service:latest
network=routerunner-net
certificate_path=/home/settiy/kafka-broker_pubk.crt
database_host=${DATABASE_HOST:-host.docker.internal}

: "${KAFKA_LOCATION_SERVICE_PASSWORD:?KAFKA_LOCATION_SERVICE_PASSWORD is required}"
: "${DATABASE_URL:?DATABASE_URL is required}"

database_url="$DATABASE_URL"
case "$database_url" in
  postgresql+asyncpg://*)
    database_url="postgres://${database_url#postgresql+asyncpg://}"
    ;;
esac
database_url="${database_url/@postgres:/@${database_host}:}"

if [[ ! -f "$certificate_path" ]]; then
  printf 'Kafka CA certificate not found: %s\n' "$certificate_path" >&2
  exit 1
fi

container_id="$(docker container ls --all --quiet --filter "name=^/${container_name}$")"
if [[ -n "$container_id" ]]; then
  docker container rm --force "$container_id"
fi

docker run --detach \
  --name "$container_name" \
  --network "$network" \
  --add-host "host.docker.internal:host-gateway" \
  --restart unless-stopped \
  --mount "type=bind,source=${certificate_path},target=/run/secrets/kafka/ca.crt,readonly" \
  --env "DATABASE_URL=${database_url}" \
  --env "LISTEN_ADDR=${LOCATION_SERVICE_LISTEN_ADDR:-:8081}" \
  --env "REDIS_URL=${REDIS_URL:-redis://redis:6379/0}" \
  --env "REDIS_PARTNER_GEO_KEY=${REDIS_PARTNER_GEO_KEY:-routerunner:partners:locations}" \
  --env "REDIS_PARTNER_LOCATION_TIMESTAMPS_KEY=${REDIS_PARTNER_LOCATION_TIMESTAMPS_KEY:-partner-location-updated-at}" \
  --env "KAFKA_ENDPOINT=${KAFKA_ENDPOINT:-kafka:9092}" \
  --env "KAFKA_LOCATION_CONSUMER_GROUP=${KAFKA_LOCATION_CONSUMER_GROUP:-location-service}" \
  --env "KAFKA_LOCATION_SERVICE_USERNAME=${KAFKA_LOCATION_SERVICE_USERNAME:-location-service}" \
  --env "KAFKA_LOCATION_SERVICE_PASSWORD=${KAFKA_LOCATION_SERVICE_PASSWORD}" \
  "$image"
