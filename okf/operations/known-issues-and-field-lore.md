---
type: Reference
title: Known issues and field lore
description: Long-running open issues, recurring support questions and their usual causes, drawn from upstream GitHub issues and the community forum, to consult before debugging from scratch.
tags: [troubleshooting, support, known-issues]
status: draft
sources:
  - id: gh-open
    resource: https://github.com/micro-nova/AmpliPi/issues
    title: AmpliPi GitHub issues (state as fetched 2026-12-12)
  - id: forum-128
    resource: https://amplipi.discourse.group/t/128
    title: "Forum: Log fills the 25G of /dev/root"
  - id: forum-73
    resource: https://amplipi.discourse.group/t/73
    title: "Forum: Can't get aux in working"
  - id: forum-173
    resource: https://amplipi.discourse.group/t/173
    title: "Forum: Spotify not working (0.1.9 and prerelease)"
  - id: forum-306
    resource: https://amplipi.discourse.group/t/306
    title: "Forum: Spotify channels unreachable since 0.3.4"
  - id: troubleshooting-manual
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/docs/manual/TROUBLESHOOTING.md
    title: Manual - Troubleshooting
generated: { by: "claude-code/claude-sonnet-5-5", at: "2026-12-12T00:00:00Z" }
---

Status is **draft**: these are summarised reports, not verified diagnoses; open items were open when the issue list was fetched.[^gh-open] The official first-line guide is the [manual's troubleshooting chapter](../../docs/manual/TROUBLESHOOTING.md).[^troubleshooting-manual]

| Symptom | What is known |
|---|---|
| No audio on any zone but UI looks fine | Check disk full / read-only FS first ([logging and storage](logging-and-storage.md)); `/api/announce` still working is a clue the audio path itself is fine.[^forum-128] |
| Spotify stream vanishes or can't be controlled | Historically caused by Spotify API/protocol changes; fixes ship as go-librespot version bumps (0.4.8, 0.4.9, 0.4.11, 0.4.12). Requires Premium; one account per stream. Upgrade before debugging. [Catalog](../streams/stream-catalog.md).[^forum-173][^forum-306] |
| Aux input not working | Frequently asked (thread opened Jan 2022) (thread with ~20 posts); Aux is a special always-present stream and capture levels are forced at startup by `utils.configure_inputs` ([audio path](../architecture/audio-signal-path.md)).[^forum-73] |
| Zone controls dead after days (I2C errors) | Preamp hang; auto-recovers since 0.4.12, otherwise Settings → Config → Hardware Reset ([preamp firmware](../hardware/preamp-firmware-and-i2c.md)). |
| Internet radio dies after days | #352 (open): filesystem goes read-only; in the report restarting the stream did nothing and only a hard reset recovered it. |
| LMS clients vanish or garble | Nightly restart cron exists (#702); multiple-LMS-client mixing reported in forum. |
| Noise on disconnected RCA inputs | #311 open. |
| A zone "spontaneously disabled" | #386 open. |
| Play status on home screen | #605 open feature request. |
| TIDAL / Plexamp / multiple AirPlay 2 | #87 / #200 / #436 — unsupported or limited ([catalog](../streams/stream-catalog.md)). |

[^gh-open]: AmpliPi GitHub issues (state as fetched 2026-12-12)
[^troubleshooting-manual]: Manual - Troubleshooting
[^forum-128]: Forum: Log fills the 25G of /dev/root
[^forum-173]: Forum: Spotify not working (0.1.9 and prerelease)
[^forum-306]: Forum: Spotify channels unreachable since 0.3.4
[^forum-73]: Forum: Can't get aux in working
