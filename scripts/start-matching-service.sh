#!/usr/bin/env bash
set -euo pipefail

container_name=matching-service
image=matching-service:latest
network=routerunner-net
database_host=${DATABASE_HOST:-host.docker.internal}
server_certificate_path=${MATCHING_TLS_CERTIFICATE_PATH:-/home/settiy/routerunner/certs/matching-service.crt}
server_private_key_path=${MATCHING_TLS_PRIVATE_KEY_PATH:-/home/settiy/routerunner/certs/matching-service.key}
kafka_ca_file=${KAFKA_SSL_CA_FILE:-/home/settiy/routerunner/certs/kafka-broker_pubk.crt}

: "${DATABASE_URL:?DATABASE_URL is required}"
: "${KAFKA_MATCHING_SERVICE_PASSWORD:?KAFKA_MATCHING_SERVICE_PASSWORD is required}"

for secret_path in "$server_certificate_path" "$server_private_key_path" "$kafka_ca_file"; do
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
  --hostname matching-service \
  --user "$(id -u):$(id -g)" \
  --network "$network" \
  --add-host "host.docker.internal:host-gateway" \
  --restart unless-stopped \
  --publish "${MATCHING_SERVICE_PORT:-8444}:8443" \
  --mount "type=bind,source=${server_certificate_path},target=/run/secrets/tls-cert,readonly" \
  --mount "type=bind,source=${server_private_key_path},target=/run/secrets/tls-key,readonly" \
  --mount "type=bind,source=${kafka_ca_file},target=/run/secrets/kafka/kafka-broker_pubk.crt,readonly" \
  --env "DATABASE_URL=${database_url}" \
  --env "KAFKA_ENDPOINT=${KAFKA_ENDPOINT:-kafka:9092}" \
  --env "KAFKA_SSL_CA_FILE=/run/secrets/kafka/kafka-broker_pubk.crt" \
  --env "KAFKA_MATCHING_SERVICE_USERNAME=${KAFKA_MATCHING_SERVICE_USERNAME:-matching-service}" \
  --env "KAFKA_MATCHING_SERVICE_PASSWORD=${KAFKA_MATCHING_SERVICE_PASSWORD}" \
  --env "APP_ENV=${APP_ENV:-development}" \
  --env "ADMIN_URL=${ADMIN_URL:-http://localhost:8446/admin}" \
  --env "SMTP_HOST=${SMTP_HOST:-}" \
  --env "SMTP_PORT=${SMTP_PORT:-587}" \
  --env "SMTP_USERNAME=${SMTP_USERNAME:-}" \
  --env "SMTP_PASSWORD=${SMTP_PASSWORD:-}" \
  --env "SMTP_FROM=${SMTP_FROM:-no-reply@routerunner.local}" \
  --env "LISTEN_ADDR=:8443" \
  "$image"
