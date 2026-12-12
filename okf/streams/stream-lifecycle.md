---
type: Architecture
title: Stream lifecycle and class hierarchy
description: How stream objects are built, activated, connected to a source, supervised and torn down, and the conventions each stream implementation must follow.
tags: [streams, architecture]
sources:
  - id: base-streams
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/amplipi/streams/base_streams.py
    title: amplipi/streams/base_streams.py
  - id: streams-init
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/amplipi/streams/__init__.py
    title: amplipi/streams/__init__.py
  - id: gh-147
    resource: https://github.com/micro-nova/AmpliPi/pull/147
    title: "PR #147: Upgrade spotify and simplify streams"
  - id: changelog
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/CHANGELOG.md
    title: CHANGELOG.md
generated: { by: "claude-code/claude-sonnet-5-5", at: "2026-12-12T00:00:00Z" }
---

Every stream type is a Python class in [`amplipi/streams/`](../../amplipi/streams/) that wraps one or more external player processes, plus small helper scripts in the top-level [`streams/`](../../streams/) directory that run *as* those processes (metadata readers, `runvlc.py`, `process_monitor.py`). [`build_stream`](../../amplipi/streams/__init__.py) maps the API's generic `models.Stream` (discriminated by `type`) to a class.[^streams-init]

# Two families

* **`BaseStream`** — connects directly to a physical source (`chN`). Internet radio, DLNA, Bluetooth, FM, File player, Plexamp, Aux and RCA are of this kind. `connect(src)` starts the player pointed at `chN`; `disconnect()` kills it.
* **`PersistentStream`** — can be **activated** onto one of 12 virtual loopback sources without being connected to anything, then bridged to a real source by `alsaloop` when connected. AirPlay, Spotify Connect, Pandora, LMS and media-device use this.[^base-streams] See [audio signal path](../architecture/audio-signal-path.md) for why.

# State machine (as users see it)

`disconnected → connected → playing / paused / stopped`. `info()` returns `SourceInfo` (name, state, track/artist/album/art) built from whatever metadata channel the player offers: MPRIS over D-Bus ([`amplipi/mpris.py`](../../amplipi/mpris.py)) for AirPlay; helper scripts that write metadata files in the per-source tmpfs directory for the others (e.g. `streams/spot_connect_meta.py`, `lms_metadata.py`, `dlna_meta.py`). `ctrl.Api.sync_stream_info` refreshes source info; the web app's poll is what makes it visible.[^base-streams]

# Rules a new stream must follow

* Implement `validate_stream` for user-supplied fields; failures raise `InvalidStreamField`, which the API maps to a field error shown in the create/edit modal (added in 0.3.6).[^changelog]
* Streams with controls (AirPlay, Pandora, ...) keep a `supported_cmds` list and report it in `SourceInfo`, which is how the UI knows which buttons to show; `send_cmd` rejects others. (This is a per-class convention, not part of `BaseStream`.)
* Support `mock=True` so API/UI tests and developers without hardware can run ([development](../operations/development-and-testing.md)). `stream_types_available()` hides FM radio and Bluetooth when their hardware is absent.
* Be restartable: the "restart stream" button calls `restart()`; the nightly cron restarts LMS clients ([runtime](../architecture/runtime-architecture.md)).
* Stream definitions were deliberately simplified into one flat `Stream` model with optional per-type fields in PR #147 ("simplify streams"); the code notes this is a stopgap until pydantic discriminated unions are used.[^gh-147]

# Temporary streams

`FilePlayer` can be `temporary` with a `timeout`; `Api` garbage-collects unused ones. Announcements and `/api/play` rely on this. `_freeze_delete_temporary` suppresses collection while an announcement is running.

[^streams-init]: amplipi/streams/__init__.py
[^base-streams]: amplipi/streams/base_streams.py
[^changelog]: CHANGELOG.md
[^gh-147]: PR #147: Upgrade spotify and simplify streams
