---
type: Playbook
title: "Step 03: container image build and the old updater's settings in the app"
description: Specification for container/build, which builds production and debug AmpliPi images for arm64 and x86_64 with mmdebstrap from a pinned Debian snapshot and LXC (the same container runtime units use), and for moving the tarball updater's non-update settings into the app (the updater itself is deleted in step 10).
tags: [plan, container, lxc, mmdebstrap, updater]
status: draft
sources:
  - id: configure
    resource: https://github.com/studcavity/AmpliPi/blob/main/scripts/configure.py
    title: scripts/configure.py
  - id: old-updater
    resource: https://github.com/studcavity/AmpliPi/blob/main/amplipi/updater/asgi.py
    title: amplipi/updater/asgi.py
  - id: decision
    resource: "maintainer decision in a planning session with claude-code, 2026-12-13: move the container builds to LXC too; one platform, no Incus anywhere without a substantial reason"
    title: Maintainer decision on LXC for builds
  - id: mmdebstrap
    resource: https://manpages.debian.org/bookworm/mmdebstrap/mmdebstrap.1.en.html
    title: mmdebstrap(1)
  - id: snapshot
    resource: https://snapshot.debian.org/
    title: snapshot.debian.org
  - id: as-built
    resource: https://github.com/studcavity/AmpliPi/blob/main/container/build
    title: container/build as implemented
generated: { by: "claude-code/claude-opus-5-5", at: "2026-12-13T00:00:00Z" }
---

**As built, this spec differs in the base image and the output format: see the note.**[^as-built] Two parts in one PR, because the image must not depend on the old updater: (A) `container/build`, a standalone script that turns an AmpliPi source tree into an image tarball (`rootfs/` plus `metadata.json`) using `mmdebstrap` and plain LXC, the same runtime the units use (step 07; no Incus anywhere, maintainer decision[^decision]); (B) moving the tarball updater's three non-update features into the main app. The image never installs or runs the old updater; deleting it, and the Raspberry Pi OS install path, is [step 10](step-10-os-release.md). Part of [the OS and container plan](../operations/os-and-container-plan.md).

# Context

