---
type: Overview
title: AmpliPi system overview
description: What AmpliPi/AmpliPro is, who builds it, what the software stack on the appliance does, and how this repo relates to the upstream project.
tags: [overview, product]
sources:
  - id: readme
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/README.md
    title: AmpliPi README
  - id: manual-overview
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/docs/manual/OVERVIEW.md
    title: AmpliPro manual - Overview
  - id: forum-318
    resource: https://amplipi.discourse.group/t/318
    title: "Forum: Introducing our 0.4 series"
generated: { by: "claude-code/claude-sonnet-5-5", at: "2026-12-12T00:00:00Z" }
---

AmpliPi is the open-source software (and hardware/firmware design) behind **AmpliPro**, a multi-room/multi-zone home audio controller and amplifier sold by MicroNova. It plays up to **4 simultaneous sources**; each source is either an analog RCA input or a digital stream, and each source can be routed to any number of **zones** (speaker pairs) in real time. A single controller has 6 zones and up to 5 Zone Expanders can be added for 36 zones.[^readme][^manual-overview]

The software runs on a Raspberry Pi Compute Module inside the unit. It is a Python (FastAPI) REST API plus a React web app served by the same box, a small C/STM32 firmware on the preamp board that does the actual volume/routing, and a set of helper processes (per-stream player programs, display, updater). The design is self-hosted and privacy-centric: internet is only needed for cloud streams such as Pandora/Spotify.[^readme]

Where to go next: [runtime architecture](../architecture/runtime-architecture.md) for processes and storage, [audio signal path](../architecture/audio-signal-path.md) for how sound gets from a stream to a speaker, [domain model](../domain/sources-zones-groups-presets.md) for the API vocabulary, [stream catalog](../streams/stream-catalog.md), [hardware](../hardware/units-and-boards.md), and [history](../history/version-timeline.md).

# Things the code cannot tell you

* **Product vs. project.** "AmpliPro" is the MicroNova product line; "AmpliPi" is the open-source project/software name (and the name the apps carry). The README states the hardware designs, schematics and firmware are also open and live in this repo (`hw/`, `fw/`).[^readme]
* **Provenance of this checkout.** This working copy is a fork of upstream `micro-nova/AmpliPi` (the issue/PR numbers cited throughout this bundle, e.g. #559, refer to the upstream repository). Upstream releases are tagged on GitHub and are what shipped units pull via the in-app updater (see [updates and releases](../operations/updates-and-releases.md)).
* **Integrations are separate repos.** The Home Assistant integration (`hacs_amplipi`), the wall panel (`AmpliPiWallPanel`) and the mobile apps are not in this repo; see [home automation](../operations/integrations.md).[^readme][^forum-318]
* **Product variants.** Besides the 6-zone controller and expanders there is an **AmpliPro Streamer** (no amplifier, 4 digital outputs + aux); the software detects it from board EEPROMs. See [units and boards](../hardware/units-and-boards.md).

[^readme]: AmpliPi README
[^manual-overview]: AmpliPro manual - Overview
[^forum-318]: Forum: Introducing our 0.4 series
