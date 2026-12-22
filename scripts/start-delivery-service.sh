#!/usr/bin/env bash
set -euo pipefail

container_name=delivery-service
image=delivery-service:latest
network=routerunner-net
database_host=${DATABASE_HOST:-host.docker.internal}
certificate_path=${DELIVERY_TLS_CERTIFICATE_PATH:-/home/settiy/routerunner/certs/delivery-service.crt}
private_key_path=${DELIVERY_TLS_PRIVATE_KEY_PATH:-/home/settiy/routerunner/certs/delivery-service.key}
client_ca_path=${DELIVERY_CLIENT_CA_PATH:-/home/settiy/routerunner/certs/delivery-client-ca.crt}

: "${DATABASE_URL:?DATABASE_URL is required}"

for secret_path in "$certificate_path" "$private_key_path" "$client_ca_path"; do
  if [[ ! -f "$secret_path" ]]; then
    printf 'ERROR: Required file not found: %s\n' "$secret_path" >&2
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
  --hostname delivery-service \
  --user "$(id -u):$(id -g)" \
  --network "$network" \
  --add-host "host.docker.internal:host-gateway" \
  --restart unless-stopped \
  --publish "${DELIVERY_SERVICE_PORT:-8443}:8443" \
  --mount "type=bind,source=${certificate_path},target=/run/secrets/tls-cert,readonly" \
  --mount "type=bind,source=${private_key_path},target=/run/secrets/tls-key,readonly" \
  --mount "type=bind,source=${client_ca_path},target=/run/secrets/client-ca,readonly" \
  --env "DATABASE_URL=${database_url}" \
  --env "LISTEN_ADDR=:8443" \
  "$image"
