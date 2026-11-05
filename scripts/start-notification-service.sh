#!/usr/bin/env bash
set -euo pipefail

container_name=notification-service
image=notification-service:latest
network=routerunner-net
: "${KAFKA_NOTIFICATION_SERVICE_PASSWORD:?KAFKA_NOTIFICATION_SERVICE_PASSWORD is required}"

docker container rm --force "$container_name" >/dev/null 2>&1 || true
docker run --detach \
  --name "$container_name" \
  --network "$network" \
  --restart unless-stopped \
  --user "$(id -u):$(id -g)" \
  --env "REDIS_URL=${REDIS_URL:-redis://redis:6379/0}" \
  --env "REDIS_CONNECTION_PREFIX=${REDIS_CONNECTION_PREFIX:-routerunner:ws}" \
  --env "KAFKA_ENDPOINT=${KAFKA_ENDPOINT:-kafka:9092}" \
  --env "KAFKA_NOTIFICATION_SERVICE_USERNAME=${KAFKA_NOTIFICATION_SERVICE_USERNAME:-notification-service}" \
  --env "KAFKA_NOTIFICATION_SERVICE_PASSWORD=${KAFKA_NOTIFICATION_SERVICE_PASSWORD}" \
  --env "KAFKA_NOTIFICATION_CONSUMER_GROUP=${KAFKA_NOTIFICATION_CONSUMER_GROUP:-delivery-notifications}" \
  "$image"
