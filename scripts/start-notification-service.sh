#!/usr/bin/env bash
set -euo pipefail

container_name=notification-service
image=notification-service:latest
network=routerunner-net
kafka_ca_file=${KAFKA_SSL_CA_FILE:-/home/settiy/routerunner/certs/kafka-broker_pubk.crt}
: "${KAFKA_NOTIFICATION_SERVICE_PASSWORD:?KAFKA_NOTIFICATION_SERVICE_PASSWORD is required}"

if [[ ! -f "$kafka_ca_file" ]]; then
  printf 'ERROR: Kafka CA certificate not found: %s\n' "$kafka_ca_file" >&2
  exit 1
fi

docker container rm --force "$container_name" >/dev/null 2>&1 || true
docker run --detach \
  --name "$container_name" \
  --network "$network" \
  --restart unless-stopped \
  --user "$(id -u):$(id -g)" \
  --mount "type=bind,source=${kafka_ca_file},target=/run/secrets/kafka/kafka-broker_pubk.crt,readonly" \
  --env "REDIS_URL=${REDIS_URL:-redis://redis:6379/0}" \
  --env "REDIS_CONNECTION_PREFIX=${REDIS_CONNECTION_PREFIX:-routerunner:ws}" \
  --env "KAFKA_ENDPOINT=${KAFKA_ENDPOINT:-kafka:9092}" \
  --env "KAFKA_SSL_CA_FILE=/run/secrets/kafka/kafka-broker_pubk.crt" \
  --env "KAFKA_NOTIFICATION_SERVICE_USERNAME=${KAFKA_NOTIFICATION_SERVICE_USERNAME:-notification-service}" \
  --env "KAFKA_NOTIFICATION_SERVICE_PASSWORD=${KAFKA_NOTIFICATION_SERVICE_PASSWORD}" \
  --env "KAFKA_NOTIFICATION_CONSUMER_GROUP=${KAFKA_NOTIFICATION_CONSUMER_GROUP:-delivery-notifications}" \
  "$image"
