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
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  main "$@"
else
  (main "$@")
  return $?
fi
