#!/usr/bin/env bash

main() {
  set -uo pipefail

  local script_dir project_dir python_bin kafka_bootstrap_server
  script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
  project_dir="$(cd -- "${script_dir}/.." && pwd)"

  if [[ -n "${PYTHON:-}" ]]; then
    python_bin=$PYTHON
  elif [[ -x "${project_dir}/.venv/bin/python" ]]; then
    python_bin="${project_dir}/.venv/bin/python"
  else
    python_bin=python3
  fi

  export KAFKA_SSL_CA_FILE=${KAFKA_SSL_CA_FILE:-"${project_dir}/certs/kafka-broker_pubk.crt"}
  kafka_bootstrap_server=${KAFKA_BOOTSTRAP_SERVERS:-localhost:9094}

  if [[ ! -f "$KAFKA_SSL_CA_FILE" ]]; then
    printf 'Kafka CA certificate not found: %s\n' "$KAFKA_SSL_CA_FILE" >&2
    return 1
  fi
  if ! "$python_bin" -c 'import aiokafka' >/dev/null 2>&1; then
    printf 'Python package aiokafka is unavailable to %s.\n' "$python_bin" >&2
    printf 'Create/activate .venv and install scripts/requirements.txt, or set PYTHON.\n' >&2
    return 1
  fi

  printf 'Starting Kafka broker and Kafka UI...\n'
  if ! "${script_dir}/start-kafka-container.sh"; then
    printf 'Kafka setup failed while starting the broker and UI.\n' >&2
    return 1
  fi

  printf 'Configuring Kafka service users and ACLs...\n'
  if ! "${script_dir}/configure-kafka-acls.sh" kafka-broker; then
    printf 'Kafka setup failed while configuring service users and ACLs.\n' >&2
    return 1
  fi

  printf 'Creating Kafka topics via %s...\n' "$kafka_bootstrap_server"
  if ! "$python_bin" "${script_dir}/create-kafka-topics.py" \
    --bootstrap-server "$kafka_bootstrap_server" \
    --ssl-cafile "$KAFKA_SSL_CA_FILE"; then
    printf 'Kafka setup failed while creating topics.\n' >&2
    return 1
  fi

  printf 'Kafka setup complete.\n'
}

(main "$@")
