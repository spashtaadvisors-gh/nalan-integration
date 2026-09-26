#!/usr/bin/env bash
set -euo pipefail

container_name=matching-service
image=matching-service:latest
network=routerunner-net
ca_certificate_path=${KAFKA_CA_CERTIFICATE_PATH:-/home/settiy/kafka-broker_pubk.crt}
database_host=${DATABASE_HOST:-host.docker.internal}

: "${KAFKA_MATCHING_SASL_PASSWORD:?KAFKA_MATCHING_SASL_PASSWORD is required}"
: "${DATABASE_URL:?DATABASE_URL is required}"
[[ -f "$ca_certificate_path" ]] || { printf 'Kafka CA certificate not found: %s\n' "$ca_certificate_path" >&2; exit 1; }
database_url="${DATABASE_URL/@postgres:/@${database_host}:}"
docker rm --force "$container_name" >/dev/null 2>&1 || true

exec docker run --detach --name "$container_name" --hostname matching-service \
  --network "$network" --add-host "host.docker.internal:host-gateway" \
  --restart unless-stopped \
  --mount "type=bind,source=${ca_certificate_path},target=/run/secrets/kafka/ca.crt,readonly" \
  --env "KAFKA_ENDPOINT=${KAFKA_ENDPOINT:-kafka:9092}" \
  --env "KAFKA_CONSUMER_TOPIC=delivery.requested.v1" \
  --env "KAFKA_CONSUMER_GROUP=delivery-matching" \
  --env "KAFKA_SSL_CA_FILE=/run/secrets/kafka/ca.crt" \
  --env "KAFKA_SASL_USERNAME=${KAFKA_MATCHING_SERVICE_USERNAME:-matching-service}" \
  --env "KAFKA_SASL_PASSWORD=${KAFKA_MATCHING_SERVICE_PASSWORD}" \
  --env "H3_RESOLUTION=${H3_RESOLUTION:-9}" \
  --env "H3_SEARCH_K=${H3_SEARCH_K:-8}" \
  --env "DATABASE_URL=${database_url}" "$image"
