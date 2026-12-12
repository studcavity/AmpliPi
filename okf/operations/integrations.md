---
type: Reference
title: Home automation and third-party integrations
description: How Home Assistant, openHAB, the wall panel, automations and the announce/play APIs use AmpliPi, which parts live outside this repo, and recurring integration questions from the forum.
tags: [integrations, home-assistant, api]
sources:
  - id: readme
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/README.md
    title: AmpliPi README
  - id: forum-318
    resource: https://amplipi.discourse.group/t/318
    title: "Forum: Introducing our 0.4 series"
  - id: forum-304
    resource: https://amplipi.discourse.group/t/304
    title: "Forum: Announce endpoint zone specific"
  - id: forum-375
    resource: https://amplipi.discourse.group/t/375
    title: "Forum: Music Assistant integration"
  - id: changelog
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/CHANGELOG.md
    title: CHANGELOG.md
generated: { by: "claude-code/claude-sonnet-5-5", at: "2026-12-12T00:00:00Z" }
---

AmpliPi's integration surface *is* its REST API ([state and API](../architecture/state-and-api.md)); there is no cloud service.

* **Home Assistant** — the `micro-nova/hacs_amplipi` custom repository (install via HACS) exposes AmpliPi as a **media player entity**, so any HA media source can play through it and automations can drive zones/groups. Announced with 0.4.2 (Aug 2024). 0.4.7 added backend support for an `OFF` status so HA and other third-party interfaces can represent a powered-off state.[^forum-318][^changelog] Earlier approaches (e.g. the forum's "Home Assistant Temporary REST Integration" thread) predate it; one user reported the new fork failing on an HA version with async changes, so check HA/integration version pairing first. Music Assistant integration is discussed in a forum thread.[^forum-375]
* **openHAB** — binding listed in the README; **Alexa / Google Assistant** — not supported (issues #25, #69).[^readme]
* **Wall panel** — open-source touch panel (`micro-nova/AmpliPiWallPanel`) that is a plain API client; also sold as an AmpliPro accessory.[^readme]
* **Automations / doorbell / TTS** — users call `POST /api/announce` (media URL, optional zones/groups, volume) or the 0.4 `POST /api/play` to play arbitrary media to chosen zones without configuring a stream. Zone-targeted announce had a regression in 0.2.x fixed in 0.3.0, so recommend ≥0.3.4 for such automations.[^forum-304][^forum-318]
* **Auth for integrations** — if an API password is set, clients must send the `api-key` query parameter or the session cookie.

[^forum-318]: Forum: Introducing our 0.4 series
[^changelog]: CHANGELOG.md
[^forum-375]: Forum: Music Assistant integration
[^readme]: AmpliPi README
[^forum-304]: Forum: Announce endpoint zone specific
