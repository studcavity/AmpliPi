#!/usr/bin/env bash
# Build the binaries for one architecture into bin/<arch>/ (needs docker with buildx, plus QEMU for foreign architectures).
# Usage: bin/build.bash x64|arm|arm64
set -euo pipefail
cd "$(dirname "$0")/.."

case "${1:-}" in
  x64) platform=linux/amd64; target=all ;;
  arm) platform=linux/arm/v7; target=all ;;
  arm64) platform=linux/arm64; target=find_lms_server-only ;; # nothing else is installed on arm64
  *) echo "Usage: $0 x64|arm|arm64" >&2; exit 1 ;;
esac

docker buildx build --file bin/Dockerfile --platform "$platform" --target "$target" --output "type=local,dest=bin/$1" .
