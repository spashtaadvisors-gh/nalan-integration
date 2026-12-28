#!/usr/bin/env bash
set -euo pipefail

container_name=admin-auth-service
image=admin-auth-service:latest
network=routerunner-net
database_host=${DATABASE_HOST:-host.docker.internal}
client_certificate_path=${ADMIN_AUTH_CLIENT_CERTIFICATE_PATH:-/home/settiy/routerunner/certs/admin-auth-client.crt}
client_private_key_path=${ADMIN_AUTH_CLIENT_PRIVATE_KEY_PATH:-/home/settiy/routerunner/certs/admin-auth-client.key}
delivery_server_ca_path=${DELIVERY_SERVER_CA_PATH:-/home/settiy/routerunner/certs/delivery-service.crt}

: "${DATABASE_URL:?DATABASE_URL is required}"
for secret_path in "$client_certificate_path" "$client_private_key_path" "$delivery_server_ca_path"; do
  if [[ ! -f "$secret_path" ]]; then
    printf 'ERROR: Required file not found: %s\n' "$secret_path" >&2
    exit 1
  fi
done

database_url="$DATABASE_URL"
case "$database_url" in
  postgresql+asyncpg://*) database_url="postgres://${database_url#postgresql+asyncpg://}" ;;
esac
database_url="${database_url/@postgres:/@${database_host}:}"

docker container rm --force "$container_name" >/dev/null 2>&1 || true
docker run --detach \
  --name "$container_name" \
  --hostname admin-auth-service \
  --user "$(id -u):$(id -g)" \
  --network "$network" \
  --add-host "host.docker.internal:host-gateway" \
  --restart unless-stopped \
  --publish "${ADMIN_AUTH_SERVICE_PORT:-8446}:8446" \
  --mount "type=bind,source=${client_certificate_path},target=/run/secrets/admin-client.crt,readonly" \
  --mount "type=bind,source=${client_private_key_path},target=/run/secrets/admin-client.key,readonly" \
  --mount "type=bind,source=${delivery_server_ca_path},target=/run/secrets/delivery-server-ca.crt,readonly" \
  --env "DATABASE_URL=${database_url}" \
  --env "LISTEN_ADDR=:8446" \
  --env "DELIVERY_SERVICE_URL=${DELIVERY_SERVICE_URL:-https://delivery-service:8443}" \
  --env "APP_ENV=${APP_ENV:-development}" \
  --env "SMTP_HOST=${SMTP_HOST:-}" \
  --env "SMTP_PORT=${SMTP_PORT:-587}" \
  --env "SMTP_USERNAME=${SMTP_USERNAME:-}" \
  --env "SMTP_PASSWORD=${SMTP_PASSWORD:-}" \
  --env "SMTP_FROM=${SMTP_FROM:-no-reply@routerunner.local}" \
  "$image"
