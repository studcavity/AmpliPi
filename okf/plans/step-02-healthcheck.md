---
type: Playbook
title: "Step 02: AmpliPi /healthcheck endpoint"
description: Specification for an unauthenticated /healthcheck route in the AmpliPi app that reports critical and informational checks and returns 200 or 503, with tests.
tags: [plan, healthcheck, api]
status: draft
sources:
  - id: app
    resource: https://github.com/studcavity/AmpliPi/blob/main/amplipi/app.py
    title: amplipi/app.py
  - id: ctrl
    resource: https://github.com/studcavity/AmpliPi/blob/main/amplipi/ctrl.py
    title: amplipi/ctrl.py
generated: { by: "claude-code/claude-opus-5-5", at: "2026-12-13T00:00:00Z" }
---

Adds `GET /healthcheck` to the AmpliPi web app. The host's `amplipi-updater` (step 07) polls it every 30 s to decide restarts and rollbacks, so it must be fast, must never write to flash, and must only fail for problems a restart or rollback could fix. Part of [the OS and container plan](../operations/os-and-container-plan.md).

# Context

* Depends on: nothing. Branch slug: `02-healthcheck`. Commit type: `feat:`.
* Testable fully without hardware (mock controller).

# Read first

* `amplipi/app.py`: the `/debug` route (around line 640) is registered on `app` directly and has no auth; the `api` router (line ~157) carries the `CookieOrParamAPIKey` dependency, so anything on it needs login. The website is mounted at `/` at the end of the file (`app.mount('/', ...)`); a route registered after that mount is shadowed, so register the new route next to `/debug`.[^app]
* `amplipi/ctrl.py`: `Api` (the controller), `reinit`, `save` (line ~452), `_mock_hw`, `streams`, `_rt` (either `rt.Mock` or `rt.Rpi`). There is no controller lock today (see the TODOs near line 1332).[^ctrl]
* `amplipi/rt.py`: `Rpi.read_versions()` and `Mock.read_versions()`.
* `amplipi/models.py`: `AppSettings`, `DebugResponse` (pattern for a small response model).
* `tests/test_rest.py` (fixtures `client` and `clientnm`), `tests/test_auth.py` (how tests set a password), `scripts/test`, `scripts/check_api_spec`, `scripts/create_spec`.

# Design

**Route.** `@app.get('/healthcheck', tags=['status'])`, placed directly after `/debug`, no auth dependency. Returns `models.HealthCheck` and sets the HTTP status: 200 when every critical check passes, 503 otherwise.

**Models** (add to `amplipi/models.py`, 2-space indentation):

```python
class HealthCheckItem(BaseModel):
  ok: bool
  critical: bool
  detail: str = ''

class HealthCheck(BaseModel):
  status: str            # 'ok' | 'degraded' | 'failing'
  version: str           # same value /api/info reports
  uptime_s: float        # seconds since the controller was (re)initialised
  checks: Dict[str, HealthCheckItem]
```

`status` is `failing` if any critical check fails, `degraded` if only non-critical checks fail, else `ok`.

**Checks.** Each runs with its own timeout (2 s) in a `concurrent.futures.ThreadPoolExecutor` owned by the module, so one hung check cannot hang the endpoint; a timeout counts as a failure with `detail='timeout'`. The whole response must return within 5 s.

| Name | Critical | Passes when |
|---|---|---|
| `controller` | yes | `get_ctrl().get_state()` returns without raising within the timeout. |
| `preamps` | yes, but only when `not ctrl._mock_hw` (in mock mode report `ok=True, detail='mock'`) | `ctrl._rt.read_versions()` returns at least one entry within the timeout. |
| `config` | yes | The directory of `settings.config_file` exists and `os.access(dir, os.W_OK)` is true, `os.statvfs` shows at least 1 MiB free, **and** the last config save did not fail (see below). **Must not write a file**: this runs every 30 s and the goal is no flash writes. |
| `streams` | no | Always reports; `detail` lists streams whose state is an error, as `"<id>:<state>"`, comma separated. `ok=False` if any are in error. Never critical, so a broken stream login cannot cause restart loops. Read the attribute that holds a stream's state (**verify** its name in `amplipi/streams/base_streams.py`); use `getattr(stream, '<name>', None)` so a stream type without it is skipped. |

**Last save result.** In `Api.save()` record the outcome: set `self._last_save_error: Optional[str]` to `None` on success, or to `str(exc)` when saving raises (catch, record, then re-raise so current behaviour is unchanged). Initialise it to `None` in `reinit`. The `config` check fails when it is not `None`.

**Uptime.** Record `time.monotonic()` in `reinit` as `self._init_time`.

**No side effects.** The endpoint must not change state, write files, or log at INFO on success (it is polled every 30 s; log failures at WARNING, at most once per check per minute).

# Deliverables

* `amplipi/app.py`: the route.
* `amplipi/models.py`: the two models.
* `amplipi/ctrl.py`: `_last_save_error`, `_init_time`.
* `docs/amplipi_api.yaml`: regenerated with `scripts/create_spec` so `scripts/check_api_spec` passes.
* `tests/test_rest.py`: tests below.
* `CHANGELOG.md` under `# Future Release`, group `API`: one line.
* OKF: add `/healthcheck` to `okf/architecture/state-and-api.md` (what it checks, 200/503, no auth) and tick step 02 in the plan.

# Tests

Add to `tests/test_rest.py`:

1. `test_healthcheck_ok(client)`: 200, `status == 'ok'`, keys `controller`, `preamps`, `config`, `streams` present, `preamps.detail == 'mock'`.
2. `test_healthcheck_no_auth`: set an admin password the way `tests/test_auth.py` does, then `GET /healthcheck` without credentials returns 200 (not a redirect to login). Unset the password afterwards.
3. `test_healthcheck_critical_failure(client, monkeypatch)`: make `get_state` raise; expect 503 and `status == 'failing'`.
4. `test_healthcheck_timeout(client, monkeypatch)`: make `get_state` sleep 3 s; expect 503 within 5 s and `detail == 'timeout'`.
5. `test_healthcheck_save_error(client, monkeypatch)`: set `_last_save_error`; expect 503 and the `config` check failing.
6. `test_healthcheck_stream_error_is_not_critical(client, monkeypatch)`: put one stream in an error state; expect 200 and `status == 'degraded'`.
7. `test_healthcheck_no_writes(client, tmp_path)`: the config directory's file list and mtimes are unchanged after 3 calls.

Run `scripts/test` (ruff, mypy, pytest) and `scripts/check_api_spec`.

# Acceptance criteria

- [ ] `GET /healthcheck` returns 200 with the schema above on a mock system, without login even when a password is set.
- [ ] Any critical failure or timeout gives 503 within 5 s; non-critical failures give 200 `degraded`.
- [ ] The endpoint writes nothing to disk.
- [ ] `scripts/test` and `scripts/check_api_spec` pass.
- [ ] CHANGELOG and OKF updated in the same commit.

# Out of scope

The updater's own `/healthcheck` (step 07). Checking the updater, Incus or the host from inside the container.

[^app]: amplipi/app.py
[^ctrl]: amplipi/ctrl.py
