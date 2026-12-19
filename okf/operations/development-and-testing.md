---
type: Playbook
title: Developing and testing AmpliPi
description: How to run the stack without hardware (mock modes), deploy to a real unit, which checks CI runs, and the code conventions contributors are expected to follow.
tags: [development, testing, ci]
sources:
  - id: developing
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/docs/DEVELOPING.md
    title: docs/DEVELOPING.md
  - id: test-script
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/scripts/test
    title: scripts/test
  - id: ci
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/.github/workflows/python-app.yml
    title: Python CI workflow
  - id: gh-773
    resource: https://github.com/micro-nova/AmpliPi/pull/773
    title: "PR #773: Use VSCode's python plugin to autoformat"
  - id: gh-744
    resource: https://github.com/micro-nova/AmpliPi/pull/744
    title: "PR #744: tweaks for continuous integration runs"
generated: { by: "claude-code/claude-sonnet-5-5", at: "2026-12-12T00:00:00Z" }
---

# Trigger

You want to change the backend, streams, web app or firmware.

# Steps

1. **No hardware?** `scripts/configure.py --python-deps` (optionally `--os-deps` for stream players), then `scripts/run_debug_webserver` (add `--mock-streams` if players are not installed; `--mock-ctrl` fakes the preamp). It runs uvicorn with `--reload` on port 5000 instead of 80. Mock levels, from lightest: mocked audio + controller (web/API/basic streams), mocked controller with a USB 7.1 card (real stream integration), real unit.[^developing]
2. **Real unit:** `scripts/deploy [USER@HOST]` (default `pi@amplipi.local`) builds and copies the working tree to `~/amplipi-dev` and installs dependencies (`--no-deps`, `--fw`, `--pw` flags). Node 22 is required for the web build; building *on* the Pi needs `NODE_OPTIONS=--max_old_space_size=768`. Or develop on the unit over SSH/VS Code remote ([docs/vscode_remote_dev.md](../../docs/vscode_remote_dev.md)).[^developing]
3. **Web app:** `scripts/run_debug_frontend` / `pnpm run dev` in [`web/`](../../web/readme.md) (Vite). See [web app](web-app.md).
4. **Before pushing:** `scripts/test` runs ruff, mypy, then pytest (the REST tests in their own process, since they share global state with the controller tests); live-stream tests (`-k _live`) need real audio sinks and are skipped in CI. `tests/test_tasks.py` starts a throwaway `redis-server` and an in-process Celery worker to check that `tasks.post.delay()` reaches its target; it uses the redis at `TEST_REDIS_URL` if set, else starts a local `redis-server`, and skips itself when that is missing or older than 6.2 (kombu's redis transport uses `ZRANGE BYSCORE`; on 6.0 the worker thread dies and Celery's `start_worker` waits forever, so the fixture bounds the worker start to 30s). CI runs on Ubuntu 22.04, whose apt redis is 6.0, so the `test-other` job runs a `redis:7` service container and sets `TEST_REDIS_URL`.[^test-script]

**CI runners.** Every job in `.github/workflows/` runs on our self-hosted runners (`runs-on: amplipi`) rather than GitHub-hosted ones, because the GitHub minutes ran out. The arm64 legs of `bins.yml` and `container.yml` are temporarily off (`matrix.arch != 'arm64'` in the job `if`) because we only have x64 runners; their runner entry is already `["amplipi", "ARM64"]` (`ARM64` is the label GitHub gives an arm64 self-hosted runner), so re-enabling them means registering such a runner and removing the arch test. While they are off, `release.yml` cannot finish: it requires `bin/arm64` and the arm64 container image. Every runner needs what the hosted images had (Python, Go, Node, LXC, `buildah`, QEMU), and the workflows were written against Ubuntu 22.04, 24.04 and 26.04 images. Not checked: no workflow has run on these runners yet.

# Conventions

