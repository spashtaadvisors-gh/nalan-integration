#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
project_dir="$(cd -- "${script_dir}/.." && pwd)"

OUTPUT_DIR="${project_dir}/certs" INSTALL_SYSTEM_TRUST=0 \
  bash "${script_dir}/generate-mtls-certs.sh"

docker rm --force \
  kafka-broker \
  kafka-ui \
  redis \
  delivery-service \
  outbox-service \
  matching-service \
  location-service \
  notification-service \
  websocket-gateway \
  mobile-auth-service >/dev/null 2>&1 || true

docker build \
  --tag redis:latest \
  --file "${project_dir}/Docker/redis.Dockerfile" \
  "$project_dir"

docker build \
  --tag kafka-broker:latest \
  --file "${project_dir}/Docker/kafka.Dockerfile" \
  "$project_dir"

docker build \
  --tag kafka-ui:latest \
  --file "${project_dir}/Docker/kafkaUI.Dockerfile" \
  "$project_dir"

docker build \
  --tag delivery-service:latest \
  --file "${project_dir}/Docker/delivery-service.Dockerfile" \
  "${project_dir}/delivery_service"

docker build \
  --tag outbox-service:latest \
  --file "${project_dir}/Docker/outbox-service.Dockerfile" \
  "${project_dir}/outbox_service"

docker build \
  --tag matching-service:latest \
  --file "${project_dir}/Docker/matching-service.Dockerfile" \
  "${project_dir}/matching_service"

docker build \
  --tag location-service:latest \
  --file "${project_dir}/Docker/location-service.Dockerfile" \
  "${project_dir}/location_service"

docker build \
  --tag notification-service:latest \
  --file "${project_dir}/Docker/notification-service.Dockerfile" \
  "${project_dir}/notification_service"

docker build \
  --tag websocket-gateway:latest \
  --file "${project_dir}/Docker/websocket-gateway.Dockerfile" \
  "${project_dir}/websocket_gateway"

docker build \
  --tag mobile-auth-service:latest \
  --file "${project_dir}/Docker/mobile-auth-service.Dockerfile" \
  "${project_dir}/mobile_auth_service"
