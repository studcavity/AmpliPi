---
okf_version: "0.3"
title: AmpliPi knowledge bundle
description: How the AmpliPi/AmpliPro multi-room audio system works - architecture, domain model, streams, hardware, operations and history - including context from upstream issues, PRs, releases and forum posts that the code does not carry.
license: GPL-3.0-or-later
---

# AmpliPi knowledge bundle

Start with the [system overview](overview/amplipi-system.md). Written against upstream commit b2609cd7 (code source URLs are pinned to it). Relative `../../` links to code only work when this bundle sits inside the repo checkout. Code is authoritative where it exists; pages link to it rather than copy it, and add the *why* from upstream (micro-nova/AmpliPi) issues, PRs, release notes and the community forum.

* [Overview](overview/index.md) - What AmpliPi is and how this checkout relates to upstream.
* [Architecture](architecture/index.md) - Processes, audio path, state and API.
* [Domain model](domain/index.md) - The API/UI vocabulary.
* [Streams](streams/index.md) - Stream implementations and their lifecycle.
* [Hardware and firmware](hardware/index.md) - Units, boards, preamp firmware and I2C.
* [Operations, process and UI](operations/index.md) - Releases, logging, alerts, web app, development, integrations and known issues.
* [History and rationale](history/index.md) - Release timeline and design decisions.
* [Step specifications](plans/index.md) - Detailed, executable specifications for each step of the OS and container plan.
