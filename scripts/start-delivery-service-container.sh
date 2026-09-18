#!/usr/bin/env bash
set -euo pipefail

container_name=delivery-service
image=delivery-service:latest
network=routerunner-net
ca_certificate_path=${KAFKA_CA_CERTIFICATE_PATH:-/home/settiy/kafka-broker_pub.crt}

: "${KAFKA_SASL_PASSWORD:?KAFKA_SASL_PASSWORD is required}"
: "${DATABASE_URL:?DATABASE_URL is required}"

if [[ ! -f "$ca_certificate_path" ]]; then
  printf 'Kafka CA certificate not found: %s\n' "$ca_certificate_path" >&2
  exit 1
fi

exec docker run \
  --name "$container_name" \
  --hostname delivery-service \
  --network "$network" \
  --publish 8000:8000 \
  --mount "type=bind,source=${ca_certificate_path},target=/run/secrets/kafka/ca.crt,readonly" \
  --env "KAFKA_ENDPOINT=${KAFKA_ENDPOINT:-kafka:9092}" \
  --env "KAFKA_CONSUMER_TOPIC=${KAFKA_CONSUMER_TOPIC:-delivery.requested.v1}" \
  --env "KAFKA_CONSUMER_GROUP=${KAFKA_CONSUMER_GROUP:-delivery-service}" \
  --env "KAFKA_SSL_CA_FILE=/run/secrets/kafka/ca.crt" \
  --env "KAFKA_SASL_USERNAME=${KAFKA_SASL_USERNAME:-delivery-service}" \
  --env "KAFKA_SASL_PASSWORD=${KAFKA_SASL_PASSWORD}" \
  --env "DATABASE_URL=${DATABASE_URL}" \
  "$image"
