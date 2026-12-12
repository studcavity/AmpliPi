---
type: Reference
title: Stream catalog and backing projects
description: Each supported stream type, which open-source project provides it, history of backend swaps, and per-type limits, with the reasons behind them.
tags: [streams, catalog, spotify, airplay, lms]
sources:
  - id: readme
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/README.md
    title: AmpliPi README (stream support table)
  - id: changelog
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/CHANGELOG.md
    title: CHANGELOG.md
  - id: gh-437
    resource: https://github.com/micro-nova/AmpliPi/pull/437
    title: "PR #437: Support Airplay 1 and 2 (with a single Airplay 2)"
  - id: forum-301
    resource: https://amplipi.discourse.group/t/301
    title: "Forum: AmpliPi plans to support CM4 or CM5?"
  - id: gh-366
    resource: https://github.com/micro-nova/AmpliPi/pull/366
    title: "PR #366: Use Spotifyd instead of vollibrespot"
  - id: gh-549
    resource: https://github.com/micro-nova/AmpliPi/pull/549
    title: "PR #549: Implement Logitech Media Server in mainstream AmpliPi"
  - id: gh-87
    resource: https://github.com/micro-nova/AmpliPi/issues/87
    title: "Issue #87: Add TIDAL support"
  - id: gh-200
    resource: https://github.com/micro-nova/AmpliPi/issues/200
    title: "Issue #200: Plexamp not working out of the box"
  - id: forum-332
    resource: https://amplipi.discourse.group/t/332
    title: "Forum: Official Spotify support?"
generated: { by: "claude-code/claude-sonnet-5-5", at: "2026-12-12T00:00:00Z" }
---

Class sources: [`amplipi/streams/`](../../amplipi/streams/). Backing programs and their upstream links are listed in the README table;[^readme] the notes below capture what is *not* in the code.

| Type | Backed by | Notes |
|---|---|---|
| RCA / Aux | hardware inputs | RCA inputs became stream objects in 0.2.0; Aux (3.5 mm) is an always-present stream added in 0.3.2. |
| Pandora | pianobar | Metadata + like/dislike, station browsing (0.3.6). Password handling hardened in 0.3.6. Reverted a Pandora rework in 0.3.5 "for stability". |
| AirPlay | shairport-sync (+ nqptp) | Only **one AirPlay 2** stream at a time; others fall back to AirPlay 1. Cause: one shairport-sync AirPlay 2 instance per IP. The planned fix is containerizing AirPlay 2, blocked on an ALSA bug that is fixed only in 64-bit Raspberry Pi OS, hence the push toward a 64-bit image ([updates](../operations/updates-and-releases.md)).[^gh-437][^forum-301] |
| Spotify Connect | go-librespot (since 0.4.5) | Requires Premium; one account per stream. History: vollibrespot → spotifyd (0.2.0; PR #366 to track newer librespot) → go-librespot. Spotify API changes forced emergency bumps in 0.4.8 (0.3.2), 0.4.9 (0.5.2) and later 0.4.11/0.4.12 (0.7.1, 0.7.3).[^changelog][^gh-366] Users repeatedly ask for "official" support; Spotify offers no supported multi-stream path.[^forum-332] |
| DLNA | gmrender-resurrect | Metadata and control added 0.3.6; not persistent (TODO in code about UUID problem). |
| Internet radio | VLC (`streams/runvlc.py`) | Accepts pls/m3u/m3u8 playlists (0.4.2); search via a radio directory (breakages fixed in 0.4.1/0.4.3/0.4.10). Retry-on-failure was added early (0.1.8). |
| LMS | squeezelite client + Lyrion Music Server | Optional "LMS mode" turns the unit itself into the server (marker file `lms_mode`); LMS 8.5.x → Lyrion 9.0.3 in 0.4.11/0.4.12. USB media is auto-mounted for LMS (0.3.5). A cron restarts clients nightly because they degrade after days idle (issue #702).[^gh-549] |
| FM radio | rtl-sdr + redsea | Needs an RTL-SDR USB dongle; hidden otherwise. Mono source. One FM/Bluetooth stream at a time (0.4.3). |
| Bluetooth | bluezero | Added 0.3.0; see [docs/manual/BLUETOOTH.md](../../docs/manual/BLUETOOTH.md). |
| File player / media device | VLC / udisks2 | File player powers announcements and `/api/play`; media device plays USB-stick audio (PRs #764, #820). |
| Plexamp | Plexamp (node) | Present in code but marked unsupported/not working out of the box (issue #200); see [docs/plexamp_setup.md](../../docs/plexamp_setup.md).[^gh-200] |

# Not supported (with the reasons users get)

* **TIDAL** — requested since early on, still open (#87).[^gh-87] **Google Cast, Alexa, Google Assistant** — listed as not supported in the README.[^readme]
* Per-speaker AirPlay targets and "ad-hoc DLNA zones" are recurring forum feature requests; there is no such mapping because a stream feeds a *source*, not a zone.

[^readme]: AmpliPi README (stream support table)
[^gh-437]: PR #437: Support Airplay 1 and 2 (with a single Airplay 2)
[^forum-301]: Forum: AmpliPi plans to support CM4 or CM5?
[^changelog]: CHANGELOG.md
[^gh-366]: PR #366: Use Spotifyd instead of vollibrespot
[^forum-332]: Forum: Official Spotify support?
[^gh-549]: PR #549: Implement Logitech Media Server in mainstream AmpliPi
[^gh-200]: Issue #200: Plexamp not working out of the box
[^gh-87]: Issue #87: Add TIDAL support
