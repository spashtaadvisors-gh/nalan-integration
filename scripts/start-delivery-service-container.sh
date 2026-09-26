#!/usr/bin/env bash
set -euo pipefail

container_name=delivery-service
image=delivery-service:latest
network=routerunner-net
ca_certificate_path=${KAFKA_CA_CERTIFICATE_PATH:-/home/settiy/kafka-broker_pubk.crt}
database_host=${DATABASE_HOST:-host.docker.internal}

: "${KAFKA_DELIVERY_SERVICE_PASSWORD:?KAFKA_DELIVERY_SERVICE_PASSWORD is required}"
: "${DATABASE_URL:?DATABASE_URL is required}"

if [[ ! -f "$ca_certificate_path" ]]; then
  printf 'Kafka CA certificate not found: %s\n' "$ca_certificate_path" >&2
  exit 1
fi

database_url="${DATABASE_URL/@postgres:/@${database_host}:}"

existing_container_id="$(docker container ls --all --quiet --filter "name=^/${container_name}$")"
if [[ -n "$existing_container_id" ]]; then
  docker container rm --force "$existing_container_id"
fi

exec docker run --detach \
  --name "$container_name" \
  --hostname delivery-service \
  --network "$network" \
  --add-host "host.docker.internal:host-gateway" \
  --restart unless-stopped \
  --mount "type=bind,source=${ca_certificate_path},target=/run/secrets/kafka/ca.crt,readonly" \
  --env "KAFKA_ENDPOINT=${KAFKA_ENDPOINT:-kafka:9092}" \
  --env "KAFKA_CONSUMER_TOPIC=${KAFKA_CONSUMER_TOPIC:-delivery.offer.created.v1}" \
  --env "KAFKA_CONSUMER_GROUP=${KAFKA_CONSUMER_GROUP:-delivery-service}" \
  --env "KAFKA_SSL_CA_FILE=/run/secrets/kafka/ca.crt" \
  --env "KAFKA_DELIVERY_SERVICE_USERNAME=${KAFKA_DELIVERY_SERVICE_USERNAME:-delivery-service}" \
  --env "KAFKA_DELIVERY_SERVICE_PASSWORD=${KAFKA_DELIVERY_SERVICE_PASSWORD}" \
  --env "DATABASE_URL=${database_url}" \
  "$image"
