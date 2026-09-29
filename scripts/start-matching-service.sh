#!/usr/bin/env bash
set -euo pipefail

container_name=matching-service
image=matching-service:latest
network=routerunner-net
database_host=${DATABASE_HOST:-host.docker.internal}
kafka_ca_path=${KAFKA_CA_CERTIFICATE_PATH:-/home/settiy/kafka-broker_pubk.crt}
server_certificate_path=${MATCHING_TLS_CERTIFICATE_PATH:-/home/settiy/matching-service.crt}
server_private_key_path=${MATCHING_TLS_PRIVATE_KEY_PATH:-/home/settiy/matching-service.key}
gateway_ca_path=${GATEWAY_CLIENT_CA_PATH:-/home/settiy/websocket-gateway-ca.crt}

: "${DATABASE_URL:?DATABASE_URL is required}"
: "${KAFKA_MATCHING_SERVICE_PASSWORD:?KAFKA_MATCHING_SERVICE_PASSWORD is required}"

for secret_path in "$kafka_ca_path" "$server_certificate_path" "$server_private_key_path" "$gateway_ca_path"; do
  if [[ ! -f "$secret_path" ]]; then
    printf 'ERROR: Required file not found: %s\n' "$secret_path" >&2
    exit 1
  fi
done

service_uid=${MATCHING_SERVICE_UID:-$(stat -c '%u' "$server_private_key_path")}
service_gid=${MATCHING_SERVICE_GID:-$(stat -c '%g' "$server_private_key_path")}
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
  --hostname matching-service \
  --network "$network" \
  --add-host "host.docker.internal:host-gateway" \
  --restart unless-stopped \
  --user "${service_uid}:${service_gid}" \
  --publish "${MATCHING_SERVICE_PORT:-8444}:8443" \
  --mount "type=bind,source=${kafka_ca_path},target=/run/secrets/kafka/ca.crt,readonly" \
  --mount "type=bind,source=${server_certificate_path},target=/run/secrets/matching/tls.crt,readonly" \
  --mount "type=bind,source=${server_private_key_path},target=/run/secrets/matching/tls.key,readonly" \
  --mount "type=bind,source=${gateway_ca_path},target=/run/secrets/matching/gateway-ca.crt,readonly" \
  --env "DATABASE_URL=${database_url}" \
  --env "REDIS_URL=${REDIS_URL:-redis://redis:6379/0}" \
  --env "KAFKA_ENDPOINT=${KAFKA_ENDPOINT:-kafka:9092}" \
  --env "KAFKA_SSL_CA_FILE=/run/secrets/kafka/ca.crt" \
  --env "KAFKA_MATCHING_SERVICE_USERNAME=${KAFKA_MATCHING_SERVICE_USERNAME:-matching-service}" \
  --env "KAFKA_MATCHING_SERVICE_PASSWORD=${KAFKA_MATCHING_SERVICE_PASSWORD}" \
  --env "LISTEN_ADDR=:8443" \
  --env "TLS_CERT_FILE=/run/secrets/matching/tls.crt" \
  --env "TLS_KEY_FILE=/run/secrets/matching/tls.key" \
  --env "TLS_CLIENT_CA_FILE=/run/secrets/matching/gateway-ca.crt" \
  --env "GATEWAY_CLIENT_DNS_NAME=${GATEWAY_CLIENT_DNS_NAME:-websocket-gateway}" \
  --env "REDIS_PARTNER_GEO_KEY=${REDIS_PARTNER_GEO_KEY:-partner-locations}" \
  --env "REDIS_PARTNER_LOCATION_TIMESTAMPS_KEY=${REDIS_PARTNER_LOCATION_TIMESTAMPS_KEY:-partner-location-updated-at}" \
  --env "REDIS_AVAILABLE_PARTNERS_KEY=${REDIS_AVAILABLE_PARTNERS_KEY:-available-partners}" \
  --env "PARTNER_LOCATION_MAX_AGE=${PARTNER_LOCATION_MAX_AGE:-2m}" \
  --env "OFFER_TTL=${OFFER_TTL:-60s}" \
  "$image"
