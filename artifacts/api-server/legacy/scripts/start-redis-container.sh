#!/usr/bin/env bash
main() {
  set -euo pipefail

  container_name=redis
  image=redis:latest
  network=routerunner-net

  container_id="$(docker container ls --all --quiet --filter "name=^/${container_name}$")"
  if [[ -n "$container_id" ]]; then
    docker container rm --force "$container_id"
  fi

  docker run --detach \
    --name "$container_name" \
    --network "$network" \
    --restart unless-stopped \
    --volume routerunner-redis-data:/data \
    "$image"
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  main "$@"
else
  (main "$@")
  return $?
fi
