# Binaries

AmpliPi installs some programs that are built from source rather than taken from apt: `find_lms_server`
(from [`streams/find_lms_server.c`](../streams/find_lms_server.c)), `pianobar`, `shairport-sync` (with and without
AirPlay 2) and `go-librespot`. They are **not committed**. [`Dockerfile`](Dockerfile) builds them on Debian 12 with
third-party sources pinned to a commit, and CI builds them on every PR (`.github/workflows/bins.yml`).

* Built for `x64`, `arm64` (64-bit Raspberry Pi OS, what AmpliPi targets and tests against) in CI and releases. CI does not build 32-bit `arm` binaries at all. `bin/build.bash arm` (armv7, under QEMU) likely works, but anyone running 32-bit Raspberry Pi OS is responsible for generating and testing those binaries themselves. The installer (`scripts/configure.py`) picks the directory from the machine's architecture.
* Releases contain the built files in `bin/<arch>/` and also attach them as attested, immutable release assets
  (`gh attestation verify <file> --repo studcavity/AmpliPi`).
* On a development checkout run `bin/build.bash x64` (or `arm`, `arm64`) to build into `bin/<arch>/`.
  This needs docker with buildx, and QEMU emulation (e.g. `docker run --privileged --rm tonistiigi/binfmt --install all`) for other architectures.
* To update a program, change its pinned commit in the `Dockerfile`.

`arm/rtl8761b_fw` and `arm/rtl8761b_config` are vendor Bluetooth firmware blobs, not built here; they are stored in git-lfs.