* **2-space indentation** in Python (pycodestyle `--indent-size=2`, ignoring E126/E501/E722/E121) — a deliberate house style; PR #773 added editor autoformat for it.[^ci][^gh-773]
* Python is **3.11**, the version in Raspberry Pi OS Bookworm: CI (`actions/setup-python`), ruff's `target-version` and the `configure.py` minimum-version warning all use it. Run the tests on that version (the pinned requirements install unchanged on 3.11: `requirements.txt` is runtime only, `requirements-dev.txt` adds the test and lint tools for CI and `scripts/test`); the REST tests pass with `pytest -n 4`.[^ci]
* Types are checked by mypy; pydantic models in [`models.py`](../../amplipi/models.py) are the API contract. CI runs on PRs that touch the paths each workflow lists under `on.pull_request.paths` (see [`docs/DEVELOPING.md`](../../docs/DEVELOPING.md#ci-path-filters); `release.yml` ignores them): pycodestyle, ruff, mypy, `pip-audit` (known-vulnerable installed packages), REST tests and the remaining tests as separate parallel jobs on mock hardware (each ends with the `cancel-on-failure` composite action, so one failed job cancels the others; PRs from forks cannot cancel), ESLint for the web app, a CMake build of the firmware).[^ci]
* **ruff** (config in [`ruff.toml`](../../ruff.toml), not `pyproject.toml`, because `amplipi.utils.detect_version` scans that file for `version = "..."` and would read ruff's `target-version`) replaced pylint as the linter; it runs on `amplipi/`, `streams/` and `scripts/increment_auto_off.py`. It selects pyflakes (`F`) and the ruff ports of pylint's checks (`PL*`, plus `ARG` (unused arguments), `SIM118`, `UP032`, `UP034`, `PIE790`, `B018`, `C408`, `S113`). What did **not** port from pylint:
  * Checks that need type inference or importing code: `no-member` (E1101), `no-value-for-parameter` (E1120), `not-callable`, `unsubscriptable-object`, `import-error` (E0401), `no-name-in-module` (E0611). CI used to run `pylint -E` for exactly these; mypy only covers typed code. Lost coverage.
  * `abstract-method` (W0223), `arguments-renamed` (W0237), `attribute-defined-outside-init` (W0201), `protected-access` (W0212), `modified-iterating-list` (W4701) and `duplicate-code` (R0801) have no ruff equivalent (inferred from ruff's rule list). The first three and `duplicate-code` were disabled in the old `.pylintrc` anyway.
  * Disabled in both tools on purpose: size/complexity metrics, docstring and naming rules, `fixme`, `consider-using-with` and the other intentional patterns listed in the old `.pylintrc` (see git history).
  * The old `# pylint: disable` comments were removed; ruff's `PLC0415`, `PLW1508`, `F403` and `F841` exceptions use `# noqa`.
* PR template asks: tested? duplicates? docs/manual updated? CHANGELOG updated? tests added? Add your change to the "Future Release" section of [`CHANGELOG.md`](../../CHANGELOG.md) — the GitHub release notes are copied from it. `AGENTS.md` requires one line per material change in every PR, and changes are logged there rather than in an OKF log. In this fork the entries inherited from upstream sit under a heading linking the commit the fork branched at, and new entries go under "Future Release" above it. The release workflow moves the entries under the version heading ([releases](updates-and-releases.md)), so never edit version headings by hand. `tests/test_release.py` fails a PR that changes `CHANGELOG.md` below the newest version heading (it compares with `origin/main`, so the CI job fetches full history).
* Hardware/firmware tests (`preamp.py`, `peak_detect.py`; the `tests/README.md` mentions them but they live in [`hw/tests/`](../../hw/tests/)) and [`hw/BOARD_TESTS.md`](../../hw/BOARD_TESTS.md); CI cannot run them.[^gh-744]

# Container image

`sudo container/build [--arch amd64|arm64] [--debug] [--with-lms] [--out DIR]` builds `amplipi-<version>-<arch>[-debug].oci.tar` (an OCI image archive, image `amplipi[-debug]:<version>` with `/sbin/init` as entrypoint, with a `.sha256`) as step 03 of [the OS and container plan](os-and-container-plan.md); `container/README.md` lists the requirements. Built natively (no emulation) by root with `lxc` >= 5.0 (plain LXC, no Incus), `buildah`, and `root:100000:65536` in `/etc/subuid` and `/etc/subgid`; the web app must be built first (`web/dist/index.html`).

* **Base**: `buildah from debian:bookworm-slim` (Docker Hub's moving tag, pulled fresh each build, so builds are not reproducible; the pulled digest is recorded in the `base_image` label), then `apt-get dist-upgrade` and `systemd-sysv systemd-resolved dbus ca-certificates python3` (the slim image has no init); the root is copied out for the setup and smoke test. This replaced the `mmdebstrap` + `snapshot.debian.org` pin at the maintainer's request (2026-12-19); the plan's reproducibility argument (review G10) no longer holds. [`container/MIN_OS_VERSION`](../../container/MIN_OS_VERSION) is stored in the image as the `min_os_version` label.
* **Setup** runs in an unprivileged LXC build container (idmap 0-65535 to 100000-165535, `lxc.net.0.type = none` so it shares the build machine's network, `lxc.init.cmd = /bin/sleep infinity` so no service starts, the source bind-mounted read-only at `/opt/amplipi-src`): [`container/setup`](../../container/setup) (Python, standard library only, written fresh instead of reusing `scripts/configure.py`) creates the `pi` user, installs the packages of its `INVENTORY` (the map from `configure.py`'s `_os_deps` groups), the app in `/home/pi/amplipi` (also reachable as `/home/pi/amplipi-dev`, where `utils.get_folder()` looks for `streams/`), the venv, the stream binaries from `bin/<arch>/`, and system units grouped by `amplipi.target` (`amplipi`, `amplipi-tasks`, `amplipi-display`, `amplipi-audiodetector`, `amplipi-firstboot`). Production purges compilers and `-dev` packages and prunes the install directory (`web` keeps `dist`, `static` and `templates`, which `app.py` serves; `fw` keeps `fw/bin`), then checks `import amplipi.app`; `--debug` keeps everything and adds `requirements-dev.txt`; `--with-lms` adds Lyrion Music Server.
* **First boot**: [`container/firstboot`](../../container/firstboot) (`amplipi-firstboot.service`, every start) keeps SSH host keys in `/var/lib/amplipi/ssh`, backs the config directory up to `/var/lib/amplipi/backups/<old>-to-<new>` when the version changes (newest 3 kept), restores the backup named by `AMPLIPI_RESTORE_BACKUP` once (emptying the config directory but keeping the tmpfs mount points in it) (recorded in `/var/lib/amplipi/restored`), and flashes newer preamp firmware when `/dev/i2c-1` exists.
* **Smoke test** (both variants): the same rootfs boots under systemd with loopback only, `MOCK_CTRL`/`MOCK_STREAMS` set, and must answer `/healthcheck` with 200 within 180 s; it also checks that `lxc.environment` values reach the units through `PassEnvironment=`, that `/tmp` is a tmpfs and that no `__pycache__` appears under the install directory. Test files, SSH host keys and the machine id are then removed, and the root is baked into the OCI archive (labels `os`, `version`, `variant`, `base_image`, `min_os_version`, `lms`, `description`). Step 07's updater still expects `metadata.json` and a `rootfs/` tarball and needs adapting.
* **Unprivileged LXC does not start in a nested user namespace** such as a Claude sandbox (idmapped mounts and `sysfs` mounts are refused; seen 2026-12-13, LXC 6.0.6 inside an Incus container), so `CONTAINER_BUILD_PRIVILEGED=1` runs the build and smoke containers privileged there; it is a test seam, not for releases. `--shift-ids` (`container/shift-ids`) is the fallback for machines that cannot idmap mounts but can run unprivileged LXC. Tests of the pure logic are in `tests/test_container_setup.py`.
* **Starting the built image**: [`tests/test_container_image.py`](../../tests/test_container_image.py) unpacks the `.oci.tar` with `buildah`, boots it under privileged LXC (loopback only, mock hardware) and waits for `/healthcheck`. It runs only with `AMPLIPI_TEST_IMAGE=<archive>` as root with `buildah` and `lxc`, and skips itself when LXC cannot start. [`.github/workflows/container.yml`](../../.github/workflows/container.yml) builds the image (real web app) and runs this test after each build, on PRs that touch the app or `container/` and in the release; whether GitHub's runners can start LXC containers is unverified (not yet run there), so a PR tolerates the skip and the release fails on it.
* **Not covered yet**: Bluetooth (BlueZ needs the host's HCI socket), USB storage mounting (host), the RCA input detector's access to real sound devices (step 07 verifies them with hardware).

[^developing]: docs/DEVELOPING.md
[^test-script]: scripts/test
[^ci]: Python CI workflow
[^gh-773]: PR #773: Use VSCode's python plugin to autoformat
[^gh-744]: PR #744: tweaks for continuous integration runs
