#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
project_dir="$(cd -- "${script_dir}/.." && pwd)"

container_name=websocket-gateway
image=websocket-gateway:latest
network=routerunner-net
database_host=${DATABASE_HOST:-host.docker.internal}
certs_dir=${CERTS_DIR:-${project_dir}/certs}
server_certificate_path=${WEBSOCKET_GATEWAY_TLS_CERTIFICATE_PATH:-${certs_dir}/websocket-gateway.crt}
server_private_key_path=${WEBSOCKET_GATEWAY_TLS_PRIVATE_KEY_PATH:-${certs_dir}/websocket-gateway.key}
auth_off_local_mode=${AUTH_OFF_LOCAL_MODE:-false}
app_env=${APP_ENV:-development}

: "${DATABASE_URL:?DATABASE_URL is required}"
if [[ "$auth_off_local_mode" == "true" ]]; then
  if [[ "$app_env" != "development" ]]; then
    printf 'ERROR: AUTH_OFF_LOCAL_MODE requires APP_ENV=development\n' >&2
    exit 1
  fi
  : "${LOCAL_TEST_USER_ID:?LOCAL_TEST_USER_ID is required unless AUTH_OFF_LOCAL_MODE=false}"
elif [[ "$auth_off_local_mode" == "false" ]]; then
  : "${GATEWAY_DELIVERY_TOKEN:?GATEWAY_DELIVERY_TOKEN is required unless AUTH_OFF_LOCAL_MODE=true}"
  : "${NOTIFICATION_SERVICE_TOKEN:?NOTIFICATION_SERVICE_TOKEN is required unless AUTH_OFF_LOCAL_MODE=true}"
else
  printf 'ERROR: AUTH_OFF_LOCAL_MODE must be true or false\n' >&2
  exit 1
fi

for cert_path in "$server_certificate_path" "$server_private_key_path"; do
  if [[ ! -f "$cert_path" ]]; then
    printf 'ERROR: Gateway HTTPS file not found: %s\nRun scripts/generate-gateway-tls-cert.sh first.\n' "$cert_path" >&2
    exit 1
  fi
done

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
  --hostname websocket-gateway \
  --user "$(id -u):$(id -g)" \
  --network "$network" \
  --add-host "host.docker.internal:host-gateway" \
  --restart unless-stopped \
  --publish "127.0.0.1:${WEBSOCKET_GATEWAY_PORT:-8445}:8443" \
  --mount "type=bind,source=${server_certificate_path},target=/run/secrets/tls-cert,readonly" \
  --mount "type=bind,source=${server_private_key_path},target=/run/secrets/tls-key,readonly" \
  --env "DATABASE_URL=${database_url}" \
  --env "APP_ENV=${app_env}" \
  --env "REDIS_URL=${REDIS_URL:-redis://redis:6379/0}" \
  --env "LISTEN_ADDR=:8443" \
  --env "TLS_CERT_FILE=/run/secrets/tls-cert" \
  --env "TLS_KEY_FILE=/run/secrets/tls-key" \
  --env "NOTIFICATION_CLIENT_DNS_NAME=${NOTIFICATION_CLIENT_DNS_NAME:-notification-service}" \
  --env "INTERNAL_MTLS_ENABLED=false" \
  --env "AUTH_OFF_LOCAL_MODE=${auth_off_local_mode}" \
  --env "LOCAL_TEST_USER_ID=${LOCAL_TEST_USER_ID:-}" \
  --env "NOTIFICATION_SERVICE_TOKEN=${NOTIFICATION_SERVICE_TOKEN:-}" \
  --env "GATEWAY_DELIVERY_TOKEN=${GATEWAY_DELIVERY_TOKEN:-}" \
  --env "DELIVERY_SERVICE_URL=${DELIVERY_SERVICE_URL:-http://delivery-service:8080}" \
  --env "MOBILE_AUTH_SERVICE_URL=${MOBILE_AUTH_SERVICE_URL:-http://mobile-auth-service:8080}" \
  --env "LOCATION_SERVICE_URL=${LOCATION_SERVICE_URL:-http://location-service:8081}" \
  --env "GATEWAY_INSTANCE_URL=${GATEWAY_INSTANCE_URL:-https://websocket-gateway:8443}" \
  --env "REDIS_CONNECTION_PREFIX=${REDIS_CONNECTION_PREFIX:-routerunner:ws}" \
  --env "WEBSOCKET_ALLOWED_ORIGINS=${WEBSOCKET_ALLOWED_ORIGINS:-}" \
  "$image"
