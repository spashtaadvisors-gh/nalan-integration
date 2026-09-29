#!/usr/bin/env bash
set -euo pipefail

container_name=outbox-service
image=outbox-service:latest
network=routerunner-net
database_host=${DATABASE_HOST:-host.docker.internal}
ca_certificate_path=${KAFKA_CA_CERTIFICATE_PATH:-/home/settiy/kafka-broker_pubk.crt}

: "${DATABASE_URL:?DATABASE_URL is required}"
: "${KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME:?KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME is required}"
: "${KAFKA_OUTBOX_EVENTS_SERVICE_PASSWORD:?KAFKA_OUTBOX_EVENTS_SERVICE_PASSWORD is required}"

if [[ ! -f "$ca_certificate_path" ]]; then
  printf 'ERROR: Kafka CA certificate not found: %s\n' "$ca_certificate_path" >&2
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
  --hostname outbox-service \
  --network "$network" \
  --add-host "host.docker.internal:host-gateway" \
  --restart unless-stopped \
  --mount "type=bind,source=${ca_certificate_path},target=/run/secrets/kafka/ca.crt,readonly" \
  --env "DATABASE_URL=${database_url}" \
  --env "KAFKA_ENDPOINT=${KAFKA_ENDPOINT:-kafka:9092}" \
  --env "KAFKA_SSL_CA_FILE=/run/secrets/kafka/ca.crt" \
  --env "KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME=${KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME}" \
  --env "KAFKA_OUTBOX_EVENTS_SERVICE_PASSWORD=${KAFKA_OUTBOX_EVENTS_SERVICE_PASSWORD}" \
  --env "OUTBOX_POLL_INTERVAL=${OUTBOX_POLL_INTERVAL:-2s}" \
  --env "OUTBOX_BATCH_SIZE=${OUTBOX_BATCH_SIZE:-50}" \
  "$image"
