#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
project_dir="$(cd -- "${script_dir}/.." && pwd)"

docker rm --force \
  kafka-broker \
  kafka-ui \
  delivery-service \
  outbox-service \
  matching-service \
  admin-auth-service >/dev/null 2>&1 || true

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
  --tag admin-auth-service:latest \
  --file "${project_dir}/Docker/admin-auth-service.Dockerfile" \
  "${project_dir}/admin_auth_service"

