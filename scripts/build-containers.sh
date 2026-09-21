#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
project_dir="$(cd -- "${script_dir}/.." && pwd)"

docker rm --force \
  kafka-broker \
  kafka-ui \
  delivery-service \
  matching-service >/dev/null 2>&1 || true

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
  --file "${project_dir}/delivery_service/Dockerfile" \
  "${project_dir}/delivery_service"

docker build \
  --tag matching-service:latest \
  --file "${project_dir}/matching_service/Dockerfile" \
  "${project_dir}/matching_service"
