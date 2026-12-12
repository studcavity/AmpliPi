---
type: Reference
title: Logging, disk usage and SD-card wear
description: Why logs live in RAM, the disk-full incident that shaped it, the opt-in log persistence setting, and open filesystem-related issues.
tags: [logging, storage, reliability]
sources:
  - id: forum-128
    resource: https://amplipi.discourse.group/t/128
    title: "Forum: Log fills the 25G of /dev/root killing the sound play"
  - id: changelog
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/CHANGELOG.md
    title: CHANGELOG.md
  - id: gh-828
    resource: https://github.com/micro-nova/AmpliPi/pull/828
    title: "PR #828: Log Persistence"
  - id: gh-352
    resource: https://github.com/micro-nova/AmpliPi/issues/352
    title: "Issue #352: Internet radio streams dying - read-only file system"
  - id: gh-218
    resource: https://github.com/micro-nova/AmpliPi/issues/218
    title: "Issue #218: Web UI returning 500 after a few days idle"
  - id: updater
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/amplipi/updater/asgi.py
    title: amplipi/updater/asgi.py
generated: { by: "claude-code/claude-sonnet-5-5", at: "2026-12-12T00:00:00Z" }
---

**Default: volatile.** Since 0.1.9 ("only log to RAM, drastically reducing disk writes") journald is configured `Storage=volatile` with a small cap and per-stream config/metadata directories are `tmpfs`. The motivation was twofold: flash wear on the Compute Module's eMMC, and an incident in Aug 2022 where uvicorn access logs (a `GET /api` every 2 s from each open client) grew to ~25 GB, filled the root filesystem and silenced all audio while the UI still looked fine; only `/api/announce` kept working, which made it confusing to diagnose. The maintainers' fix: journald `Storage=volatile`, `RuntimeMaxUse=64M`, restart journald, vacuum; and they said an install-script check for older units was still to be added.[^forum-128][^changelog]

**Opt-in persistence.** Debugging intermittent faults requires logs to survive reboot, so Admin Settings (formerly in the Updater, 0.4.5) has a toggle to persist logs; the updater service has helpers that validate/rewrite the logging and journald configuration ([`updater/asgi.py`](../../amplipi/updater/asgi.py)). Logs are also persisted automatically during and a short time after an update (0.4.6).[^gh-828][^updater]

# Open or unexplained reliability reports

* **Filesystem flips to read-only after days of uptime** (issues #218 and #352). Symptoms: internet-radio playback dies while the UI still shows "playing" (`runvlc.py` cannot open its log file), SSH/web UI hang, and the REST API still answers GETs but returns HTTP 500 to POSTs because the background config save fails. #218 (opened Nov 2021, a 3–7-day repro) was closed Apr 2022 by hardening `runvlc.py` (restart the whole VLC instance on failure) plus a Raspberry Pi **kernel/firmware upgrade added to the update process** (PRs #317, #297). Maintainers said the read-only trigger is "still not fully understood"; the reporter saw it again in 2023 and #352 remains open.[^gh-218][^gh-352]
* A daily config backup cron (`scripts/backup_config.sh`) exists; separately issue #323 reports "all configuration and settings erased".

[^forum-128]: Forum: Log fills the 25G of /dev/root killing the sound play
[^changelog]: CHANGELOG.md
[^gh-828]: PR #828: Log Persistence
[^updater]: amplipi/updater/asgi.py
[^gh-218]: Issue #218: Web UI returning 500 after a few days idle
[^gh-352]: Issue #352: Internet radio streams dying - read-only file system
