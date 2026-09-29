#!/usr/bin/env bash

main() {
  local container_name=partner-service
  local image=partner-service:latest
  local network=routerunner-net
  local ca_certificate_path=${KAFKA_CA_CERTIFICATE_PATH:-/home/settiy/kafka-broker_pubk.crt}
  local database_host=${DATABASE_HOST:-host.docker.internal}
  local database_url
  local status
  local -a docker_run_args

  if [[ -z "${KAFKA_PARTNER_SERVICE_USERNAME:-}" ]]; then
    printf 'ERROR: KAFKA_PARTNER_SERVICE_USERNAME is required.\n' >&2
    return 1
  fi
  if [[ -z "${KAFKA_PARTNER_SERVICE_PASSWORD:-}" ]]; then
    printf 'ERROR: KAFKA_PARTNER_SERVICE_PASSWORD is required.\n' >&2
    return 1
  fi
  if [[ -z "${DATABASE_URL:-}" ]]; then
    printf 'ERROR: DATABASE_URL is required.\n' >&2
    return 1
  fi
  if [[ ! -f "$ca_certificate_path" ]]; then
    printf 'ERROR: Kafka CA certificate not found: %s\n' "$ca_certificate_path" >&2
    return 1
  fi

  database_url="${DATABASE_URL/@postgres:/@${database_host}:}"
  if ! docker rm --force "$container_name" >/dev/null 2>&1; then
    printf 'WARNING: No existing %s container was removed; continuing with startup.\n' "$container_name" >&2
  fi

  docker_run_args=(
    --detach
    --name "$container_name"
    --hostname partner-service
    --network "$network"
    --add-host "host.docker.internal:host-gateway"
    --restart unless-stopped
    --mount "type=bind,source=${ca_certificate_path},target=/run/secrets/kafka/ca.crt,readonly"
    --env "KAFKA_ENDPOINT=${KAFKA_ENDPOINT:-kafka:9092}"
    --env "KAFKA_CONSUMER_TOPIC=partner.location.v1"
    --env "KAFKA_CONSUMER_GROUP=partner-service"
    --env "KAFKA_SSL_CA_FILE=/run/secrets/kafka/ca.crt"
    --env "KAFKA_PARTNER_SERVICE_USERNAME=${KAFKA_PARTNER_SERVICE_USERNAME}"
    --env "KAFKA_PARTNER_SERVICE_PASSWORD=${KAFKA_PARTNER_SERVICE_PASSWORD}"
    --env "H3_RESOLUTION=${H3_RESOLUTION:-7}"
    --env "DATABASE_URL=${database_url}"
    "$image"
  )
  if docker run "${docker_run_args[@]}"; then
    return 0
  else
    status=$?
    printf 'ERROR: Failed to start %s container (docker exited with status %s).\n' "$container_name" "$status" >&2
    return "$status"
  fi
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  main "$@"
else
  if main "$@"; then
    return 0
  else
    return $?
  fi
fi
