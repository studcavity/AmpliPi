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
4. `scripts/configure.py`: delete `_update_service`, the `amplipi-updater` and `amplipi-updater-test` tasks in `_update_web`, the updater hint in `_start_restart_service`, and the "OLDER UPDATERS" message. Keep `--restart-updater`/`--reboot` as an accepted flag meaning "reboot at the end" (scripts and old releases pass it). On an existing Pi OS install, add a task that stops, disables and removes an `amplipi-updater` user service if present.
5. Fix the fresh-install crash: `install()` does `re.search(...).group(1)` on `_check_version` output, which is `None` when no AmpliPi API is running (every fresh system, including the container build). Treat "no running API" as "fresh install, no version gate". Add a test in `tests/test_configure.py` that fails without the fix.
6. Delete `amplipi/updater/` (including `static/`) and `scripts/run_debug_updater`; update `scripts/deploy`, docs and `NEW_RELEASE.md` mentions. Update `okf/architecture/runtime-architecture.md` and `okf/operations/updates-and-releases.md` (the updater section becomes "removed; see the plan").
7. Tests: move any updater tests to the new routes; add REST tests that the three routes require login when a password is set and behave as before.

# Part A: `container/build`

**Interface.** `container/build [--arch amd64|arm64] [--debug] [--source DIR] [--out DIR] [--keep]`, bash, `set -euo pipefail`, 2-space indent, `--help` text. Defaults: `--arch` = host architecture, `--source` = the repo root, `--out` = `./build/container`. It must be run on a machine whose architecture matches `--arch` (no emulation); it exits with a clear error otherwise. It needs `incus` installed and initialised (`incus info` succeeds) and checks that first.

**Source.** For releases, `--source` points at the extracted release tree (which contains `web/dist`, `bin/<arch>`, `fw/bin`). For dev builds from a checkout the script fails if `web/dist/index.html` is missing, telling the user to build the web app first.

**Steps** (each echoed; on any failure the builder instance is deleted unless `--keep`):

1. `incus launch images:debian/12/<arch> amplipi-build-<random>`; wait until `incus exec ... -- systemctl is-system-running --wait` returns `running` or `degraded`, and until DNS resolves `deb.debian.org`.
2. Create user `pi` (uid 1000, groups `sudo,audio,i2c,spi,gpio,dialout`, creating missing groups) with passwordless sudo (configure.py uses `sudo`), and enable linger (`loginctl enable-linger pi`) so user services start at boot.
3. Copy the source to `/home/pi/amplipi-dev` (`incus file push -r`; exclude `.git`, `node_modules`, `venv`, `build`), owned by `pi`.
4. As `pi`: `python3 scripts/configure.py --os-deps --python-deps --web --display --audiodetector --ci-mode`. Do **not** pass `--firmware` (no preamp at build time) or `--password` (the updater sets the password, step 07). **Verify** what `ci_mode` skips: services must be created and enabled but not started; if `ci_mode` skips enabling, enable the units explicitly here.
5. Add to the web, display and audiodetector user units `EnvironmentFile=-/etc/amplipi/amplipi.env` (change the unit templates in `configure.py`, not by editing files in the image), so the host can pass `MOCK_CTRL`/`MOCK_STREAMS` (step 07 writes the file). Create `/etc/amplipi/` (root-owned, mode 755).
6. Add a system oneshot unit `amplipi-firmware.service` (before the web unit) that runs the firmware step of `configure.py` when the preamp is present. **Verify** that `_update_firmware` is a no-op when the flashed version is current; if not, make it so with a test. Without hardware it must exit 0.
7. Container-specific trims, both variants: mask units that cannot work in an unprivileged container or belong to the host (`udisks2`, `systemd-timesyncd`, `ModemManager` if present); set the hostname to `amplipi`; keep journald `Storage=volatile`.
8. **Production only**: purge build-only packages (every `*-dev` package `_os_deps` installs, `gcc`, `make`, `git`, `autotools-dev`, `automake`, `libtool`, `m4`), then `apt-get autoremove --purge`, `apt-get clean`, remove `/var/lib/apt/lists/*`, `/usr/share/doc`, `/usr/share/man`, pip caches, and in `/home/pi/amplipi-dev`: `tests`, `docs`, `hw`, `fw` except `fw/bin`, `web` except `web/dist`, `.github`. **Verify** after purging that `python -c 'import amplipi.app'` works in the venv and the web unit starts (a purged runtime library is the likely failure).
9. **Debug only**: install `requirements-dev.txt` into the venv and keep everything.
10. Stop the instance, `incus publish <instance> --alias amplipi-build/<version>-<arch>[-debug] --compression xz` with properties `os=amplipi`, `version=<version from pyproject.toml>`, `architecture=<arch>`, `variant=production|debug`, `description="AmpliPi <version> (<variant>, <arch>)"`.
11. `incus image export` to `--out`, rename the unified tarball to `amplipi-<version>-<arch>[-debug].tar.xz`, write its SHA-256 to `<name>.sha256`, delete the published image and the instance (unless `--keep`).
12. Smoke test before exporting (both variants): start a throwaway instance from the published image with `/etc/amplipi/amplipi.env` containing `MOCK_CTRL=true` and `MOCK_STREAMS=true`, wait up to 180 s for `curl -fsS http://<instance IP>/healthcheck` to return 200, then delete it. Fail the build otherwise.

Print the image size at the end. Target (not a gate): production under 400 MB compressed; report the number in the PR.

**Known gaps to record in the PR, not solve here:** Bluetooth (BlueZ needs the host's HCI socket; unprivileged containers cannot normally use it), USB storage mounting (moves to the host, step 05/07), and RCA input detection's access to sound devices (verified with real devices in step 07).

# Deliverables

* `container/build`, `container/README.md` (usage, requirements, outputs: 20 lines at most).
* Part B changes listed above; tests in `tests/test_rest.py`, `tests/test_configure.py`.
* `CHANGELOG.md`: `System` (updater removed; settings moved to Admin page), `Developing` (container build script), `Web App` (Admin page).
* OKF: new section "Container image" in `okf/operations/development-and-testing.md` (how to build), updater removal in the pages named in B.6, step ticked in the plan.

# Tests

* `scripts/test` passes (with the new tests). `cd web && pnpm lint && pnpm build` passes.
* If Incus is available: `container/build --arch amd64` and `container/build --arch amd64 --debug` both succeed, including the built-in smoke test. Otherwise say so; step 04's CI runs them.

# Acceptance criteria

- [ ] No file references port 5001 or `amplipi.updater` except CHANGELOG history and the OKF's history pages.
- [ ] Admin page sets/clears the admin password, requests support, toggles persisted logs; routes need login when a password is set.
- [ ] `configure.py` no longer crashes on a fresh system (test proves it).
- [ ] `container/build` produces `amplipi-<version>-<arch>.tar.xz` and the `-debug` variant on request, each passing the smoke test.
- [ ] Production image contains no compilers or `-dev` packages; debug image contains `requirements-dev.txt` packages.

# Out of scope

Publishing (step 04); device passthrough, profiles and networking (the updater owns those, step 07); moving host config files (step 05).

[^configure]: scripts/configure.py
[^old-updater]: amplipi/updater/asgi.py
