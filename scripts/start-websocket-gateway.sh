#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
project_dir="$(cd -- "${script_dir}/.." && pwd)"

container_name=websocket-gateway
image=websocket-gateway:latest
network=routerunner-net
database_host=${DATABASE_HOST:-host.docker.internal}
server_certificate_path=${WEBSOCKET_GATEWAY_TLS_CERTIFICATE_PATH:-/home/settiy/websocket-gateway.crt}
server_private_key_path=${WEBSOCKET_GATEWAY_TLS_PRIVATE_KEY_PATH:-/home/settiy/websocket-gateway.key}
notification_ca_path=${NOTIFICATION_SERVICE_CA_PATH:-/home/settiy/notification-service-ca.crt}

: "${DATABASE_URL:?DATABASE_URL is required}"

for secret_path in "$server_certificate_path" "$server_private_key_path" "$notification_ca_path"; do
  if [[ ! -f "$secret_path" ]]; then
    printf 'ERROR: Required file not found: %s\n' "$secret_path" >&2
    exit 1
  fi
done

service_uid=${WEBSOCKET_GATEWAY_UID:-$(stat -c '%u' "$server_private_key_path")}
service_gid=${WEBSOCKET_GATEWAY_GID:-$(stat -c '%g' "$server_private_key_path")}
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
  --network "$network" \
  --add-host "host.docker.internal:host-gateway" \
  --restart unless-stopped \
  --user "${service_uid}:${service_gid}" \
  --publish "${WEBSOCKET_GATEWAY_PORT:-8445}:8443" \
  --mount "type=bind,source=${server_certificate_path},target=/run/secrets/gateway/tls.crt,readonly" \
  --mount "type=bind,source=${server_private_key_path},target=/run/secrets/gateway/tls.key,readonly" \
  --mount "type=bind,source=${notification_ca_path},target=/run/secrets/gateway/notification-ca.crt,readonly" \
  --env "DATABASE_URL=${database_url}" \
  --env "REDIS_URL=${REDIS_URL:-redis://redis:6379/0}" \
  --env "LISTEN_ADDR=:8443" \
  --env "TLS_CERT_FILE=/run/secrets/gateway/tls.crt" \
  --env "TLS_KEY_FILE=/run/secrets/gateway/tls.key" \
  --env "NOTIFICATION_CLIENT_CA_FILE=/run/secrets/gateway/notification-ca.crt" \
  --env "NOTIFICATION_CLIENT_DNS_NAME=${NOTIFICATION_CLIENT_DNS_NAME:-notification-service}" \
  --env "GATEWAY_INSTANCE_URL=${GATEWAY_INSTANCE_URL:-https://websocket-gateway:8443}" \
  --env "REDIS_CONNECTION_PREFIX=${REDIS_CONNECTION_PREFIX:-routerunner:ws}" \
  --env "WEBSOCKET_ALLOWED_ORIGINS=${WEBSOCKET_ALLOWED_ORIGINS:-}" \
  "$image"
