---
type: Reference
title: Documentation outside the OKF bundle
description: Where the repo's other documentation lives (manual, imaging guides, preamp development, PR template, legal) and that those files, not the OKF, are the source of truth for their topics.
tags: [docs, reference]
sources:
  - id: pr-template
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/.github/pull_request_template.md
    title: .github/pull_request_template.md
  - id: how-to-write-manual
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/docs/manual/HOW_TO_WRITE_MANUAL.md
    title: docs/manual/HOW_TO_WRITE_MANUAL.md
  - id: pi-imaging
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/docs/pi_imaging.md
    title: docs/pi_imaging.md
  - id: imaging-etcher
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/docs/imaging_etcher.md
    title: docs/imaging_etcher.md
  - id: preamp-dev
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/docs/preamp_dev.md
    title: docs/preamp_dev.md
  - id: i2c-calcs
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/fw/preamp/i2c_calcs.md
    title: fw/preamp/i2c_calcs.md
  - id: sphinx-index
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/docs/index.rst
    title: docs/index.rst
  - id: trademarks
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/TRADEMARKS.md
    title: TRADEMARKS.md
  - id: manual
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/docs/manual/MANUAL.md
    title: docs/manual/MANUAL.md
  - id: app-demos
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/docs/imgs/app_demos/HOW_TO.md
    title: docs/imgs/app_demos/HOW_TO.md
generated: { by: "claude-code/claude-sonnet-5-5", at: "2026-12-12T00:00:00Z" }
---

Files outside `okf/` stay the **source of truth** for what they cover; this page only says where they are so they can be found. Update them in place when a change affects them. Pages already linked elsewhere in the bundle are not repeated here (see [development and testing](development-and-testing.md), [web app](web-app.md), [hardware](../hardware/units-and-boards.md)).

# Contributing

* [`.github/pull_request_template.md`](../../.github/pull_request_template.md) - the PR checklist: tested, no duplicate PRs, manual updated, CHANGELOG updated, lint and tests pass, new tests, UI checked on desktop and mobile.[^pr-template]
* [`docs/DEVELOPING.md`](../../docs/DEVELOPING.md) - contributor setup, including the commit-message preference (conventional commits).
* [`container/README.md`](../../container/README.md) - how to build the AmpliPi container image (step 03 of [the OS plan](os-and-container-plan.md)); the details are in [development and testing](development-and-testing.md#container-image).

* [`os/README.md`](../../os/README.md) and [`os/HARDWARE_TEST.md`](../../os/HARDWARE_TEST.md) - how to build the Alpine host OS images (step 05 of [the OS plan](os-and-container-plan.md); what exists is in [the host OS page](host-os.md)) and the Compute Module 3+ `os_prefix`/tryboot go/no-go procedure.

# User manual (`docs/manual/`)

* The manual is Markdown chapters in this folder ([`MANUAL.md`](../../docs/manual/MANUAL.md) is the top-level file, typeset to a PDF by `scripts/typeset_manual`): [`INSTALLATION.md`](../../docs/manual/INSTALLATION.md), [`SETUP.md`](../../docs/manual/SETUP.md), [`SPEAKERS.md`](../../docs/manual/SPEAKERS.md), [`MAIN_CONTROLLER.md`](../../docs/manual/MAIN_CONTROLLER.md) and [`MAIN_CONTROLLER_SPECS.md`](../../docs/manual/MAIN_CONTROLLER_SPECS.md), [`ZONE_EXPANDER.md`](../../docs/manual/ZONE_EXPANDER.md) and [`ZONE_EXPANDER_SPECS.md`](../../docs/manual/ZONE_EXPANDER_SPECS.md), [`WALL_PANEL.md`](../../docs/manual/WALL_PANEL.md), [`LINKS.md`](../../docs/manual/LINKS.md), and the legal pages [`SAFETY.md`](../../docs/manual/SAFETY.md), [`WARRANTY.md`](../../docs/manual/WARRANTY.md) and [`FCC.md`](../../docs/manual/FCC.md).[^manual] Other chapters are referenced from the pages on [presets](../domain/sources-zones-groups-presets.md), [known issues](known-issues-and-field-lore.md) and [hardware](../hardware/units-and-boards.md).
* [`HOW_TO_WRITE_MANUAL.md`](../../docs/manual/HOW_TO_WRITE_MANUAL.md) - how to compile the manual (a docker-based LaTeX build, also `scripts/typeset_manual`) and what breaks it (for example SVG images).[^how-to-write-manual]
* [`docs/imgs/app_demos/HOW_TO.md`](../../docs/imgs/app_demos/HOW_TO.md) - how the app demo GIFs are made from an iOS screen recording.[^app-demos]

# Imaging and firmware development

* [`docs/pi_imaging.md`](../../docs/pi_imaging.md) - copying an image from a Pi (starts with the USB Boot project).[^pi-imaging]
* [`docs/imaging_etcher.md`](../../docs/imaging_etcher.md) - imaging a card with Etcher.[^imaging-etcher]
* [`docs/preamp_dev.md`](../../docs/preamp_dev.md) - tools and procedure for preamp (STM32) firmware development; see also [preamp firmware and I2C](../hardware/preamp-firmware-and-i2c.md).[^preamp-dev]
* [`fw/preamp/i2c_calcs.md`](../../fw/preamp/i2c_calcs.md) - I2C bus capacitance and rise/fall time calculations.[^i2c-calcs]

# Other

* [`docs/index.rst`](../../docs/index.rst) - Sphinx master file that documents the Python controller API via `automodule`.[^sphinx-index]
* [`TRADEMARKS.md`](../../TRADEMARKS.md) - the AmpliPi trademark policy; the unmodified file must ship with all copies of the software.[^trademarks]

[^pr-template]: .github/pull_request_template.md
[^manual]: docs/manual/MANUAL.md
[^how-to-write-manual]: docs/manual/HOW_TO_WRITE_MANUAL.md
[^app-demos]: docs/imgs/app_demos/HOW_TO.md
[^pi-imaging]: docs/pi_imaging.md
[^imaging-etcher]: docs/imaging_etcher.md
[^preamp-dev]: docs/preamp_dev.md
[^i2c-calcs]: fw/preamp/i2c_calcs.md
[^sphinx-index]: docs/index.rst
[^trademarks]: TRADEMARKS.md
