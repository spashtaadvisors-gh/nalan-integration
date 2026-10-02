#!/usr/bin/env bash
main() {
  set -euo pipefail

  keystore_path=/home/settiy/broker.keystore.jks
  certificate_path=/home/settiy/kafka-broker_pubk.crt
  container_name=kafka-broker
  image=kafka-broker:latest
  ui_container_name=kafka-ui
  ui_image=kafka-ui:latest
  network=routerunner-net
  script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"

  : "${KAFKA_KEYSTORE_PASSWORD:?KAFKA_KEYSTORE_PASSWORD is required}"
  : "${KAFKA_BROKER_SASL_USERNAME:?KAFKA_BROKER_SASL_USERNAME is required}"
  : "${KAFKA_BROKER_SASL_PASSWORD:?KAFKA_BROKER_SASL_PASSWORD is required}"
  : "${KAFKA_ADMIN_SASL_USERNAME:?KAFKA_ADMIN_SASL_USERNAME is required}"
  : "${KAFKA_ADMIN_SASL_PASSWORD:?KAFKA_ADMIN_SASL_PASSWORD is required}"
  : "${KAFKA_UI_SASL_USERNAME:?KAFKA_UI_SASL_USERNAME is required}"
  : "${KAFKA_UI_SASL_PASSWORD:?KAFKA_UI_SASL_PASSWORD is required}"
  : "${KAFKA_DELIVERY_SERVICE_USERNAME:?KAFKA_DELIVERY_SERVICE_USERNAME is required}"
  : "${KAFKA_DELIVERY_SERVICE_PASSWORD:?KAFKA_DELIVERY_SERVICE_PASSWORD is required}"
  : "${KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME:?KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME is required}"
  : "${KAFKA_OUTBOX_EVENTS_SERVICE_PASSWORD:?KAFKA_OUTBOX_EVENTS_SERVICE_PASSWORD is required}"
  : "${KAFKA_MATCHING_SERVICE_USERNAME:?KAFKA_MATCHING_SERVICE_USERNAME is required}"
  : "${KAFKA_MATCHING_SERVICE_PASSWORD:?KAFKA_MATCHING_SERVICE_PASSWORD is required}"
  : "${KAFKA_PARTNER_SERVICE_USERNAME:?KAFKA_PARTNER_SERVICE_USERNAME is required}"
  : "${KAFKA_PARTNER_SERVICE_PASSWORD:?KAFKA_PARTNER_SERVICE_PASSWORD is required}"
  : "${KAFKA_LOCATION_SERVICE_USERNAME:?KAFKA_LOCATION_SERVICE_USERNAME is required}"
  : "${KAFKA_LOCATION_SERVICE_PASSWORD:?KAFKA_LOCATION_SERVICE_PASSWORD is required}"
  : "${KAFKA_NOTIFICATION_SERVICE_USERNAME:?KAFKA_NOTIFICATION_SERVICE_USERNAME is required}"
  : "${KAFKA_NOTIFICATION_SERVICE_PASSWORD:?KAFKA_NOTIFICATION_SERVICE_PASSWORD is required}"

  if [[ ! -f "$keystore_path" ]]; then
    printf 'Keystore not found: %s\n' "$keystore_path" >&2
    return 1
  fi
  if [[ ! -f "$certificate_path" ]]; then
    printf 'Certificate not found: %s\n' "$certificate_path" >&2
    return 1
  fi

  remove_container() {
    local name=$1
    local container_id

    container_id="$(docker container ls --all --quiet --filter "name=^/${name}$")"
    if [[ -n "$container_id" ]]; then
      docker container rm --force "$container_id"
    fi
  }

  remove_container "$container_name"
  remove_container "$ui_container_name"

  docker run --detach \
    --name "$container_name" \
    --hostname kafka \
    --network "$network" \
    --publish 9092:9092 \
    --publish 9094:9094 \
    --publish 9093:9093 \
    --mount "type=bind,source=${keystore_path},target=/etc/kafka/secrets/broker.keystore.jks,readonly" \
    --mount "type=bind,source=${certificate_path},target=/etc/kafka/secrets/kafka-broker_pubk.crt,readonly" \
    --env "KAFKA_KEYSTORE_PASSWORD=${KAFKA_KEYSTORE_PASSWORD}" \
    --env "KAFKA_KEY_PASSWORD=${KAFKA_KEYSTORE_PASSWORD}" \
    --env "KAFKA_BROKER_SASL_USERNAME=${KAFKA_BROKER_SASL_USERNAME}" \
    --env "KAFKA_BROKER_SASL_PASSWORD=${KAFKA_BROKER_SASL_PASSWORD}" \
    --env "KAFKA_ADMIN_SASL_USERNAME=${KAFKA_ADMIN_SASL_USERNAME}" \
    --env "KAFKA_ADMIN_SASL_PASSWORD=${KAFKA_ADMIN_SASL_PASSWORD}" \
    --env "KAFKA_UI_SASL_USERNAME=${KAFKA_UI_SASL_USERNAME}" \
    --env "KAFKA_UI_SASL_PASSWORD=${KAFKA_UI_SASL_PASSWORD}" \
    --env "KAFKA_DELIVERY_SERVICE_USERNAME=${KAFKA_DELIVERY_SERVICE_USERNAME}" \
    --env "KAFKA_DELIVERY_SERVICE_PASSWORD=${KAFKA_DELIVERY_SERVICE_PASSWORD}" \
    --env "KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME=${KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME}" \
    --env "KAFKA_OUTBOX_EVENTS_SERVICE_PASSWORD=${KAFKA_OUTBOX_EVENTS_SERVICE_PASSWORD}" \
    --env "KAFKA_MATCHING_SERVICE_USERNAME=${KAFKA_MATCHING_SERVICE_USERNAME}" \
    --env "KAFKA_MATCHING_SERVICE_PASSWORD=${KAFKA_MATCHING_SERVICE_PASSWORD}" \
    --env "KAFKA_PARTNER_SERVICE_USERNAME=${KAFKA_PARTNER_SERVICE_USERNAME}" \
    --env "KAFKA_PARTNER_SERVICE_PASSWORD=${KAFKA_PARTNER_SERVICE_PASSWORD}" \
    --env "KAFKA_LOCATION_SERVICE_USERNAME=${KAFKA_LOCATION_SERVICE_USERNAME}" \
    --env "KAFKA_LOCATION_SERVICE_PASSWORD=${KAFKA_LOCATION_SERVICE_PASSWORD}" \
    --env "KAFKA_NOTIFICATION_SERVICE_USERNAME=${KAFKA_NOTIFICATION_SERVICE_USERNAME}" \
    --env "KAFKA_NOTIFICATION_SERVICE_PASSWORD=${KAFKA_NOTIFICATION_SERVICE_PASSWORD}" \
    "$image"
  
  docker run --detach \
    --name "$ui_container_name" \
    --hostname kafka-ui \
    --network "$network" \
    --publish 8080:8080 \
    --mount "type=bind,source=${certificate_path},target=/run/secrets/kafka/kafka-broker_pubk.crt,readonly" \
    --env "KAFKA_UI_SASL_USERNAME=${KAFKA_UI_SASL_USERNAME}" \
    --env "KAFKA_UI_SASL_PASSWORD=${KAFKA_UI_SASL_PASSWORD}" \
    --env "KAFKA_CLUSTERS_0_PROPERTIES_SASL_JAAS_CONFIG=org.apache.kafka.common.security.scram.ScramLoginModule required username=\"${KAFKA_UI_SASL_USERNAME}\" password=\"${KAFKA_UI_SASL_PASSWORD}\";" \
    --env "KAFKA_CLUSTERS_0_PROPERTIES_SSL_TRUSTSTORE_TYPE=PEM" \
    "$ui_image"
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  main "$@"
else
  (main "$@")
  return $?
fi
