#!/usr/bin/env bash
set -euo pipefail

main() {
  if [[ "$#" -ne 1 || -z "$1" ]]; then
    printf 'Usage: %s <Kafka container name>\n' "$0" >&2
    return 2
  fi
  local container_name=$1

  local required_variable
  for required_variable in \
    KAFKA_ADMIN_SASL_USERNAME \
    KAFKA_ADMIN_SASL_PASSWORD \
    KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME \
    KAFKA_OUTBOX_EVENTS_SERVICE_PASSWORD \
    KAFKA_MATCHING_SERVICE_USERNAME \
    KAFKA_MATCHING_SERVICE_PASSWORD \
    KAFKA_NOTIFICATION_SERVICE_USERNAME \
    KAFKA_NOTIFICATION_SERVICE_PASSWORD; do
    if [[ -z "${!required_variable:-}" ]]; then
      printf 'Cannot configure Kafka ACLs: %s is required.\n' "$required_variable" >&2
      return 1
    fi
  done

  local admin_jaas_config
  local admin_client_properties
  admin_jaas_config="org.apache.kafka.common.security.scram.ScramLoginModule required username=\"${KAFKA_ADMIN_SASL_USERNAME}\" password=\"${KAFKA_ADMIN_SASL_PASSWORD}\";"
  admin_client_properties="$(printf '%s\n' \
    'security.protocol=SASL_SSL' \
    'sasl.mechanism=SCRAM-SHA-512' \
    "sasl.jaas.config=${admin_jaas_config}" \
    'ssl.truststore.type=PEM' \
    'ssl.truststore.location=/etc/kafka/secrets/kafka-broker_pubk.crt' \
    'ssl.endpoint.identification.algorithm=')"
  if ! printf '%s' "$admin_client_properties" | docker exec --interactive "$container_name" \
    sh -c 'cat > /tmp/admin-client.properties'; then
    printf 'Unable to prepare Kafka admin client configuration in container "%s".\n' \
      "$container_name" >&2
    return 1
  fi

  kafka_configs() {
    docker exec "$container_name" /opt/kafka/bin/kafka-configs.sh \
      --bootstrap-server kafka:9092 \
      --command-config /tmp/admin-client.properties \
      "$@"
  }

  kafka_acls() {
    docker exec "$container_name" /opt/kafka/bin/kafka-acls.sh \
      --bootstrap-server kafka:9092 \
      --command-config /tmp/admin-client.properties \
      "$@"
  }

  configure_acls() {
    kafka_configs --alter \
      --add-config "SCRAM-SHA-512=[password=${KAFKA_OUTBOX_EVENTS_SERVICE_PASSWORD}]" \
      --entity-type users \
      --entity-name "$KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME" \
      && kafka_configs --alter \
        --add-config "SCRAM-SHA-512=[password=${KAFKA_MATCHING_SERVICE_PASSWORD}]" \
        --entity-type users \
        --entity-name "$KAFKA_MATCHING_SERVICE_USERNAME" \
      && kafka_configs --alter \
        --add-config "SCRAM-SHA-512=[password=${KAFKA_NOTIFICATION_SERVICE_PASSWORD}]" \
        --entity-type users \
        --entity-name "$KAFKA_NOTIFICATION_SERVICE_USERNAME" \
      && kafka_acls --add \
        --allow-principal "User:${KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME}" \
        --operation WRITE \
        --operation DESCRIBE \
        --topic delivery-events \
      && kafka_acls --add \
        --allow-principal "User:${KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME}" \
        --operation WRITE \
        --operation DESCRIBE \
        --topic partner.location.v1 \
      && kafka_acls --add \
        --allow-principal "User:${KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME}" \
        --operation WRITE \
        --operation DESCRIBE \
        --topic delivery. \
        --resource-pattern-type prefixed \
      && kafka_acls --add \
        --allow-principal "User:${KAFKA_MATCHING_SERVICE_USERNAME}" \
        --operation READ \
        --operation DESCRIBE \
        --topic delivery-events \
      && kafka_acls --add \
        --allow-principal "User:${KAFKA_MATCHING_SERVICE_USERNAME}" \
        --operation READ \
        --operation WRITE \
        --operation DESCRIBE \
        --topic delivery-matching-retry-state \
      && kafka_acls --add \
        --allow-principal "User:${KAFKA_MATCHING_SERVICE_USERNAME}" \
        --operation READ \
        --operation DESCRIBE \
        --topic partner.location.v1 \
      && kafka_acls --add \
        --allow-principal "User:${KAFKA_MATCHING_SERVICE_USERNAME}" \
        --operation READ \
        --operation DESCRIBE \
        --group delivery-matching \
      && kafka_acls --add \
        --allow-principal "User:${KAFKA_NOTIFICATION_SERVICE_USERNAME}" \
        --operation READ \
        --operation DESCRIBE \
        --topic delivery-events \
      && kafka_acls --add \
        --allow-principal "User:${KAFKA_NOTIFICATION_SERVICE_USERNAME}" \
        --operation READ \
        --operation DESCRIBE \
        --topic partner.location.v1 \
      && kafka_acls --add \
        --allow-principal "User:${KAFKA_NOTIFICATION_SERVICE_USERNAME}" \
        --operation READ \
        --operation DESCRIBE \
        --group delivery-notifications
  }

  local acl_attempt
  for acl_attempt in $(seq 1 30); do
    if configure_acls; then
      return 0
    fi

    if [[ "$acl_attempt" -eq 30 ]]; then
      printf 'Unable to configure Kafka ACLs after %s attempts\n' "$acl_attempt" >&2
      return 1
    fi
    sleep 2
  done
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  main "$@"
else
  (main "$@")
  return $?
fi
