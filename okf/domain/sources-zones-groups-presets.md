---
type: Concept
title: Sources, zones, groups, presets, streams
description: The vocabulary of the AmpliPi API and UI - what each noun means, how they relate, and which constraints (4 sources, shared-source routing) users trip over.
tags: [domain, glossary, api]
sources:
  - id: models
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/amplipi/models.py
    title: amplipi/models.py
  - id: defaults
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/amplipi/defaults.py
    title: amplipi/defaults.py
  - id: manual-presets
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/docs/manual/PRESETS.md
    title: Manual - Presets
  - id: changelog
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/CHANGELOG.md
    title: CHANGELOG.md
generated: { by: "claude-code/claude-sonnet-5-5", at: "2026-12-12T00:00:00Z" }
---

| Term | Meaning |
|---|---|
| **Source** | One of exactly **4** audio buses (ids 0–3, shown as "Output 1–4" by default; `MAX_SOURCES = 4` in [`models.py`](../../amplipi/models.py)[^models]). A source's `input` is `''` (nothing; muxed to a digital output behind the scenes) or `stream=<id>` — RCA inputs are now just `rca` streams, so the old `local` value is gone. Everything routed to the same source plays the same audio. |
| **Zone** | One stereo speaker output (ids 0–35; 6 per unit, see [units and boards](../hardware/units-and-boards.md)). A zone listens to one source (`source_id`; `-1` = disconnected, simulated by muting; `-2` = `ZONE_OFF`, added for Home Assistant-style "off" state in 0.4.7) and has `vol`/`vol_f`, `mute`, `disabled`, and `vol_min`/`vol_max` limits. |
| **Group** | A named set of zones controlled together (e.g. "Upstairs"). A convenience only: group source/mute/volume are *aggregates computed from member zones*; groups hold no audio state of their own. A single-zone group was a bug source fixed in 0.4.12. |
| **Stream** | A configured audio provider: Pandora account, AirPlay endpoint, internet-radio URL, RCA input, Aux, etc. Streams are created/edited/deleted by users and assigned to a source. Catalogued in [stream catalog](../streams/stream-catalog.md). |
| **Preset** | A saved partial state (sources, zones, groups) that can be loaded atomically; also triggered by automations. Users can create them from the home screen since 0.4.6. Announcements use temporary presets internally. |
| **Announcement / play** | `POST /api/announce` temporarily takes over chosen zones/groups with a media URL and then restores the prior state; `POST /api/play` plays media on a zone/group without configuring a stream (0.4 series) ([architecture](../architecture/state-and-api.md)). |

# Practical consequences

* **"Why can't I play different songs in two rooms?"** Only 4 distinct sources exist; with 5+ distinct audio feeds wanted, rooms must share. The UI is built around a *player per source*, each potentially controlled by a different person in the house.[^manual-presets]
* **Streams with fixed sources.** Some streams (`only_src`, RCA inputs) can only attach to a specific source; the selectable-inputs logic is `Api.get_inputs` in [`ctrl.py`](../../amplipi/ctrl.py).
* **Disabled zones** (unused outputs) are skipped by announcements and group operations.
* **Unit without zones**: the Streamer product reports zero zones and uses its own default config ([`defaults.py`](../../amplipi/defaults.py)); "support for units without zones" arrived in 0.3.0.[^changelog]
* **IDs** are allocated by `ctrl.Api`: new groups start at 100, new streams at 1000, new presets at 10000; reserved ids are Aux 995, RCA inputs 996–999, LMS default streams 1000–1003, last-state preset 9999 and mute-all preset 10000 ([`defaults.py`](../../amplipi/defaults.py)).[^defaults]

[^manual-presets]: Manual - Presets
[^changelog]: CHANGELOG.md
[^defaults]: amplipi/defaults.py
[^models]: amplipi/models.py
