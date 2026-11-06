#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

# The Go services are retained only as an archived legacy project. The active
# application is the PNPM workspace, so do not install modules from that archive.
if [[ ! -f pnpm-lock.yaml ]]; then
  echo "No PNPM lockfile found; skipping workspace installation."
  exit 0
fi

if command -v pnpm >/dev/null 2>&1; then
  pnpm install --frozen-lockfile
elif command -v corepack >/dev/null 2>&1; then
  corepack pnpm install --frozen-lockfile
else
  echo "pnpm-lock.yaml exists, but neither pnpm nor corepack is available." >&2
  exit 1
fi

echo "Post-merge workspace setup completed."
