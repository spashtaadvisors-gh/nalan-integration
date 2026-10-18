#!/usr/bin/env bash
set -euo pipefail

container_name=notification-service
image=notification-service:latest
network=routerunner-net
kafka_ca_path=${KAFKA_CA_CERTIFICATE_PATH:-/home/settiy/kafka-broker_pubk.crt}
notification_cert_path=${NOTIFICATION_TLS_CERTIFICATE_PATH:-/home/settiy/notification-service.crt}
notification_key_path=${NOTIFICATION_TLS_PRIVATE_KEY_PATH:-/home/settiy/notification-service.key}
gateway_ca_path=${GATEWAY_CLIENT_CA_PATH:-/home/settiy/websocket-gateway-ca.crt}
: "${KAFKA_NOTIFICATION_SERVICE_PASSWORD:?KAFKA_NOTIFICATION_SERVICE_PASSWORD is required}"

for secret_path in "$kafka_ca_path" "$notification_cert_path" "$notification_key_path" "$gateway_ca_path"; do
  if [[ ! -f "$secret_path" ]]; then
    printf 'ERROR: Required file not found: %s\n' "$secret_path" >&2
    exit 1
  fi
done

docker container rm --force "$container_name" >/dev/null 2>&1 || true
docker run --detach \
  --name "$container_name" \
  --network "$network" \
  --restart unless-stopped \
  --user "$(id -u):$(id -g)" \
  --mount "type=bind,source=${kafka_ca_path},target=/run/secrets/kafka-cert,readonly" \
  --mount "type=bind,source=${notification_cert_path},target=/run/secrets/tls-cert,readonly" \
  --mount "type=bind,source=${notification_key_path},target=/run/secrets/tls-key,readonly" \
  --mount "type=bind,source=${gateway_ca_path},target=/run/secrets/gateway-cert,readonly" \
  --env "REDIS_URL=${REDIS_URL:-redis://redis:6379/0}" \
  --env "REDIS_CONNECTION_PREFIX=${REDIS_CONNECTION_PREFIX:-routerunner:ws}" \
  --env "KAFKA_ENDPOINT=${KAFKA_ENDPOINT:-kafka:9092}" \
  --env "KAFKA_NOTIFICATION_SERVICE_USERNAME=${KAFKA_NOTIFICATION_SERVICE_USERNAME:-notification-service}" \
  --env "KAFKA_NOTIFICATION_SERVICE_PASSWORD=${KAFKA_NOTIFICATION_SERVICE_PASSWORD}" \
  --env "KAFKA_NOTIFICATION_CONSUMER_GROUP=${KAFKA_NOTIFICATION_CONSUMER_GROUP:-delivery-notifications}" \
  --env "GATEWAY_TLS_SERVER_NAME=${GATEWAY_TLS_SERVER_NAME:-websocket-gateway}" \
  "$image"
