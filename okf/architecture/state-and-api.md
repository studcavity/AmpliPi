---
type: Architecture
title: Controller state, REST API and authentication
description: How the in-memory Status document, the ctrl.Api controller, the FastAPI routes, change notification and API authentication fit together, and the behaviours that are easy to get wrong.
tags: [architecture, api, auth]
sources:
  - id: ctrl
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/amplipi/ctrl.py
    title: amplipi/ctrl.py
  - id: app
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/amplipi/app.py
    title: amplipi/app.py
  - id: auth
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/amplipi/auth.py
    title: amplipi/auth.py
  - id: migrations
    resource: https://github.com/studcavity/AmpliPi/blob/main/amplipi/migrations.py
    title: amplipi/migrations.py
  - id: gh-518
    resource: https://github.com/micro-nova/AmpliPi/pull/518
    title: "PR #518: Password CRUD; authenticated main UI"
  - id: changelog
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/CHANGELOG.md
    title: CHANGELOG.md
  - id: forum-304
    resource: https://amplipi.discourse.group/t/304
    title: "Forum: Announce endpoint zone specific"
generated: { by: "claude-code/claude-sonnet-5-5", at: "2026-12-12T00:00:00Z" }
---

# Layering

`app.py` (routes) → `ctrl.Api` (all business logic, one instance per process) → `rt` (hardware runtime: `rt.Rpi` talks I2C to the preamps; `rt.Mock` fakes it) and `streams` (process management). Routes are thin: they call a method on `Api`, which returns an `ApiResponse`/model, and the `@save_on_success` decorator schedules persistence. See [`ctrl.py`](../../amplipi/ctrl.py) and [`app.py`](../../amplipi/app.py).[^ctrl][^app]

# Behaviours worth knowing

* **Everything is a PATCH of partial state.** `*Update` models have all-optional fields; `Api.set_zone/set_source/set_group` apply only what is present. Group volume/mute/source are *derived* from member zones, not stored independently.
* **Two volume representations.** `vol` is dB (−80…0) and `vol_f` is a 0.0–1.0 float added in 0.1.8; each zone also has `vol_min`/`vol_max` limits so a room cannot be blasted. Groups additionally expose `vol_delta`. Upper/lower bounds and conversions live in [`models.py`](../../amplipi/models.py) and `utils.vol_*`. 0.4.12 changed source/group volume so relative zone positions are preserved at the min/max ends.[^changelog]
* **Change notification.** The bundled web app *polls* `GET /api` (see [web app](../operations/web-app.md)). Server-side, `ctrl.Api` calls a `change_notifier` after each change, which `app.py` fans out to per-subscriber queues for an SSE `/api/subscribe` endpoint; that route is commented out with a TODO to document it before enabling.
* **Presets and announcements are the same machinery.** [`Api.announce`](../../amplipi/ctrl.py) builds a temporary file-player stream and a temporary preset, loads it, waits for the stream to finish, then reloads a hidden "last state" preset (`LAST_PRESET_ID = 9999`). Zones sharing the announcement source but not targeted are muted for the duration.[^ctrl] An early-0.2.x regression made zone-targeted announcements play on extra zones; it was introduced by PR #445 and fixed in 0.3.0.[^forum-304]
* **Special ids.** Aux stream id 995, last-preset 9999, mute-all 10000 ([`defaults.py`](../../amplipi/defaults.py)); RCA inputs are modelled as streams (0.2.0). Default sources are "Output 1–4".

* **`GET /healthcheck`** (registered on `app` next to `/debug`, so no login) returns `models.HealthCheck` with status 200 when every critical check passes and 503 otherwise; `status` is `ok`, `degraded` (only non-critical failures) or `failing`. Critical: `controller` (`get_state()` works), `hardware` (with `AMPLIPI_EXPECT_HW=true`, the app must not be in mock mode or have a mocked preamp bus), `config` (directory writable, at least 1 MiB free, last `save()` did not fail; it never writes). Non-critical: `preamps` (age of `_Preamps.last_ok`, no I2C traffic; `mock` in mock mode) and `streams` (streams whose `state` is `error` or `failed`; no stream sets one today). Each check runs on its own single-thread worker with a 2 s timeout, so a hung check holds one thread, not one per request. `Api.save()` still swallows errors but records them in `_last_save_error`; `Api._init_time` gives `uptime_s`. Part of [the OS and container plan](../operations/os-and-container-plan.md).[^app][^ctrl]

# Config schema versions and migrations

The saved config (`house.json`) and any config posted to `/api/load` are raw JSON of any past release. [`migrations.migrate`](../../amplipi/migrations.py) upgrades it, as a plain dict, to `models.CONFIG_VERSION` (2) *before* pydantic parses it, so an old config is never rejected and replaced by the defaults. `MIGRATIONS[n]` upgrades version *n* to *n + 1*; to change the format, bump `CONFIG_VERSION`, add a step and add the previous release's example config to `tests/configs`. A config from a newer release (a downgrade) is loaded as is, never rewritten.

* **Version 1 is every pre-versioning config** (0.1.x to 0.4.x all say `"version": 1` or omit it), so the 1 to 2 step detects what is missing instead of trusting the version. It holds the source fixup that used to be in `Api.__init__`: keep exactly 4 sequentially numbered sources.
* The controller backs the original file up as `house.json.v<old version>` before the first save of a migrated config (`save()` itself only keeps the last good copy as `.bak`). A config file that cannot be loaded (invalid JSON or a failing migration) is copied to `house.json.invalid` before it is replaced by the backup or the defaults.
* Fixups that depend on the hardware stay in `Api.__init__`, so they also repair a config moved between unit types (a streamer's config has no RCA streams): zone detection, the Mute All preset zones, adding missing RCA streams (not on a streamer, keeping the old source name if it was renamed) and the aux stream, building the streams and the bluetooth/FM stream availability.
* `Status.version` defaults to 1 on purpose: an uploaded config that omits it is treated as unstamped and migrated. `defaults.default_config` stamps the current version.

# Authentication

Auth is optional and **off until a password is set**. `auth.py` stores argon2 password hashes and per-user API keys; requests authenticate with the `amplipi-session` cookie (browser login page) or an `api-key` query parameter (for apps/integrations).[^auth] It arrived in PR #518 ("Password CRUD; authenticated main UI") together with an updater password page.[^gh-518] The updater and display service read the same credentials, which is why 0.4.1 had to fix "updates / display on systems with an API password set".[^changelog] Both the cookie and the query-parameter key are secrets sent over plain HTTP; they are listed as exceptions to [the LAN security ground rule](network-security.md), which new endpoints follow.

# Spec generation

[`docs/amplipi_api.yaml`](../../docs/amplipi_api.yaml) is generated by `scripts/create_spec`; run it before every release ([updates and releases](../operations/updates-and-releases.md)). Endpoints each need static request/response examples (a test enforces that). Model examples live in each model's `model_config = ConfigDict(json_schema_extra={'x_examples': ...})` (not `examples`: FastAPI validates component-schema `examples` as a list); `app.py` copies them onto the request and response bodies as OpenAPI `examples`, walking the routers with `api_routes()` because FastAPI wraps included routers in `_IncludedRouter`. Models use pydantic 2: an `Optional` field needs an explicit `None` default (shared `fields.*` go through `optional()`).

[^ctrl]: amplipi/ctrl.py
[^app]: amplipi/app.py
[^changelog]: CHANGELOG.md
[^forum-304]: Forum: Announce endpoint zone specific
[^auth]: amplipi/auth.py
[^gh-518]: PR #518: Password CRUD; authenticated main UI
