---
type: Reference
title: Design decisions and their rationale
description: Why major architectural choices were made (FastAPI, RAM logs, separate updater, trunk-based releases, LMS/AirPlay approaches, 64-bit move), traced to the upstream PRs, issues and forum answers where maintainers explained them.
tags: [history, decisions, rationale]
sources:
  - id: gh-116
    resource: https://github.com/micro-nova/AmpliPi/pull/116
    title: "PR #116: Migrate webapp to fastapi framework"
  - id: gh-559
    resource: https://github.com/micro-nova/AmpliPi/pull/559
    title: "PR #559: trunk based development"
  - id: gh-492
    resource: https://github.com/micro-nova/AmpliPi/pull/492
    title: "PR #492: initial boot partitioning script"
  - id: gh-731
    resource: https://github.com/micro-nova/AmpliPi/pull/731
    title: "PR #731: support tunnel MVP"
  - id: forum-128
    resource: https://amplipi.discourse.group/t/128
    title: "Forum: Log fills the 25G of /dev/root"
  - id: forum-301
    resource: https://amplipi.discourse.group/t/301
    title: "Forum: CM4/CM5 and AirPlay 2"
  - id: forum-318
    resource: https://amplipi.discourse.group/t/318
    title: "Forum: Introducing our 0.4 series"
  - id: gh-1106
    resource: https://github.com/micro-nova/AmpliPi/pull/1106
    title: "PR #1106: Raspbian trixie / A:B"
  - id: gh-1086
    resource: https://github.com/micro-nova/AmpliPi/pull/1086
    title: "PR #1086: VersionWarning"
generated: { by: "claude-code/claude-sonnet-5-5", at: "2026-12-12T00:00:00Z" }
---

| Decision | Rationale and source |
|---|---|
| **FastAPI + pydantic, spec generated from code** (2021) | One source of truth for validation, docs and examples; replaced a hand-written YAML spec. Checklist in PR #116 covers models for Zone/Group/Source/Stream/Preset, generated OpenAPI, static examples, and a test that every path has example request/response.[^gh-116] |
| **Updater is a separate tiny service** | Inferred from the code structure (not stated in a source): it can replace a broken main app, and it also hosts the support/password/log settings (copies of these now also live in the main app and its Settings > Admin page, since step 03 of the OS plan; the updater and its copies go in step 10). See [releases](../operations/updates-and-releases.md). |
| **RAM logs and tmpfs by default** | Flash wear and the 25 GB log-fill incident ([logging](../operations/logging-and-storage.md)).[^forum-128] |
| **Initial-boot partitioning script** (Aug 2023) | New images grow/partition storage on first boot by acting as `init` once (adapted from raspi-config's `init_resize.sh`), laying groundwork for a separate data partition; a future `amplipi-scripts` package was floated.[^gh-492] |
| **Trunk-based releases, built JS only on tagged commits** (Dec 2023) | Avoid merging compiled JavaScript into `main`; simpler than release branches.[^gh-559] |
| **Remote support tunnel is opt-in** (2024) | MicroNova's `support_tunnel` runs only when the user requests a session from the updater (now also from the app's Admin page, and only once a support service URL is saved); cron jobs reap expired sessions and check for remote launches. The PR describes it as an interface to *request* a tunnel plus two cron cleanup/check commands; the README separately states the system is privacy-centric ([overview](../overview/amplipi-system.md)).[^gh-731] |
| **Home Assistant as media player; file player behind `/api/play`** (0.4) | Make AmpliPi a first-class HA entity and scriptable without stream setup.[^forum-318] |
| **AirPlay 2: containerize, via 64-bit OS** | One shairport-sync AirPlay 2 per IP forces a single stream; containers need ALSA output from container, which hit a bug fixed only in newer, 64-bit-only Raspberry Pi OS releases. Plan stated Mar 2024: ship 64-bit support and an update path first; multiple AirPlay 2 later. Newer Compute Modules would add performance but were "not required".[^forum-301] Related open work: PR #1106 moves to 64-bit trixie with A/B images; its text does not mention AirPlay, so treat the link to multiple AirPlay 2 as unconfirmed.[^gh-1106] |
| **Planned: Alpine A/B host, AmpliPi in an LXC container, Go updater** (2026-12, not yet implemented) | Minimal flash writes, safe whole-OS rollback via tryboot, an updater that survives broken OS updates; plain LXC over Incus for size and no one-way database; RFC 9421 signed requests for control endpoints because a LAN appliance cannot have TLS ([ground rule](../architecture/network-security.md)); full decisions and rejected alternatives (Incus, Podman, whole-root overlay, btrfs, f2fs, LVM) in [the plan](../operations/os-and-container-plan.md). |
| **Warn instead of auto-reloading stale web builds** (2026) | After updates, cached or open pages mismatch the backend; PR #1086 adds a visible warning telling users to restart the browser/app or clear the cache; the PR does not discuss alternatives.[^gh-1086] |
| **Fix hardware faults in software where possible** | e.g. preamp watchdog (fw 1.7) and in-place I2C recovery ([firmware](../hardware/preamp-firmware-and-i2c.md)). |

[^gh-116]: PR #116: Migrate webapp to fastapi framework
[^forum-128]: Forum: Log fills the 25G of /dev/root
[^gh-492]: PR #492: initial boot partitioning script
[^gh-559]: PR #559: trunk based development
[^gh-731]: PR #731: support tunnel MVP
[^forum-318]: Forum: Introducing our 0.4 series
[^forum-301]: Forum: CM4/CM5 and AirPlay 2
[^gh-1106]: PR #1106: Raspbian trixie / A:B
[^gh-1086]: PR #1086: VersionWarning
