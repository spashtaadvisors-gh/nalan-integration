#!/usr/bin/env bash
set -euo pipefail

container_name=notification-service
image=notification-service:latest
network=routerunner-net
kafka_ca_path=${KAFKA_CA_CERTIFICATE_PATH:-/home/settiy/kafka-broker_pubk.crt}
project_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
gateway_ca_path=${GATEWAY_TLS_CA_CERTIFICATE_PATH:-${project_dir}/certs/ca.crt}
auth_off_local_mode=${AUTH_OFF_LOCAL_MODE:-false}
app_env=${APP_ENV:-development}
: "${KAFKA_NOTIFICATION_SERVICE_PASSWORD:?KAFKA_NOTIFICATION_SERVICE_PASSWORD is required}"
if [[ "$auth_off_local_mode" == "false" ]]; then
  : "${NOTIFICATION_SERVICE_TOKEN:?NOTIFICATION_SERVICE_TOKEN is required unless AUTH_OFF_LOCAL_MODE=true}"
elif [[ "$auth_off_local_mode" != "true" || "$app_env" != "development" ]]; then
  printf 'ERROR: AUTH_OFF_LOCAL_MODE requires APP_ENV=development\n' >&2
  exit 1
fi

for secret_path in "$kafka_ca_path" "$gateway_ca_path"; do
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
  --mount "type=bind,source=${gateway_ca_path},target=/run/secrets/gateway-cert,readonly" \
  --env "REDIS_URL=${REDIS_URL:-redis://redis:6379/0}" \
  --env "APP_ENV=${app_env}" \
  --env "REDIS_CONNECTION_PREFIX=${REDIS_CONNECTION_PREFIX:-routerunner:ws}" \
  --env "KAFKA_ENDPOINT=${KAFKA_ENDPOINT:-kafka:9092}" \
  --env "KAFKA_NOTIFICATION_SERVICE_USERNAME=${KAFKA_NOTIFICATION_SERVICE_USERNAME:-notification-service}" \
  --env "KAFKA_NOTIFICATION_SERVICE_PASSWORD=${KAFKA_NOTIFICATION_SERVICE_PASSWORD}" \
  --env "KAFKA_NOTIFICATION_CONSUMER_GROUP=${KAFKA_NOTIFICATION_CONSUMER_GROUP:-delivery-notifications}" \
  --env "INTERNAL_MTLS_ENABLED=false" \
  --env "AUTH_OFF_LOCAL_MODE=${auth_off_local_mode}" \
  --env "NOTIFICATION_SERVICE_TOKEN=${NOTIFICATION_SERVICE_TOKEN:-}" \
  --env "GATEWAY_TLS_CA_FILE=/run/secrets/gateway-cert" \
  --env "GATEWAY_TLS_SERVER_NAME=${GATEWAY_TLS_SERVER_NAME:-websocket-gateway}" \
  "$image"
