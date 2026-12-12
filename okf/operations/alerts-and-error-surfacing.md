---
type: Architecture
title: Alerts and error surfacing
description: How backend problems become persistent, dismissible alerts in the web app, including the weekly de-duplication rule and the web-app version warning.
tags: [alerts, ui, reliability]
sources:
  - id: utils
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/amplipi/utils.py
    title: amplipi/utils.py (alert helpers)
  - id: models
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/amplipi/models.py
    title: amplipi/models.py (Alert)
  - id: gh-1091
    resource: https://github.com/micro-nova/AmpliPi/pull/1091
    title: "PR #1091: Error Surfacing"
  - id: gh-1086
    resource: https://github.com/micro-nova/AmpliPi/pull/1086
    title: "PR #1086: VersionWarning"
generated: { by: "claude-code/claude-sonnet-5-5", at: "2026-12-12T00:00:00Z" }
---

Introduced in PR #1091 ("surface backend errors to users better", May 2026), alerts are the channel for faults users can act on but that never raise an HTTP error — chiefly [I2C/preamp failures](../hardware/preamp-firmware-and-i2c.md).[^gh-1091]

* Any backend module calls `utils.add_alert(message, severity)`; the helpers live in [`utils.py`](../../amplipi/utils.py) (not `ctrl.py`) because many modules need them. Alerts are saved to a file, listed in `GET /api/info` and hidden per-alert via `PATCH /api/info/alerts/hide`.[^utils]
* The `Alert` model ([`models.py`](../../amplipi/models.py)) has `severity` (warning/error/info/success, mirroring MUI Alert), `hidden`, and `timestamp`. An alert **expires after one week** so a still-present fault re-raises weekly instead of nagging constantly; a duplicate message while one exists is not stacked.[^models]
* The web app shows a global **alert bar** (commit "Add global alert bar", Feb 2026). A related PR (#1086) adds a **version warning**: if a browser tab or app has a cached older web build while the backend was upgraded, users see a banner telling them to reload/clear cache — the response to post-update "odd behaviour" reports.[^gh-1086]

[^gh-1091]: PR #1091: Error Surfacing
[^utils]: amplipi/utils.py (alert helpers)
[^models]: amplipi/models.py (Alert)
[^gh-1086]: PR #1086: VersionWarning