* Depends on: step 02 (the image's health is checked through `/healthcheck`). Branch slug: `03-container-build`. Commit type: `feat:` (architectural). The PR is large; split it into two commits, B then A.
* Testable here: part B fully with `scripts/test`; part A on x86_64 only where LXC can start containers (not inside a nested user namespace such as a Claude sandbox, where mounting `/proc` and idmapped mounts are refused), otherwise in CI on step 04. Say which.

# Read first

* `scripts/configure.py`: `install()` (line ~1188) and its flags; `_os_deps` (line ~77); `_update_web`, `_web_service`, `_display_service`, `_update_service` (the old updater unit), `_check_version`, `_update_firmware`, `_check_password`, `_setup_tmpfs`, `_enable_linger`; how `ci_mode` (`env['is_ci']`) skips starting services.[^configure]
* `amplipi/updater/asgi.py`: routes `/settings/persist_logs` (GET/POST), `/password` (POST), `/support` (POST), and the update routes being deleted.[^old-updater]
* `amplipi/updater/static/index.html` and `js/update-ui.js`: which UI controls call `/password`, `/support` and `/settings/persist_logs`.
* `web/src/pages/Settings/Settings.tsx` (the "Update" item opens `:5001/update`), `web/vite.config.ts` (`/update` proxy), `scripts/increment_auto_off.py` (calls `localhost:5001/settings/persist_logs`), `scripts/deploy` (`--restart-updater`), `scripts/run_debug_updater`, `amplipi/auth.py` (comment at line ~51), `NEW_RELEASE.md`, `docs/` mentions of the updater (`rg -n -i "updater|5001" docs NEW_RELEASE.md README.md`).
* `config/boot_config.txt`, `config/modules.conf`, `config/sound.conf`, `config/asound.conf`, `config/85-amplipi-usb-audio.rules`: these configure the *host* kernel and boot; inside a container they do nothing. Step 05 moves them into the host OS.

# Part B: move the old updater's settings into the app

1. Move the three non-update features into `amplipi/app.py`, on the authenticated `api` router, keeping request and response bodies identical:
   * `GET`/`POST /api/settings/persist_logs` (with `validate_logging_ini` and `validate_journald_conf` moved alongside, unchanged);
   * `POST /api/admin/password` (sets or clears the web admin password: same body `PasswordInput`);
   * `POST /api/support` (support tunnel request; same subprocess call and timeout).
   Keep their error handling as is. Add pydantic models to `models.py` if the old file defined them inline.
2. Web app: add an "Admin" item to Settings with a page holding three controls: set/clear admin password, request support, persist-logs toggle. Copy the wording from the old `index.html`. Change the "Update" item: when `/api/info` returns a non-empty `updater_url` (new optional field on `models.Info`, read from `/etc/amplipi/host.json` key `updater_url` when that file exists; step 07 writes the file), link to that URL; otherwise keep today's link to the old updater on port 5001 (step 10 removes that fallback and the `/update` proxy in `vite.config.ts`).
3. `scripts/increment_auto_off.py`: call `http://localhost/api/settings/persist_logs`, keeping its API-key handling.
4. **Delete nothing here.** The old updater (`amplipi/updater`, port 5001) and the Raspberry Pi OS install path (`configure.py`, `deploy`, `bootstrap_pi`, ...) stay working until [step 10](step-10-os-release.md) deletes them together with the first OS image release, so no release is ever without a supported install path (maintainer decision, [plan review](review-2026-12-13.md) G14). Until then both old and new routes exist; that is intended.
5. **Support tunnel only with an endpoint.** Add an optional setting `support_api_endpoint` (empty by default) to the persisted settings the Admin page edits. `POST /api/support` returns 409 with a clear message while it is empty, and the Admin page hides the "request support" control until an endpoint is entered (one text field, validated as an `https://` URL). Pass the endpoint to the tunnel tool the way it is configured (**verify** in `micro-nova/support_tunnel`'s `device/` code and README how the device side takes its API endpoint; if it is hard-coded, record that and wire the setting through the smallest change, for example an environment variable for the subprocess). `docs/`: a short section saying where the upstream service lives (`micro-nova/support_tunnel`: device side, `api/`, `admin/`, `opentofu/` for self-hosting) and how to enter its URL.
6. **Security ground rule.** The admin password, support request and `support_api_endpoint` controls have serious security impact (the support tunnel opens remote access), but they move with the app's existing authentication: a session cookie or `api-key` over plain HTTP. They are listed as exceptions in [the ground rule](../architecture/network-security.md), and the support tunnel is first in line for the app's migration to signed requests. Say so in the PR; do not add a new password or token flow.
6. Tests: move any updater tests to the new routes; add REST tests that the three routes require login when a password is set and behave as before.

# Part A: `container/build`

**Interface.** `container/build [--arch amd64|arm64] [--debug] [--with-lms] [--snapshot TIMESTAMP] [--mirror URL] [--source DIR] [--out DIR] [--keep]`, bash, `set -euo pipefail`, 2-space indent, `--help` text. Defaults: `--arch` = host architecture, `--source` = the repo root, `--out` = `./build/container`. It must be run on a machine whose architecture matches `--arch` (no emulation); it exits with a clear error otherwise. It runs as root (`sudo container/build ...`; it refuses otherwise) and needs `lxc` (5.0 or newer), `mmdebstrap`, `debian-archive-keyring` and `xz`; it checks them first. No bridge, NAT or container daemon is needed (below).

**Base pin.** The base is built, not downloaded: `mmdebstrap --variant=minbase` for `bookworm` (plus `bookworm-security` and `bookworm-updates`) from `snapshot.debian.org` at the timestamp in `container/BASE_SNAPSHOT` (one line, for example `20261201T000000Z`; `--snapshot` overrides it), with `check-valid-until=no` and Debian's archive keyring, so every package is signature-checked and the same timestamp always gives the same package versions.[^mmdebstrap][^snapshot] snapshot.debian.org keeps every timestamp, so unlike an image server's build fingerprint the pin never disappears (review G10). Bumping it is a one-line PR; do so at least monthly for security updates. `--mirror` (for example `http://deb.debian.org/debian`) is for fast local builds only, and records `base_snapshot: "unpinned"`. `--include`: `systemd-sysv`, `systemd-resolved`, `dbus`, `ca-certificates` and `python3`; `container/setup` installs the rest. A follow-up (not this step) moves to Debian 13 once the Python pins build on 3.13.

**Minimum OS version.** `container/MIN_OS_VERSION` (one line, semver; `0.0.0` until the first OS release) goes into `metadata.json` as `min_os_version`; step 04 also publishes it next to the image, and step 07's updater refuses images that need a newer OS. Raise it in the same PR as any app change that needs something new from the host (a device, an environment variable, a `host.json` key).

**Source.** For releases, `--source` points at the extracted release tree (which contains `web/dist`, `bin/<arch>`, `fw/bin`). For dev builds from a checkout the script fails if `web/dist/index.html` is missing, telling the user to build the web app first.

**Steps** (each echoed; on any failure the work directory under `--out` is removed unless `--keep`):

1. `mmdebstrap` the base into `<work>/rootfs` (above). Root owns everything with real owners, which is what the image needs (review N1).
2. **Setup in an LXC build container** (isolation from the build machine, and the same runtime as units). Write `<work>/lxc/build/config` with:
   * step 07's unprivileged settings: `common.conf` and `userns.conf`, `lxc.idmap` of 0-65535 to 100000-165535, `lxc.rootfs.options = idmap=container`;
   * `lxc.net.0.type = none`, which shares the build machine's network namespace, so package downloads work with no bridge, NAT or firewall changes (unprivileged root in the container gets no rights over that namespace);
   * `lxc.init.cmd = /bin/sleep infinity`, so systemd does not boot and no service binds the build machine's ports;
   * a read-only bind mount of the source tree at `/opt/amplipi-src`, which excludes `.git`, `node_modules`, `venv` and `build` by copying the rest to `<work>/src` first.

   Start it with `lxc-start -P <work>/lxc -n build`. Run `lxc-attach --clear-env -- python3 /opt/amplipi-src/container/setup --variant production|debug --arch <arch>`, then stop it. Everything that configures the image happens inside `container/setup` (next section), so the build script stays a thin driver; `container/setup` must therefore work without a running systemd (`systemctl enable` works offline, and nothing may start a service). The build machine needs `root:100000:65536` in `/etc/subuid` and `/etc/subgid`: LXC 6.0.6 used `newuidmap` and refused the mapping until root had that range (seen 2026-12-13). `container/build` checks this and prints the line to add.
3. (Done by `container/setup`; listed for the reviewer.) Container-specific trims, both variants: mask units that cannot work in an unprivileged container or belong to the host (`udisks2`, `systemd-timesyncd`, `ModemManager` if present); set the hostname to `amplipi`; keep journald `Storage=volatile`.
4. (Done by `container/setup`.) **Production only**: purge build-only packages (every `*-dev` package `_os_deps` installs, `gcc`, `make`, `git`, `autotools-dev`, `automake`, `libtool`, `m4`), then `apt-get autoremove --purge`, `apt-get clean`, remove `/var/lib/apt/lists/*`, `/usr/share/doc`, `/usr/share/man`, pip caches, and in the install directory: `tests`, `docs`, `hw`, `fw` except `fw/bin`, `web` except `web/dist`, `.github`. **Verify** after purging that `python -c 'import amplipi.app'` works in the venv and the web unit starts (a purged runtime library is the likely failure).
5. (Done by `container/setup`.) **Debug only**: install `requirements-dev.txt` into the venv and keep everything.
6. **Smoke test** (both variants) as units run it:
   * the same rootfs, booted with systemd as init (`lxc.init.cmd` unset), `lxc.net.0.type = empty` (loopback only, so nothing on the build machine is exposed), and `/etc/amplipi/amplipi.env` holding `MOCK_CTRL=true` and `MOCK_STREAMS=true`;
   * wait up to 180 s for `lxc-attach -- curl -fsS http://127.0.0.1/healthcheck` to return 200, also checking that `lxc.environment` variables reach the app's units through `PassEnvironment=` (pass a dummy `AMPLIPI_RESTORE_BACKUP=none` and look for it in `/proc/<web pid>/environ`);
   * then stop and remove the test files (`amplipi.env`, and any SSH host keys or `machine-id` the boot created). Fail the build otherwise.
7. **Pack**: `metadata.json` (`os=amplipi`, `version` from `pyproject.toml`, `architecture`, `variant`, `base_snapshot`, `min_os_version`, `lms`, `description="AmpliPi <version> (<variant>, <arch>)"`) and `rootfs/` into `amplipi-<version>-<arch>[-debug].tar.xz` (`tar --numeric-owner --xattrs --xattrs-include='*' -cJ`). Owners in the tarball are container-side IDs (0-based). With idmapped mounts the files on disk already are; if the build machine cannot idmap (**verify** on the GitHub runners), shift owners at step 2 instead and unshift while packing, re-applying each mode, because `chown` clears setuid bits. Write the SHA-256 to `<name>.sha256` and delete the work directory unless `--keep`.

Print the image size at the end. Target (not a gate): production under 400 MB compressed; report the number in the PR.

**Known gaps to record in the PR, not solve here:** Bluetooth (BlueZ needs the host's HCI socket; unprivileged containers cannot normally use it), USB storage mounting (moves to the host, step 05/07), and RCA input detection's access to sound devices (verified with real devices in step 07).


# Part A2: `container/setup` and the container's first boot (a rewrite, not `configure.py`)

The maintainer decided that container-level setup is **written fresh**, not done by modifying `scripts/configure.py`. `configure.py` is a reference for *what* must happen; read it fully, but copy no structure from it (no `Task` framework, no version gate, no service restarts).

**`container/setup`**: Python 3.11, standard library only, runs as root inside the build instance, idempotent, `--variant production|debug --arch amd64|arm64`. It exits non-zero on the first failure with the failed command's output. Sections, in order:

1. Users: `pi` (uid 1000, home `/home/pi`, shell bash, groups `sudo,audio,i2c,spi,gpio,dialout`, creating missing groups), passwordless `sudo` (AmpliPi's own code calls `sudo` today; **verify** where with `rg -n sudo amplipi streams`, and list them in the PR). Locked password (`!`): the updater sets it (step 07). Set PAM to hash with SHA-512 crypt (in `/etc/pam.d/common-password` replace `yescrypt` with `sha512`) so `passwd` writes `$6$` hashes the updater understands.
2. Packages: `apt-get update`, `apt-get dist-upgrade` (build time only, never at runtime), then the runtime packages from the inventory below, plus `openssh-server`.
3. App: install the source to `/home/pi/amplipi` (owned by `pi`), create the venv, install `requirements.txt` (and `requirements-dev.txt` for debug), install the stream binaries from `bin/<arch>/` and the configuration files the inventory assigns to the container.
4. Services (system units, `User=pi` where the old user units ran as `pi`; one `amplipi.target` grouping them): web (authbind on port 80, as today), display, audiodetector, the first-boot unit below; each with `EnvironmentFile=-/etc/amplipi/amplipi.env`. Mounts: the two tmpfs directories configure.py adds to `fstab` today (`srcs` and `web/generated`, `size=100M`) as systemd mount units. SSH: OpenSSH on port 22, password and key logins for `pi`, no root login; **delete the host keys the package generated during the build** (every unit would otherwise share them).
   `/tmp` is a tmpfs mount unit (`size=64M`, `mode=1777`), and every AmpliPi unit and login shell gets `PYTHONPYCACHEPREFIX=/tmp/pycache` (in the units' `Environment=` and `/etc/environment`), so Python bytecode caches are written to RAM, never to flash (maintainer decision; recompiled at each container start. If start-up time on a CM3+ suffers, precompiling at build with `compileall` is the fallback: report the start-up time in the PR). The environment variables the updater passes through LXC's `lxc.environment` (`AMPLIPI_EXPECT_HW`, `AMPLIPI_HOST_KEY`, `AMPLIPI_RESTORE_BACKUP`, step 07) reach the app's units through `PassEnvironment=`; the smoke test checks that systemd as PID 1 passes variables set with `lxc.environment` on to the units. Units use only `rootfs/`; the host name comes from LXC's `lxc.uts.name`.
   Networking: the container's DHCP client must send host name `amplipi` (`container/setup` enables `systemd-networkd` with a `.network` file for `eth0` using DHCP, which sends the host name by default; **verify** in the smoke test's journal, or by `networkctl` output in step 07's QEMU test), so DHCP-name resolution such as `amplipi.lan` finds the unit.
5. Trims for both variants, then production purge or debug extras (Part A steps 3-5).

**`amplipi-firstboot.service`** (oneshot, before the web unit, `RemainAfterExit=yes`): runs `container/firstboot` (installed as `/usr/local/lib/amplipi/firstboot`), Python, standard library only, every start (it is cheap when nothing is needed):

1. SSH host keys: a second persistent directory is bind-mounted at `/var/lib/amplipi` (the updater's `volumes/state`, step 07). If `/var/lib/amplipi/ssh/` holds host keys, copy them to `/etc/ssh/`; otherwise run `ssh-keygen -A` and save them there. Keys therefore survive container updates.
2. Config backup on version change: if `/var/lib/amplipi/last-version` differs from the installed version, copy the config directory to `/var/lib/amplipi/backups/<old>-to-<new>/` (keep the newest 3), then write the new version. Mirrors configure.py's pre/post-upgrade backups.
   **Restore after rollback** (step 07): if the environment variable `AMPLIPI_RESTORE_BACKUP` names an existing backup directory (`<old>-to-<new>`) and `/var/lib/amplipi/restored` does not already name it, replace the config directory's contents with the backup's, write the name to `/var/lib/amplipi/restored` (so a restart does not restore again), and log it. This runs before the web unit starts.
3. Preamp firmware: when `/dev/i2c-1` exists, flash the newest `fw/bin/preamp_*.bin` if it is newer than what the preamp reports, using the same tools and pins as `_update_firmware` and `scripts/program_firmware` (**verify** the exact sequence there). Without the device, skip. A flash failure is logged and the unit still exits 0 (the app reports preamp problems through `/healthcheck`).
4. Streamer detection, if `_check_and_update_streamer` turns out to depend on hardware at runtime (**verify**); otherwise do it at build time or drop it.

**Inventory: where each `configure.py` task goes.** Starting list; the implementer must confirm that every task in `configure.py` appears here, add missing ones, and include the final table in the PR.

| `configure.py` task or `_os_deps` group | Goes to |
|---|---|
| `base` apt packages, Python venv and `requirements.txt` | `container/setup` |
| `logging` (journald volatile, `logging.ini`, persist-logs cron) | `container/setup` |
| `support_tunnel` (packages, cron, scripts, `/etc/support_tunnel`) | `container/setup`, used only when `support_api_endpoint` is set (Part B item 5); **verify** whether `/var/lib/support_tunnel` must survive updates (if so, put it under `/var/lib/amplipi`, the persistent state directory) |
| `airplay`, `internet_radio`, `dlna`, `plexamp`, `spotify`, `pandora` | `container/setup` (binaries from `bin/<arch>`) |
| `lms` (Lyrion Music Server) | `container/setup` **only with `--with-lms`**; published images leave it out (maintainer decision: keep the image slim). Its state lives in the container root and is lost on image updates (accepted; persistent LMS state is a possible future feature). With LMS absent, LMS mode must fail with a clear message instead of a crash (**verify** what `/api/lms_mode` does and add a test). |
| `fmradio` packages | `container/setup`; its udev rules for the RTL-SDR dongle go to the host (step 05) and the USB device is passed through (step 07) |
| `bluetooth` | `container/setup`, but record as a known gap (see below) |
| `usb` (`udisks2`, `udiskie`, polkit and udev rules) | Not in the container; USB storage is a host follow-up |
| Loopback module config (`config/modules.conf`, `config/sound.conf`) | Host OS (step 05) |
| `config/boot_config.txt` | Host OS boot partition `config.txt`, hardware lines (step 05) |
| `config/85-amplipi-usb-audio.rules` | Host OS (step 05) |
| `config/asound.conf` | `container/setup` (ALSA configuration is userspace) |
| tmpfs `fstab` entries | `container/setup` (mount units) |
| Web, display, audiodetector services, linger, authbind | `container/setup` (as system units, see above) |
| `_check_password` / `scripts/set_pass` | Updater (system password, step 07); not in the container |
| Firmware update | `container/firstboot` |
| Pre/post-upgrade config backups | `container/firstboot` |
| The old updater service (`_update_service`) | Not in the container; the host updater replaces it |
| Version gate, desktop icons, `add_tests` (hardware test icons), `--restart-updater` reboot | Dropped (debug variant may keep the test scripts in the source tree) |
| `config/crontab` entries | `container/setup`, except a release-check job if present (the updater checks releases) |
| `fix_file_props` | `container/setup` |
| apt `dist-upgrade` | `container/setup` (build time only) |

# Deliverables

* `container/build`, `container/setup`, `container/firstboot`, `container/README.md` (usage, requirements, outputs: 20 lines at most). Unit tests for `container/setup` and `container/firstboot` logic in `tests/test_container_setup.py` (pure functions: inventory-driven package lists, backup rotation, firmware version comparison).
* Part B changes listed above; tests in `tests/test_rest.py`.
* `CHANGELOG.md`: `System` (updater settings moved to the Admin page; support tunnel needs a configured endpoint), `Developing` (container build script), `Web App` (Admin page).
* OKF: new section "Container image" in `okf/operations/development-and-testing.md` (how to build), the moved settings in `okf/operations/updates-and-releases.md`, step ticked in the plan.

# Tests

* `scripts/test` passes (with the new tests). `cd web && pnpm lint && pnpm build` passes.
* Where LXC can start containers: `sudo container/build --arch amd64` and `--debug` both succeed, including the built-in smoke test. Otherwise say so; step 04's CI runs them.

# Acceptance criteria

- [ ] Admin page sets/clears the admin password, requests support (only once an endpoint is set), toggles persisted logs; routes need login when a password is set.
- [ ] Nothing is deleted: the old updater and the Raspberry Pi OS install path still work (step 10 removes them).
- [ ] Every `configure.py` task is accounted for in the inventory table in the PR.
- [ ] Each unit gets its own SSH host keys, kept across container updates.
- [ ] `container/build` produces `amplipi-<version>-<arch>.tar.xz` and the `-debug` variant on request, each passing the smoke test.
- [ ] Production image contains no compilers or `-dev` packages and no Lyrion Music Server; debug image contains `requirements-dev.txt` packages; `--with-lms` adds LMS.
- [ ] The image is built from the pinned Debian snapshot with LXC only (no Incus), and `metadata.json` records `base_snapshot` and `min_os_version`.
- [ ] Container `/tmp` is tmpfs and no `__pycache__` directory appears under `/home/pi/amplipi` after the smoke test.
- [ ] A config backup named by `AMPLIPI_RESTORE_BACKUP` is restored once, before the web unit starts (unit test).

# Out of scope

Publishing (step 04); device passthrough, profiles and networking (the updater owns those, step 07); moving host config files (step 05).

[^configure]: scripts/configure.py
[^as-built]: Changes made when step 03 was implemented (2026-12-19), which supersede the text above where they differ: `container/build` starts from `debian:bookworm-slim` pulled with `buildah` (a moving Docker Hub tag, digest recorded in the `base_image` label) instead of an `mmdebstrap` build from a pinned `snapshot.debian.org` timestamp, so there is no `container/BASE_SNAPSHOT`, `--snapshot` or `--mirror`, and builds are not reproducible; the output is an OCI image archive `amplipi-<version>-<arch>[-debug].oci.tar` (entrypoint `/sbin/init`, stop signal `SIGRTMIN+3`) plus a `.sha256`, not `.tar.xz` with `rootfs/` and `metadata.json`; the image's metadata is its config labels (`os`, `version`, `variant`, `base_image`, `min_os_version`, `lms`, `description`) and `base_snapshot` is gone; the setup runs in an LXC build container started from the buildah root filesystem, and the smoke test boots a second one; `--shift-ids` and `CONTAINER_BUILD_PRIVILEGED=1` exist for hosts that cannot idmap mounts or start unprivileged containers; `tests/test_container_image.py` starts a built archive under LXC. Steps 04 and 07 were updated for this; see `container/README.md` and the code.
[^decision]: Maintainer decision on LXC for builds
[^mmdebstrap]: mmdebstrap(1)
[^snapshot]: snapshot.debian.org
[^old-updater]: amplipi/updater/asgi.py
