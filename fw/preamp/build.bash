#!/usr/bin/env bash
# Build the preamp firmware into fw/bin/preamp_<MAJOR>.<MINOR>.bin, named after the latest fw/* git tag.
# Needs cmake and the arm-none-eabi toolchain (see README.md).
# For a reproducible build use a clean tree (no 'dirty' flag in the embedded version), all tags
# (not a shallow clone) and the toolchain pinned in .github/workflows/cmake.yml.
set -euo pipefail
cd "$(dirname "$0")"

# the build dir has to be inside the repo: GitVersion.cmake runs 'git describe' from it, and outside
# it silently falls back to version 0.0
cmake -S . -B build
cmake --build build -j "$(nproc)"

ver="$(git describe --match 'fw/*' --abbrev=0 | sed 's#^fw/##')"
mkdir -p ../bin
cp build/preamp_bd.bin "../bin/preamp_${ver}.bin"
echo "built fw/bin/preamp_${ver}.bin"
