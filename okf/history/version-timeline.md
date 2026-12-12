---
type: Reference
title: Version timeline 0.1 to 0.4.12
description: What each release series introduced and why, condensed from the changelog, GitHub release notes and maintainer forum announcements.
tags: [history, releases, changelog]
sources:
  - id: changelog
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/CHANGELOG.md
    title: CHANGELOG.md
  - id: releases
    resource: https://github.com/micro-nova/AmpliPi/releases
    title: AmpliPi GitHub releases
  - id: forum-318
    resource: https://amplipi.discourse.group/t/318
    title: "Forum: Introducing our 0.4 series"
generated: { by: "claude-code/claude-sonnet-5-5", at: "2026-12-12T00:00:00Z" }
---

Exact bullets live in [`CHANGELOG.md`](../../CHANGELOG.md) (authoritative, in this repo); GitHub's release list begins at 0.3.2 and carries the beta/alpha pre-releases.[^changelog][^releases]

| Series | Dates | Theme |
|---|---|---|
| 0.1.x | 2021–22 | Kickstarter-era software. 0.1.8: `vol_f` 0–1 volume, per-zone min/max volume, random default `pi` password; 0.1.9: RAM-only logging, `/api/info`, reboot/shutdown/factory reset, daily update check, preamp fw 1.6 for high-power units. |
| 0.2.x | 2022 | Streams modernisation: spotifyd, MPRIS metadata/commands, LMS client, single AirPlay 2, RCA inputs as streams, robust config loading. |
| 0.3.x | late 2023–mid 2024 | Full React web app rewrite, Bluetooth, Logitech Media Server mode, board EEPROMs, E-Ink display, Streamer (zone-less) support, Aux stream, managed `/boot/config.txt` (0.3.2), trunk-based releases, LMS metadata and USB media (0.3.5), song browser and Pandora browsing, opt-in **remote support tunnel** (0.3.6). |
| 0.4.x | Jul 2024 – 2026 | "UI polish, tooling to support appliances in the field, automated OS image builds" (0.4.0). Home Assistant media player, `/api/play`, file player. go-librespot (0.4.5), Admin Panel and log persistence, mobile UI redesign (0.4.6), OFF state (0.4.7), a run of Spotify-API-driven bumps (0.4.8–0.4.12), caching fixes (0.4.11), Lyrion 9, I2C self-healing and version warning (0.4.12, Sep 2026).[^forum-318] |

# Notes

* 0.4.0–0.4.4 shipped quickly (Jul–Aug 2024) as betas/pre-releases while UI details settled; "0.4" was announced to the community as a series with 0.4.2.[^forum-318]
* The upstream default branch contains an unreleased "Future Release" section until a tag is made; this checkout's section matches 0.4.12.

[^changelog]: CHANGELOG.md
[^releases]: AmpliPi GitHub releases
[^forum-318]: Forum: Introducing our 0.4 series
