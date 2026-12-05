#!/usr/bin/env bash
set -uo pipefail

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"

services=(
  mobile-auth-service
  delivery-service
  matching-service
  outbox-service
  notification-service
  location-service
  websocket-gateway
)

usage() {
  printf 'Usage: %s {start|stop}\n' "$0" >&2
}

if [[ "$#" -ne 1 ]]; then
  usage
  return 2
fi

case "$1" in
  start)
    "${script_dir}/start-redis-container.sh" || exit $?
    for service in "${services[@]}"; do
      printf 'Starting %s...\n' "$service"
      "${script_dir}/start-${service}.sh"
    done
    ;;
  stop)
    for ((index=${#services[@]} - 1; index >= 0; index--)); do
      service=${services[index]}
      running_container="$(docker container ls --filter "name=^/${service}$" --format '{{.Names}}')"
      if [[ -n "$running_container" ]]; then
        printf 'Removing %s...\n' "$service"
        docker container rm --force "$service"
      else
        existing_container="$(docker container ls --all --filter "name=^/${service}$" --format '{{.Names}}')"
        if [[ -n "$existing_container" ]]; then
          printf 'Removing stopped %s...\n' "$service"
          docker container rm "$service"
        else
          printf '%s container not found.\n' "$service"
        fi
      fi
    done
    ;;
  *)
    usage
    return 2
    ;;
esac
