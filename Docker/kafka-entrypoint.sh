#!/bin/sh
set -eu

: "${KAFKA_KEYSTORE_PASSWORD:?KAFKA_KEYSTORE_PASSWORD is required}"
: "${KAFKA_KEY_PASSWORD:?KAFKA_KEY_PASSWORD is required}"
: "${KAFKA_BROKER_SASL_USERNAME:?KAFKA_BROKER_SASL_USERNAME is required}"
: "${KAFKA_BROKER_SASL_PASSWORD:?KAFKA_BROKER_SASL_PASSWORD is required}"
: "${KAFKA_ADMIN_SASL_USERNAME:?KAFKA_ADMIN_SASL_USERNAME is required}"

config_file=/mnt/shared/config/server.properties
escape_sed_replacement() {
  printf '%s' "$1" | sed 's/[\\&|]/\\&/g'
}

keystore_password=$(escape_sed_replacement "$KAFKA_KEYSTORE_PASSWORD")
key_password=$(escape_sed_replacement "$KAFKA_KEY_PASSWORD")
broker_sasl_username=$(escape_sed_replacement "$KAFKA_BROKER_SASL_USERNAME")
broker_sasl_password=$(escape_sed_replacement "$KAFKA_BROKER_SASL_PASSWORD")
admin_sasl_username=$(escape_sed_replacement "$KAFKA_ADMIN_SASL_USERNAME")
sed -i \
  -e "s|\${KAFKA_KEYSTORE_PASSWORD}|${keystore_password}|g" \
  -e "s|\${KAFKA_KEY_PASSWORD}|${key_password}|g" \
  -e "s|\${KAFKA_BROKER_SASL_USERNAME}|${broker_sasl_username}|g" \
  -e "s|\${KAFKA_BROKER_SASL_PASSWORD}|${broker_sasl_password}|g" \
  -e "s|\${KAFKA_ADMIN_SASL_USERNAME}|${admin_sasl_username}|g" \
  "$config_file"

exec /opt/kafka/bin/kafka-server-start.sh "$config_file"
