# AmpliPi container image

`sudo container/build [--arch amd64|arm64] [--debug] [--with-lms] [--out DIR]` builds `amplipi-<version>-<arch>[-debug].tar.xz`
(`metadata.json` plus `rootfs/`) and its `.sha256` in `--out` (default `./build/container`). Run `container/build --help` for all flags.

* Native only: `--arch` must match the build machine. Needs root, `lxc` >= 5.0, `mmdebstrap`, `debian-archive-keyring`, `xz`,
  `root:100000:65536` in `/etc/subuid` and `/etc/subgid`, and `web/dist` (build the web app first). No bridge or daemon.
* Steps: `mmdebstrap` Debian bookworm from `snapshot.debian.org` at `BASE_SNAPSHOT` (bump it monthly), `container/setup` inside an
  LXC build container, a smoke test (boot under systemd, loopback only, mock hardware, `/healthcheck` returns 200), pack.
* `MIN_OS_VERSION` is the oldest host OS that can run the image; raise it with any app change that needs something new from the host.
* `container/firstboot` runs in the image at every start: SSH host keys, config backups and restore, preamp firmware.
* `--shift-ids` shifts file owners by hand (`container/shift-ids`) on machines that cannot idmap mounts. `CONTAINER_BUILD_PRIVILEGED=1`
  runs privileged containers; it is for test hosts that cannot start unprivileged ones (such as a nested sandbox), never for releases.
* Not in the image yet: Bluetooth (needs the host's HCI socket), USB storage mounting (host), Lyrion Music Server (`--with-lms`).
