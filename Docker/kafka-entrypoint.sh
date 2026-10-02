#!/bin/sh
set -eu

: "${KAFKA_KEYSTORE_PASSWORD:?KAFKA_KEYSTORE_PASSWORD is required}"
: "${KAFKA_KEY_PASSWORD:?KAFKA_KEY_PASSWORD is required}"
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

config_file=/mnt/shared/config/server.properties
log_directory=/tmp/kraft-combined-logs
outbox_events_service_scram="SCRAM-SHA-512=[name=${KAFKA_OUTBOX_EVENTS_SERVICE_USERNAME},password=${KAFKA_OUTBOX_EVENTS_SERVICE_PASSWORD}]"
escape_sed_replacement() {
  printf '%s' "$1" | sed 's/[\\&|]/\\&/g'
}

keystore_password=$(escape_sed_replacement "$KAFKA_KEYSTORE_PASSWORD")
key_password=$(escape_sed_replacement "$KAFKA_KEY_PASSWORD")
broker_sasl_username=$(escape_sed_replacement "$KAFKA_BROKER_SASL_USERNAME")
broker_sasl_password=$(escape_sed_replacement "$KAFKA_BROKER_SASL_PASSWORD")
admin_sasl_username=$(escape_sed_replacement "$KAFKA_ADMIN_SASL_USERNAME")
ui_sasl_username=$(escape_sed_replacement "$KAFKA_UI_SASL_USERNAME")
ui_sasl_password=$(escape_sed_replacement "$KAFKA_UI_SASL_PASSWORD")
sed -i \
  -e "s|\${KAFKA_KEYSTORE_PASSWORD}|${keystore_password}|g" \
  -e "s|\${KAFKA_KEY_PASSWORD}|${key_password}|g" \
  -e "s|\${KAFKA_BROKER_SASL_USERNAME}|${broker_sasl_username}|g" \
  -e "s|\${KAFKA_BROKER_SASL_PASSWORD}|${broker_sasl_password}|g" \
  -e "s|\${KAFKA_ADMIN_SASL_USERNAME}|${admin_sasl_username}|g" \
  -e "s|\${KAFKA_UI_SASL_USERNAME}|${ui_sasl_username}|g" \
  -e "s|\${KAFKA_UI_SASL_PASSWORD}|${ui_sasl_password}|g" \
  "$config_file"

if [ ! -f "${log_directory}/meta.properties" ]; then
  partner_service_scram="SCRAM-SHA-512=[name=${KAFKA_PARTNER_SERVICE_USERNAME},password=${KAFKA_PARTNER_SERVICE_PASSWORD}]"
  delivery_service_scram="SCRAM-SHA-512=[name=${KAFKA_DELIVERY_SERVICE_USERNAME},password=${KAFKA_DELIVERY_SERVICE_PASSWORD}]"
  matching_service_scram="SCRAM-SHA-512=[name=${KAFKA_MATCHING_SERVICE_USERNAME},password=${KAFKA_MATCHING_SERVICE_PASSWORD}]"
  admin_scram="SCRAM-SHA-512=[name=${KAFKA_ADMIN_SASL_USERNAME},password=${KAFKA_ADMIN_SASL_PASSWORD}]"
  ui_scram="SCRAM-SHA-512=[name=${KAFKA_UI_SASL_USERNAME},password=${KAFKA_UI_SASL_PASSWORD}]"
  broker_scram="SCRAM-SHA-512=[name=${KAFKA_BROKER_SASL_USERNAME},password=${KAFKA_BROKER_SASL_PASSWORD}]"
  /opt/kafka/bin/kafka-storage.sh format \
    --standalone \
    --config "$config_file" \
    --cluster-id "$(/opt/kafka/bin/kafka-storage.sh random-uuid)" \
    --add-scram "$partner_service_scram" \
    --add-scram "$delivery_service_scram" \
    --add-scram "$outbox_events_service_scram" \
    --add-scram "$matching_service_scram" \
    --add-scram "SCRAM-SHA-512=[name=${KAFKA_LOCATION_SERVICE_USERNAME},password=${KAFKA_LOCATION_SERVICE_PASSWORD}]" \
    --add-scram "SCRAM-SHA-512=[name=${KAFKA_NOTIFICATION_SERVICE_USERNAME},password=${KAFKA_NOTIFICATION_SERVICE_PASSWORD}]" \
    --add-scram "$ui_scram" \
    --add-scram "$admin_scram" \
    --add-scram "$broker_scram"
fi

exec /opt/kafka/bin/kafka-server-start.sh "$config_file"
