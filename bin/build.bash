#!/usr/bin/env bash
# Build the binaries for one architecture into bin/<arch>/ (needs docker with buildx or buildah, plus QEMU for foreign architectures).
# Usage: bin/build.bash x64|arm|arm64
set -euo pipefail
cd "$(dirname "$0")/.."

case "${1:-}" in
  x64) platform=linux/amd64; target=all ;;
  arm) platform=linux/arm/v7; target=all ;;
  arm64) platform=linux/arm64; target=find_lms_server-only ;; # nothing else is installed on arm64
  *) echo "Usage: $0 x64|arm|arm64" >&2; exit 1 ;;
esac

if command -v docker > /dev/null; then
  docker buildx build --file bin/Dockerfile --platform "$platform" --target "$target" --output "type=local,dest=bin/$1" .
else
  # buildah (needs root without user namespaces, e.g. inside a container)
  img="amplipi-bins:$1"
  buildah bud --isolation chroot --layers=false --platform "$platform" --file bin/Dockerfile --target "$target" --tag "$img" .
  ctr="$(buildah from "$img")"
  mkdir -p "bin/$1"
  cp -a "$(buildah mount "$ctr")/." "bin/$1/"
  buildah rm "$ctr" > /dev/null
fi
