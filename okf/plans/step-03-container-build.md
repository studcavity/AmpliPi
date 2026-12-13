---
type: Playbook
title: "Step 03: container image build and removal of the old updater"
description: Specification for container/build, which uses Incus to produce production and debug AmpliPi images for arm64 and x86_64, and for removing the tarball updater while keeping its non-update settings.
tags: [plan, container, incus, updater]
status: draft
sources:
  - id: configure
    resource: https://github.com/studcavity/AmpliPi/blob/main/scripts/configure.py
    title: scripts/configure.py
  - id: old-updater
    resource: https://github.com/studcavity/AmpliPi/blob/main/amplipi/updater/asgi.py
    title: amplipi/updater/asgi.py
generated: { by: "claude-code/claude-opus-5-5", at: "2026-12-13T00:00:00Z" }
---

Two parts in one PR, because the image must not ship the old updater: (A) `container/build`, a standalone script that drives Incus to turn an AmpliPi source tree into an Incus image; (B) deleting the tarball updater (`amplipi/updater`, port 5001) while moving its three non-update features into the main app. Part of [the OS and container plan](../operations/os-and-container-plan.md).

# Context

* Depends on: step 02 (the image's health is checked through `/healthcheck`). Branch slug: `03-container-build`. Commit type: `feat:` (architectural). The PR is large; split it into two commits, B then A.
* Testable here: part B fully with `scripts/test`; part A on x86_64 only if Incus runs in your environment (`incus info` succeeds), otherwise in CI on step 04. Say which.

# Read first

* `scripts/configure.py`: `install()` (line ~1188) and its flags; `_os_deps` (line ~77); `_update_web`, `_web_service`, `_display_service`, `_update_service` (the old updater unit), `_check_version`, `_update_firmware`, `_check_password`, `_setup_tmpfs`, `_enable_linger`; how `ci_mode` (`env['is_ci']`) skips starting services.[^configure]
* `amplipi/updater/asgi.py`: routes `/settings/persist_logs` (GET/POST), `/password` (POST), `/support` (POST), and the update routes being deleted.[^old-updater]
* `amplipi/updater/static/index.html` and `js/update-ui.js`: which UI controls call `/password`, `/support` and `/settings/persist_logs`.
* `web/src/pages/Settings/Settings.tsx` (the "Update" item opens `:5001/update`), `web/vite.config.ts` (`/update` proxy), `scripts/increment_auto_off.py` (calls `localhost:5001/settings/persist_logs`), `scripts/deploy` (`--restart-updater`), `scripts/run_debug_updater`, `amplipi/auth.py` (comment at line ~51), `NEW_RELEASE.md`, `docs/` mentions of the updater (`rg -n -i "updater|5001" docs NEW_RELEASE.md README.md`).
* `config/boot_config.txt`, `config/modules.conf`, `config/sound.conf`, `config/asound.conf`, `config/85-amplipi-usb-audio.rules`: these configure the *host* kernel and boot; inside a container they do nothing. Step 05 moves them into the host OS.

# Part B: remove the old updater

1. Move the three non-update features into `amplipi/app.py`, on the authenticated `api` router, keeping request and response bodies identical:
   * `GET`/`POST /api/settings/persist_logs` (with `validate_logging_ini` and `validate_journald_conf` moved alongside, unchanged);
   * `POST /api/admin/password` (sets or clears the web admin password: same body `PasswordInput`);
   * `POST /api/support` (support tunnel request; same subprocess call and timeout).
   Keep their error handling as is. Add pydantic models to `models.py` if the old file defined them inline.
2. Web app: add an "Admin" item to Settings with a page holding three controls: set/clear admin password, request support, persist-logs toggle. Copy the wording from the old `index.html`. Replace the old "Update" item: show it only when `/api/info` returns a non-empty `updater_url` (new optional field on `models.Info`, read from `/etc/amplipi/host.json` key `updater_url` when that file exists; step 07 writes the file), and link to that URL. Remove the `/update` proxy from `vite.config.ts`.
3. `scripts/increment_auto_off.py`: call `http://localhost/api/settings/persist_logs`, keeping its API-key handling.
4. **Delete the Raspberry Pi OS install path** (maintainer decision: delete outright; the only supported way onto this fork is flashing the OS image). Delete each file below after `rg -n <name>` shows no remaining user outside the deleted set; anything the inventory in Part A2 assigns elsewhere moves to its new owner first (for example `config/asound.conf` stays, read by `container/setup`).

   | Delete | Why it goes |
   |---|---|
   | `scripts/configure.py`, `tests/test_configure.py`, `scripts/install_python_deps.bash` | Raspberry Pi OS installer and its helper; replaced by `container/setup` |
   | `scripts/deploy` | Pushes a tree to a Raspberry Pi OS unit over SSH and runs `configure.py` |
   | `scripts/bootstrap_pi` | Builds a Raspberry Pi OS unit from the upstream image |
   | `scripts/first_boot_partitioning` | Raspberry Pi OS partitioning; replaced by step 06 |
   | `scripts/cleanup`, `scripts/show-delivery-message` | Pre-ship cleanup of a Raspberry Pi OS unit (`systemctl --user`, `~/amplipi-dev`); a freshly flashed image has nothing to clean. If manufacturing still wants the e-ink delivery message, record it as a follow-up for step 09, do not port it here |
   | `scripts/run_debug_updater`, `amplipi/updater/` | The old updater (item 6) |

   Keep `scripts/image_pi` and `scripts/mount_pi.bash`: they flash and mount a CM3+ over the service port and are how the new OS image is written (steps 05 and 10). Keep `scripts/set_pass` only if the inventory gives it a user; otherwise delete it too. **Verify** the classification of every other file in `scripts/` and `config/` against the inventory and list any change in the PR.
5. Fix every reference: `scripts/test` and `.github/workflows/python-app.yml` (drop `tests/test_configure.py`; the `.github/` change holds the PR for review), `pyproject.toml` (`exclude` list and the dead `amplipi_install_deps` entry point, which names a module that does not exist), the `cmake.yml` comment naming `configure.py`, `docs/DEVELOPING.md` (the `deploy`, `bootstrap-pi` and `configure.py` instructions: replace with "run locally with `scripts/run_debug_webserver`" and "on a unit, build and install a debug container image (step 07's updater page) or SSH into the container on port 22 and edit `/home/pi/amplipi` there"), `okf/operations/development-and-testing.md` and `okf/operations/updates-and-releases.md` (Raspberry Pi OS sections become history pointing at the plan). In `NEW_RELEASE.md` and the `CHANGELOG.md` entry, state in bold that units on Raspberry Pi OS must not update through the old updater to this release and must be flashed instead (`docs/os_imaging.md`; until step 10 lands, point at the plan).
7. Tests: move any updater tests to the new routes; add REST tests that the three routes require login when a password is set and behave as before.

# Part A: `container/build`

**Interface.** `container/build [--arch amd64|arm64] [--debug] [--source DIR] [--out DIR] [--keep]`, bash, `set -euo pipefail`, 2-space indent, `--help` text. Defaults: `--arch` = host architecture, `--source` = the repo root, `--out` = `./build/container`. It must be run on a machine whose architecture matches `--arch` (no emulation); it exits with a clear error otherwise. It needs `incus` installed and initialised (`incus info` succeeds) and checks that first.

**Source.** For releases, `--source` points at the extracted release tree (which contains `web/dist`, `bin/<arch>`, `fw/bin`). For dev builds from a checkout the script fails if `web/dist/index.html` is missing, telling the user to build the web app first.

**Steps** (each echoed; on any failure the builder instance is deleted unless `--keep`):

1. `incus launch images:debian/12/<arch> amplipi-build-<random>`; wait until `incus exec ... -- systemctl is-system-running --wait` returns `running` or `degraded`, and until DNS resolves `deb.debian.org`.
2. Copy the source to `/opt/amplipi-src` in the instance (`incus file push -r`; exclude `.git`, `node_modules`, `venv`, `build`), then copy `container/setup` in and run it as root: `python3 /opt/amplipi-src/container/setup --variant production|debug --arch <arch>`. Everything that configures the image happens inside `container/setup` (next section), so the build script stays a thin Incus driver.
3. (Done by `container/setup`; listed for the reviewer.) Container-specific trims, both variants: mask units that cannot work in an unprivileged container or belong to the host (`udisks2`, `systemd-timesyncd`, `ModemManager` if present); set the hostname to `amplipi`; keep journald `Storage=volatile`.
4. (Done by `container/setup`.) **Production only**: purge build-only packages (every `*-dev` package `_os_deps` installs, `gcc`, `make`, `git`, `autotools-dev`, `automake`, `libtool`, `m4`), then `apt-get autoremove --purge`, `apt-get clean`, remove `/var/lib/apt/lists/*`, `/usr/share/doc`, `/usr/share/man`, pip caches, and in the install directory: `tests`, `docs`, `hw`, `fw` except `fw/bin`, `web` except `web/dist`, `.github`. **Verify** after purging that `python -c 'import amplipi.app'` works in the venv and the web unit starts (a purged runtime library is the likely failure).
5. (Done by `container/setup`.) **Debug only**: install `requirements-dev.txt` into the venv and keep everything.
6. Stop the instance, `incus publish <instance> --alias amplipi-build/<version>-<arch>[-debug] --compression xz` with properties `os=amplipi`, `version=<version from pyproject.toml>`, `architecture=<arch>`, `variant=production|debug`, `description="AmpliPi <version> (<variant>, <arch>)"`.
7. `incus image export` to `--out`, rename the unified tarball to `amplipi-<version>-<arch>[-debug].tar.xz`, write its SHA-256 to `<name>.sha256`, delete the published image and the instance (unless `--keep`).
8. Smoke test before exporting (both variants): start a throwaway instance from the published image with `/etc/amplipi/amplipi.env` containing `MOCK_CTRL=true` and `MOCK_STREAMS=true`, wait up to 180 s for `curl -fsS http://<instance IP>/healthcheck` to return 200, then delete it. Fail the build otherwise.

Print the image size at the end. Target (not a gate): production under 400 MB compressed; report the number in the PR.

**Known gaps to record in the PR, not solve here:** Bluetooth (BlueZ needs the host's HCI socket; unprivileged containers cannot normally use it), USB storage mounting (moves to the host, step 05/07), and RCA input detection's access to sound devices (verified with real devices in step 07).


# Part A2: `container/setup` and the container's first boot (a rewrite, not `configure.py`)

The maintainer decided that container-level setup is **written fresh**, not done by modifying `scripts/configure.py`. `configure.py` is a reference for *what* must happen; read it fully, but copy no structure from it (no `Task` framework, no version gate, no service restarts).

**`container/setup`**: Python 3.11, standard library only, runs as root inside the build instance, idempotent, `--variant production|debug --arch amd64|arm64`. It exits non-zero on the first failure with the failed command's output. Sections, in order:

1. Users: `pi` (uid 1000, home `/home/pi`, shell bash, groups `sudo,audio,i2c,spi,gpio,dialout`, creating missing groups), passwordless `sudo` (AmpliPi's own code calls `sudo` today; **verify** where with `rg -n sudo amplipi streams`, and list them in the PR). Locked password (`!`): the updater sets it (step 07). Set PAM to hash with SHA-512 crypt (in `/etc/pam.d/common-password` replace `yescrypt` with `sha512`) so `passwd` writes `$6$` hashes the updater understands.
2. Packages: `apt-get update`, `apt-get dist-upgrade` (build time only, never at runtime), then the runtime packages from the inventory below, plus `openssh-server`.
3. App: install the source to `/home/pi/amplipi` (owned by `pi`), create the venv, install `requirements.txt` (and `requirements-dev.txt` for debug), install the stream binaries from `bin/<arch>/` and the configuration files the inventory assigns to the container.
4. Services (system units, `User=pi` where the old user units ran as `pi`; one `amplipi.target` grouping them): web (authbind on port 80, as today), display, audiodetector, the first-boot unit below; each with `EnvironmentFile=-/etc/amplipi/amplipi.env`. Mounts: the two tmpfs directories configure.py adds to `fstab` today (`srcs` and `web/generated`, `size=100M`) as systemd mount units. SSH: OpenSSH on port 22, password and key logins for `pi`, no root login; **delete the host keys the package generated during the build** (every unit would otherwise share them).
5. Trims for both variants, then production purge or debug extras (Part A steps 3-5).

**`amplipi-firstboot.service`** (oneshot, before the web unit, `RemainAfterExit=yes`): runs `container/firstboot` (installed as `/usr/local/lib/amplipi/firstboot`), Python, standard library only, every start (it is cheap when nothing is needed):

1. SSH host keys: a second Incus custom volume `amplipi-state` is mounted at `/var/lib/amplipi` (the updater adds it to the profile, step 07). If `/var/lib/amplipi/ssh/` holds host keys, copy them to `/etc/ssh/`; otherwise run `ssh-keygen -A` and save them there. Keys therefore survive container updates.
2. Config backup on version change: if `/var/lib/amplipi/last-version` differs from the installed version, copy the config directory to `/var/lib/amplipi/backups/<old>-to-<new>/` (keep the newest 3), then write the new version. Mirrors configure.py's pre/post-upgrade backups.
3. Preamp firmware: when `/dev/i2c-1` exists, flash the newest `fw/bin/preamp_*.bin` if it is newer than what the preamp reports, using the same tools and pins as `_update_firmware` and `scripts/program_firmware` (**verify** the exact sequence there). Without the device, skip. A flash failure is logged and the unit still exits 0 (the app reports preamp problems through `/healthcheck`).
4. Streamer detection, if `_check_and_update_streamer` turns out to depend on hardware at runtime (**verify**); otherwise do it at build time or drop it.

**Inventory: where each `configure.py` task goes.** Starting list; the implementer must confirm that every task in `configure.py` appears here, add missing ones, and include the final table in the PR.

| `configure.py` task or `_os_deps` group | Goes to |
|---|---|
| `base` apt packages, Python venv and `requirements.txt` | `container/setup` |
| `logging` (journald volatile, `logging.ini`, persist-logs cron) | `container/setup` |
| `support_tunnel` (packages, cron, scripts, `/etc/support_tunnel`) | `container/setup`; **verify** whether `/var/lib/support_tunnel` must survive updates (if so, put it on `amplipi-state`) |
| `airplay`, `internet_radio`, `lms`, `dlna`, `plexamp`, `spotify`, `pandora` | `container/setup` (binaries from `bin/<arch>`) |
| `fmradio` packages | `container/setup`; its udev rules for the RTL-SDR dongle go to the host (step 05) and the USB device is passed through (step 07) |
| `bluetooth` | `container/setup`, but record as a known gap (see below) |
| `usb` (`udisks2`, `udiskie`, polkit and udev rules) | Not in the container; USB storage is a host follow-up |
| Loopback module config (`config/modules.conf`, `config/sound.conf`) | Host OS (step 05) |
| `config/boot_config.txt` | Host OS slot `config.txt` (step 05) |
| `config/85-amplipi-usb-audio.rules` | Host OS (step 05) |
| `config/asound.conf` | `container/setup` (ALSA configuration is userspace) |
| tmpfs `fstab` entries | `container/setup` (mount units) |
| Web, display, audiodetector services, linger, authbind | `container/setup` (as system units, see above) |
| `_check_password` / `scripts/set_pass` | Updater (system password, step 07); not in the container |
| Firmware update | `container/firstboot` |
| Pre/post-upgrade config backups | `container/firstboot` |
| Version gate, desktop icons, `add_tests` (hardware test icons), `--restart-updater` reboot | Dropped (debug variant may keep the test scripts in the source tree) |
| `config/crontab` entries | `container/setup`, except a release-check job if present (the updater checks releases) |
| `fix_file_props` | `container/setup` |
| apt `dist-upgrade` | `container/setup` (build time only) |

# Deliverables

* `container/build`, `container/setup`, `container/firstboot`, `container/README.md` (usage, requirements, outputs: 20 lines at most). Unit tests for `container/setup` and `container/firstboot` logic in `tests/test_container_setup.py` (pure functions: inventory-driven package lists, backup rotation, firmware version comparison).
* Part B changes listed above; tests in `tests/test_rest.py`.
* `CHANGELOG.md`: `System` (updater removed; settings moved to Admin page; Raspberry Pi OS install path removed, with the flash-only warning), `Developing` (container build script), `Web App` (Admin page).
* OKF: new section "Container image" in `okf/operations/development-and-testing.md` (how to build), updater removal in the pages named in B.6, step ticked in the plan.

# Tests

* `scripts/test` passes (with the new tests). `cd web && pnpm lint && pnpm build` passes.
* If Incus is available: `container/build --arch amd64` and `container/build --arch amd64 --debug` both succeed, including the built-in smoke test. Otherwise say so; step 04's CI runs them.

# Acceptance criteria

- [ ] No file references port 5001 or `amplipi.updater` except CHANGELOG history and the OKF's history pages.
- [ ] Admin page sets/clears the admin password, requests support, toggles persisted logs; routes need login when a password is set.
- [ ] Every `configure.py` task is accounted for in the inventory table in the PR.
- [ ] `scripts/configure.py`, `scripts/deploy`, `scripts/bootstrap_pi`, `scripts/first_boot_partitioning` and the rest of item 4's table are gone, and `rg -n 'configure\.py|bootstrap_pi|scripts/deploy|first_boot_partitioning'` finds them only in `CHANGELOG.md` history, the OKF's history and plan pages.
- [ ] `NEW_RELEASE.md` and the changelog entry warn that Raspberry Pi OS units must be flashed, not updated.
- [ ] Each unit gets its own SSH host keys, kept across container updates.
- [ ] `container/build` produces `amplipi-<version>-<arch>.tar.xz` and the `-debug` variant on request, each passing the smoke test.
- [ ] Production image contains no compilers or `-dev` packages; debug image contains `requirements-dev.txt` packages.

# Out of scope

Publishing (step 04); device passthrough, profiles and networking (the updater owns those, step 07); moving host config files (step 05).

[^configure]: scripts/configure.py
[^old-updater]: amplipi/updater/asgi.py
