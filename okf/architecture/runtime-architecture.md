---
type: Architecture
title: Runtime architecture on the appliance
description: The long-running processes, ports, storage locations and scheduled jobs that make up a running AmpliPi unit, with pointers to the code that defines each.
tags: [architecture, services, storage]
sources:
  - id: configure
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/scripts/configure.py
    title: scripts/configure.py (installer; defines the systemd units)
  - id: crontab
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/config/crontab
    title: config/crontab
  - id: asgi
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/amplipi/asgi.py
    title: amplipi/asgi.py
  - id: changelog
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/CHANGELOG.md
    title: CHANGELOG.md
  - id: gh-116
    resource: https://github.com/micro-nova/AmpliPi/pull/116
    title: "PR #116: Migrate webapp to fastapi framework"
generated: { by: "claude-code/claude-sonnet-5-5", at: "2026-12-12T00:00:00Z" }
---

An AmpliPi is a handful of cooperating processes managed as **systemd services** that [`scripts/configure.py`](../../scripts/configure.py) creates and starts. That script is the authority on what exists; this page explains why the pieces are shaped the way they are.

# Processes

| Service | Entry point | Role |
|---|---|---|
| main web/API | [`amplipi/asgi.py`](../../amplipi/asgi.py) → [`app.py`](../../amplipi/app.py) | FastAPI app (uvicorn) on **port 80** via `authbind` so it need not run as root; serves REST API, OpenAPI docs and the built React app. Also spawns a separate process that advertises the service over zeroconf/mDNS ([`zeroconf.py`](../../amplipi/zeroconf.py)) so the unit can be found by mDNS (service `_amplipi._tcp`; the URL is built from the machine's hostname, `<hostname>.local`, which ships as `amplipi`).[^configure][^asgi] |
| updater | [`amplipi/updater/`](../../amplipi/updater/asgi.py) | A **separate, deliberately tiny** web app on **port 5001**. Its separation from the main app (an inference from the structure, not a stated rationale) means an upgrade can proceed while the main app is stopped; it serves `/update`, uploads/downloads releases, streams install progress over SSE and also hosts admin settings (password, log persistence, support tunnel).[^configure] |
| display | [`amplipi/display/`](../../amplipi/display/README.md) | Front-panel status (E-Ink or TFT). It is a client of the public HTTP API (`requests` in `display/common.py`), not part of the controller.|
| audiodetector | [`amplipi/audiodetector/audiodetector.c`](../../amplipi/audiodetector/audiodetector.c) | C program reading the preamp's peak-detect ADC (MCP3008 over `/dev/spidev1.1`) and, only when it changes, writing a one-byte audio-present status (one bit per input channel) to a file. |
| per-stream players | [`streams/`](../../streams/) and external programs | Each running stream is one or more child processes (VLC, shairport-sync, go-librespot, pianobar, squeezelite, ...). See [stream lifecycle](../streams/stream-lifecycle.md). |
| cron jobs | [`config/crontab`](../../config/crontab) | Daily release check (with random jitter to spare GitHub), internet check every 5 min, daily config backup, nightly restart of LMS client streams.[^crontab] |

# State and storage

* The whole system state is one pydantic `Status` document ([`models.py`](../../amplipi/models.py)) held in memory by [`ctrl.Api`](../../amplipi/ctrl.py) and persisted as JSON under `~/.config/amplipi` ([`defaults.USER_CONFIG_DIR`](../../amplipi/defaults.py)). Saves are debounced (5 s after the last change when running as the server) and the previous good file is kept as a backup; if the config is corrupt the controller falls back to the backup and then to defaults (this is what the `*_config` cases in [`tests/test_ctrl.py`](../../tests/test_ctrl.py) exercise).
* **Logs and per-stream scratch files live in RAM.** `configure.py` adds `tmpfs` mounts (100 MB) for the per-source config/metadata directory and generated web files (the container image does the same with mount units, and also mounts `/tmp` as a 64 MB tmpfs with `PYTHONPYCACHEPREFIX=/tmp/pycache` so bytecode never reaches flash: see [development and testing](../operations/development-and-testing.md#container-image)). Since 0.1.9 logs go to RAM only to drastically reduce SD-card writes; persistence is an opt-in setting. Background and incidents: [logging and storage](../operations/logging-and-storage.md).[^configure][^changelog]
* Marker files in the config dir record flags for non-Python consumers: `is_streamer` is written by `ctrl.Api` at startup (comment: "helps the updater make good decisions"), and `lms_mode` is read by `configure.py` (to enable/disable the Lyrion service) and `scripts/edit_media_directories.py`. The display reads the streamer flag from the API (`info.is_streamer`) instead.

# Why FastAPI

The app was moved to FastAPI + pydantic in 2021 (PR #116) so that the OpenAPI spec is *generated from the models and endpoint docstrings* rather than hand-maintained YAML; `scripts/create_spec` regenerates [`docs/amplipi_api.yaml`](../../docs/amplipi_api.yaml) and release checklists require it.[^gh-116] Treat `models.py` + `app.py` as the API's source of truth. See [state and API](state-and-api.md).

[^configure]: scripts/configure.py (installer; defines the systemd units)
[^asgi]: amplipi/asgi.py
[^crontab]: config/crontab
[^changelog]: CHANGELOG.md
[^gh-116]: PR #116: Migrate webapp to fastapi framework
