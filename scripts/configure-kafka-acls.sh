#!/usr/bin/env bash
set -euo pipefail

main() {
container_name=${1:?Kafka container name is required}

: "${KAFKA_ADMIN_SASL_USERNAME:?KAFKA_ADMIN_SASL_USERNAME is required}"
: "${KAFKA_ADMIN_SASL_PASSWORD:?KAFKA_ADMIN_SASL_PASSWORD is required}"
: "${KAFKA_DELIVERY_SERVICE_USERNAME:?KAFKA_DELIVERY_SERVICE_USERNAME is required}"
: "${KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME:?KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME is required}"
: "${KAFKA_OUTBOX_EVENTS_SERVICE_PASSWORD:?KAFKA_OUTBOX_EVENTS_SERVICE_PASSWORD is required}"
: "${KAFKA_MATCHING_SERVICE_USERNAME:?KAFKA_MATCHING_SERVICE_USERNAME is required}"
: "${KAFKA_PARTNER_SERVICE_USERNAME:?KAFKA_PARTNER_SERVICE_USERNAME is required}"
: "${KAFKA_LOCATION_SERVICE_USERNAME:?KAFKA_LOCATION_SERVICE_USERNAME is required}"
: "${KAFKA_LOCATION_SERVICE_PASSWORD:?KAFKA_LOCATION_SERVICE_PASSWORD is required}"
: "${KAFKA_NOTIFICATION_SERVICE_USERNAME:?KAFKA_NOTIFICATION_SERVICE_USERNAME is required}"
: "${KAFKA_NOTIFICATION_SERVICE_PASSWORD:?KAFKA_NOTIFICATION_SERVICE_PASSWORD is required}"

admin_jaas_config="org.apache.kafka.common.security.scram.ScramLoginModule required username=\"${KAFKA_ADMIN_SASL_USERNAME}\" password=\"${KAFKA_ADMIN_SASL_PASSWORD}\";"
admin_client_properties="$(printf '%s\n' \
  'security.protocol=SASL_SSL' \
  'sasl.mechanism=SCRAM-SHA-512' \
  "sasl.jaas.config=${admin_jaas_config}" \
  'ssl.truststore.type=PEM' \
  'ssl.truststore.location=/etc/kafka/secrets/kafka-broker_pubk.crt' \
  'ssl.endpoint.identification.algorithm=')"
printf '%s' "$admin_client_properties" | docker exec --interactive "$container_name" \
  sh -c 'cat > /tmp/admin-client.properties'

for acl_attempt in $(seq 1 30); do
  if docker exec "$container_name" /opt/kafka/bin/kafka-configs.sh \
    --bootstrap-server kafka:9092 \
    --command-config /tmp/admin-client.properties \
    --alter \
    --add-config "SCRAM-SHA-512=[password=${KAFKA_OUTBOX_EVENTS_SERVICE_PASSWORD}]" \
    --entity-type users \
    --entity-name "$KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME" \
    && docker exec "$container_name" /opt/kafka/bin/kafka-acls.sh \
    --bootstrap-server kafka:9092 \
    --command-config /tmp/admin-client.properties \
    --add \
    --allow-principal "User:${KAFKA_DELIVERY_SERVICE_USERNAME}" \
    --operation READ \
    --operation DESCRIBE \
    --topic delivery.offer.created.v1 \
    && docker exec "$container_name" /opt/kafka/bin/kafka-acls.sh \
      --bootstrap-server kafka:9092 \
      --command-config /tmp/admin-client.properties \
      --add \
      --allow-principal "User:${KAFKA_DELIVERY_SERVICE_USERNAME}" \
      --operation READ \
      --operation DESCRIBE \
      --group "${KAFKA_DELIVERY_SERVICE_USERNAME}" \
    && docker exec "$container_name" /opt/kafka/bin/kafka-acls.sh \
      --bootstrap-server kafka:9092 \
      --command-config /tmp/admin-client.properties \
      --add \
      --allow-principal "User:${KAFKA_DELIVERY_SERVICE_USERNAME}" \
      --operation READ \
      --operation DESCRIBE \
      --topic delivery.requested.v1 \
    && docker exec "$container_name" /opt/kafka/bin/kafka-acls.sh \
      --bootstrap-server kafka:9092 \
      --command-config /tmp/admin-client.properties \
      --add \
      --allow-principal "User:${KAFKA_DELIVERY_SERVICE_USERNAME}" \
      --operation READ \
      --operation DESCRIBE \
      --group delivery-request-forwarder \
    && docker exec "$container_name" /opt/kafka/bin/kafka-acls.sh \
      --bootstrap-server kafka:9092 \
      --command-config /tmp/admin-client.properties \
      --add \
      --allow-principal "User:${KAFKA_DELIVERY_SERVICE_USERNAME}" \
      --operation WRITE \
      --operation DESCRIBE \
      --topic delivery. \
      --resource-pattern-type prefixed \
    && docker exec "$container_name" /opt/kafka/bin/kafka-acls.sh \
      --bootstrap-server kafka:9092 \
      --command-config /tmp/admin-client.properties \
      --add \
      --allow-principal "User:${KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME}" \
      --operation WRITE \
      --operation DESCRIBE \
      --topic delivery-events \
    && docker exec "$container_name" /opt/kafka/bin/kafka-acls.sh \
      --bootstrap-server kafka:9092 \
      --command-config /tmp/admin-client.properties \
      --add \
      --allow-principal "User:${KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME}" \
      --operation WRITE \
      --operation DESCRIBE \
      --topic delivery. \
      --resource-pattern-type prefixed \
    && docker exec "$container_name" /opt/kafka/bin/kafka-acls.sh \
      --bootstrap-server kafka:9092 \
      --command-config /tmp/admin-client.properties \
      --add --allow-principal "User:${KAFKA_MATCHING_SERVICE_USERNAME}" \
      --operation READ --operation DESCRIBE --topic delivery-events \
    && docker exec "$container_name" /opt/kafka/bin/kafka-acls.sh \
      --bootstrap-server kafka:9092 \
      --command-config /tmp/admin-client.properties \
      --add --allow-principal "User:${KAFKA_MATCHING_SERVICE_USERNAME}" \
      --operation READ --operation DESCRIBE --group delivery-matching \
    && docker exec "$container_name" /opt/kafka/bin/kafka-acls.sh \
      --bootstrap-server kafka:9092 \
      --command-config /tmp/admin-client.properties \
      --add --allow-principal "User:${KAFKA_MATCHING_SERVICE_USERNAME}" \
      --operation WRITE --operation DESCRIBE --topic delivery.offer.created.v1 \
    && docker exec "$container_name" /opt/kafka/bin/kafka-acls.sh \
      --bootstrap-server kafka:9092 \
      --command-config /tmp/admin-client.properties \
      --add --allow-principal "User:${KAFKA_MATCHING_SERVICE_USERNAME}" \
      --operation WRITE --operation DESCRIBE --topic delivery.partner_notifications.v1 \
    && docker exec "$container_name" /opt/kafka/bin/kafka-acls.sh \
      --bootstrap-server kafka:9092 \
      --command-config /tmp/admin-client.properties \
      --add --allow-principal "User:${KAFKA_PARTNER_SERVICE_USERNAME}" \
      --operation READ --operation DESCRIBE --topic partner.location.v1 \
    && docker exec "$container_name" /opt/kafka/bin/kafka-acls.sh \
      --bootstrap-server kafka:9092 \
      --command-config /tmp/admin-client.properties \
      --add --allow-principal "User:${KAFKA_PARTNER_SERVICE_USERNAME}" \
      --operation READ --operation DESCRIBE --group partner-service \
    && docker exec "$container_name" /opt/kafka/bin/kafka-configs.sh \
      --bootstrap-server kafka:9092 \
      --command-config /tmp/admin-client.properties \
      --alter \
      --add-config "SCRAM-SHA-512=[password=${KAFKA_LOCATION_SERVICE_PASSWORD}]" \
      --entity-type users \
      --entity-name "$KAFKA_LOCATION_SERVICE_USERNAME" \
    && docker exec "$container_name" /opt/kafka/bin/kafka-acls.sh \
      --bootstrap-server kafka:9092 \
      --command-config /tmp/admin-client.properties \
      --add --allow-principal "User:${KAFKA_LOCATION_SERVICE_USERNAME}" \
      --operation READ --operation DESCRIBE --topic partner-location \
    && docker exec "$container_name" /opt/kafka/bin/kafka-acls.sh \
      --bootstrap-server kafka:9092 \
      --command-config /tmp/admin-client.properties \
      --add --allow-principal "User:${KAFKA_LOCATION_SERVICE_USERNAME}" \
      --operation READ --operation DESCRIBE --group location-service \
    && docker exec "$container_name" /opt/kafka/bin/kafka-configs.sh \
      --bootstrap-server kafka:9092 \
      --command-config /tmp/admin-client.properties \
      --alter \
      --add-config "SCRAM-SHA-512=[password=${KAFKA_NOTIFICATION_SERVICE_PASSWORD}]" \
      --entity-type users \
      --entity-name "$KAFKA_NOTIFICATION_SERVICE_USERNAME" \
    && docker exec "$container_name" /opt/kafka/bin/kafka-acls.sh \
      --bootstrap-server kafka:9092 \
      --command-config /tmp/admin-client.properties \
      --add --allow-principal "User:${KAFKA_NOTIFICATION_SERVICE_USERNAME}" \
      --operation READ --operation DESCRIBE --topic delivery-events \
    && docker exec "$container_name" /opt/kafka/bin/kafka-acls.sh \
      --bootstrap-server kafka:9092 \
      --command-config /tmp/admin-client.properties \
      --add --allow-principal "User:${KAFKA_NOTIFICATION_SERVICE_USERNAME}" \
      --operation READ --operation DESCRIBE --group delivery-notifications; then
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
  (main "$@")
else
  (main "$@")
  return $?
fi
