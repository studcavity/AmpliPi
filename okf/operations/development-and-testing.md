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

[^developing]: docs/DEVELOPING.md
[^test-script]: scripts/test
[^ci]: Python CI workflow
[^gh-773]: PR #773: Use VSCode's python plugin to autoformat
[^gh-744]: PR #744: tweaks for continuous integration runs
