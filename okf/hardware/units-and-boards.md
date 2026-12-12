---
type: Reference
title: Units, boards and hardware releases
description: The AmpliPro product units (controller, Zone Expander, Streamer), the boards inside them, how software identifies them, and how hardware revisions map to serial numbers.
tags: [hardware, boards, expanders, streamer]
sources:
  - id: hw-releases
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/hw/sch/hw_releases.md
    title: hw/sch/hw_releases.md
  - id: eeprom
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/amplipi/eeprom.py
    title: amplipi/eeprom.py
  - id: changelog
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/CHANGELOG.md
    title: CHANGELOG.md
generated: { by: "claude-code/claude-sonnet-5-5", at: "2026-12-12T00:00:00Z" }
---

Authoritative per-revision board tables and schematics are in [`hw/sch/hw_releases.md`](../../hw/sch/hw_releases.md); the signal-flow diagrams are in [`hw/diagrams/`](../../hw/diagrams/). This page gives the mental model.

# Units

* **Controller (AP1 S4Z6)** — Pi Compute Module + controller board, 4 sources, 6 zones, front LED/E-Ink/TFT display. Early units were "Developer" and "Early Bird" Kickstarter units; production hardware changed in steps at serial numbers 129, 254 and December 2023 for noise, fan control, chip shortages and ESD immunity.[^hw-releases]
* **Zone Expander (AP1 Z6)** — adds 6 zones, has no controller; an *expansion board* passes audio and control through. Up to **5 expanders** → 6 units × 6 = **36 zones** (`Preamps.MAX_UNITS = 6` in [`hw.py`](../../amplipi/hw.py)). Expanders' preamps are daisy-chained: each preamp resets and addresses the next over UART/I2C ([firmware](preamp-firmware-and-i2c.md)).[^hw-releases]
* **Streamer** — a no-amplifier product with 4 digital outputs and an aux input, identified by a *streamer support board*. Software detects it via the board EEPROM and then uses a mock preamp runtime and a zone-less default config.[^eeprom] Factory test procedure: [`hw/TESTING_STREAMER.md`](../../hw/TESTING_STREAMER.md).

# Identification by EEPROM

Since 0.3.0 boards carry a small I2C EEPROM identifying type and revision (`eeprom.py`: `UnitType` controller/expander/streamer; `BoardType` by I2C address). The preamp firmware (≥1.7) also exposes EEPROM access and a "Rev4+" register, and decides board revision by whether it finds the EEPROM.[^eeprom][^changelog] Serial numbers and expander serials appear in the API `/api/info` and on the display (0.3.6).

# Things that surprise people

* **Revision letters vs numbers**: a number change is a PCB change; a letter change is a schematic-only change (DNPs, part numbers).[^hw-releases]
* **Max RCA input voltage** rose from 0.7 Vrms to 2.0 Vrms with the December 2023 hardware; low-level audio-noise reports on disconnected RCA inputs (issue #311) are an open topic.
* **High-power units** use two 36 V supplies and need preamp firmware ≥1.6; 9 V/5 V power-good monitoring needs power board 6.A and firmware ≥1.9 ([fw changelog](../../fw/preamp/CHANGELOG.md)).
* **E-Ink display error codes** are in [`docs/manual/EINK_ERROR_CODES.md`](../../docs/manual/EINK_ERROR_CODES.md); factory tests live in [`hw/tests/`](../../hw/tests/) and [`hw/BOARD_TESTS.md`](../../hw/BOARD_TESTS.md).

[^hw-releases]: hw/sch/hw_releases.md
[^eeprom]: amplipi/eeprom.py
[^changelog]: CHANGELOG.md
