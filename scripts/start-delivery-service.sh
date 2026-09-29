#!/usr/bin/env bash
set -euo pipefail

container_name=delivery-service
image=delivery-service:latest
network=routerunner-net
database_host=${DATABASE_HOST:-host.docker.internal}
certificate_path=${DELIVERY_TLS_CERTIFICATE_PATH:-/home/settiy/delivery-service.crt}
private_key_path=${DELIVERY_TLS_PRIVATE_KEY_PATH:-/home/settiy/delivery-service.key}
gateway_ca_path=${GATEWAY_CLIENT_CA_PATH:-/home/settiy/websocket-gateway-ca.crt}

: "${DATABASE_URL:?DATABASE_URL is required}"

for secret_path in "$certificate_path" "$private_key_path" "$gateway_ca_path"; do
  if [[ ! -f "$secret_path" ]]; then
    printf 'ERROR: Required TLS file not found: %s\n' "$secret_path" >&2
    exit 1
  fi
done

service_uid=${DELIVERY_SERVICE_UID:-$(stat -c '%u' "$private_key_path")}
service_gid=${DELIVERY_SERVICE_GID:-$(stat -c '%g' "$private_key_path")}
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
  --network "$network" \
  --add-host "host.docker.internal:host-gateway" \
  --restart unless-stopped \
  --user "${service_uid}:${service_gid}" \
  --publish "${DELIVERY_SERVICE_PORT:-8443}:8443" \
  --mount "type=bind,source=${certificate_path},target=/run/secrets/delivery/tls.crt,readonly" \
  --mount "type=bind,source=${private_key_path},target=/run/secrets/delivery/tls.key,readonly" \
  --mount "type=bind,source=${gateway_ca_path},target=/run/secrets/delivery/gateway-ca.crt,readonly" \
  --env "DATABASE_URL=${database_url}" \
  --env "LISTEN_ADDR=:8443" \
  --env "TLS_CERT_FILE=/run/secrets/delivery/tls.crt" \
  --env "TLS_KEY_FILE=/run/secrets/delivery/tls.key" \
  --env "TLS_CLIENT_CA_FILE=/run/secrets/delivery/gateway-ca.crt" \
  --env "GATEWAY_CLIENT_DNS_NAME=${GATEWAY_CLIENT_DNS_NAME:-websocket-gateway}" \
  "$image"
