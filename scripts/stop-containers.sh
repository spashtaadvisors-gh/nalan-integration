#!/usr/bin/env bash
main() {
  set -euo pipefail

  remove_container() {
    local name=$1
    local container_id

    container_id="$(docker container ls --all --quiet --filter "name=^/${name}$")"
    if [[ -n "$container_id" ]]; then
      docker container rm --force "$container_id"
      printf 'Removed container: %s\n' "$name"
    else
      printf 'Container not found: %s\n' "$name"
    fi
  }

  remove_container kafka-broker
  remove_container kafka-ui
  remove_container delivery-service
  remove_container websocket-gateway
  remove_container mobile-auth-service
  remove_container partner-service
  remove_container matching-service
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  main "$@"
else
  (main "$@")
  return $?
fi
