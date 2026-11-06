#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

# Install JavaScript workspace dependencies when the project has a lockfile.
if [[ -f pnpm-lock.yaml ]]; then
  if command -v pnpm >/dev/null 2>&1; then
    pnpm install --frozen-lockfile
  elif command -v corepack >/dev/null 2>&1; then
    corepack pnpm install --frozen-lockfile
  else
    echo "pnpm-lock.yaml exists, but neither pnpm nor corepack is available." >&2
    exit 1
  fi
fi

# Download dependencies for every Go service module.
mapfile -d '' -t go_mod_files < <(
  find . \
    -type d \( -name .git -o -name node_modules -o -name .migration-backup \) -prune -o \
    -type f -name go.mod -print0
)

for go_mod in "${go_mod_files[@]}"; do
  module_dir="$(dirname "$go_mod")"
  echo "Downloading Go dependencies in ${module_dir}..."
  (cd "$module_dir" && go mod download)
done

echo "Post-merge dependency setup completed."
