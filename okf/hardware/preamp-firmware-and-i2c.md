---
type: Architecture
title: Preamp firmware, I2C control and self-healing
description: What the STM32 preamp firmware owns, how the Pi talks to it over I2C, how firmware is flashed, and the layered recovery added in 2026 for a hung preamp.
tags: [firmware, i2c, preamp, reliability]
sources:
  - id: regs
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/fw/preamp_i2c_regs.md
    title: fw/preamp_i2c_regs.md
  - id: fw-changelog
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/fw/preamp/CHANGELOG.md
    title: fw/preamp/CHANGELOG.md
  - id: rt
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/amplipi/rt.py
    title: amplipi/rt.py
  - id: commit-i2c
    resource: https://github.com/micro-nova/AmpliPi/commit/4760ec81a0687289e248a6f1b2aade1888e11a7c
    title: "Commit 4760ec81: Auto-recover a hung preamp on persistent I2C write failures"
  - id: commit-alert
    resource: https://github.com/micro-nova/AmpliPi/commit/802fa309
    title: "Commit 802fa309: Add alert surfacing workflow to the I2C self-healing fix"
  - id: gh-240
    resource: https://github.com/micro-nova/AmpliPi/pull/240
    title: "PR #240: I2C Arbitration Lost Fix"
  - id: changelog
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/CHANGELOG.md
    title: CHANGELOG.md
generated: { by: "claude-code/claude-sonnet-5-5", at: "2026-12-12T00:00:00Z" }
---

The Raspberry Pi never touches audio levels directly. Each unit's **preamp board** has an STM32 microcontroller exposing an **I2C register map** ([`fw/preamp_i2c_regs.md`](../../fw/preamp_i2c_regs.md)): source select per source/zone, per-zone volume and mute, amp enable/standby, fan control, thermistor/power telemetry, and EEPROM access.[^regs] The Python side of that interface is [`amplipi/rt.py`](../../amplipi/rt.py) (`_Preamps`, used by `rt.Rpi`; mocked by `rt.Mock`) and the maintenance-oriented [`amplipi/hw.py`](../../amplipi/hw.py) (probe, reset, flash).

The cached register values in `_Preamps.preamps` are the code's **source of truth**: every write updates the cache so state can be re-flushed after a reset.[^commit-i2c]

# Firmware history that matters

See [`fw/preamp/CHANGELOG.md`](../../fw/preamp/CHANGELOG.md): 1.5 reduced volume pops and moved auto-standby into firmware (STANDBY became AMP_ENABLE); 1.6 high-power units; 1.7 Rev4 boards plus an on-chip **watchdog**; 1.8 thermistor table fix; 1.9 new power-good signals. The shipped binary is [`fw/bin/preamp_1.9.bin`](../../fw/bin/preamp_1.9.bin); `configure.py --firmware` / `hw.py --flash` program it over UART with the bootloader pin, and 0.3.5 fixed an extender-programming bug.[^fw-changelog][^changelog] A rare I2C "arbitration lost" error was addressed in PR #240 / firmware 1.5.[^gh-240]

# Self-healing I2C writes (June 2026, upstream 0.4.12)

Failure mode: the preamp MCU hangs, stops ACKing, and every write fails with `OSError 121` (EREMOTEIO); only a power cycle used to help. Observed live on a developer's unit on 2026-06-04.[^commit-i2c]

Escalation in `_Preamps.write_byte_data`:
1. normal write;
2. on exception, reopen the SMBus handle and retry (cures bus glitches);
3. if that fails, `_recover_preamps()`: pulse preamp reset, re-assign I2C addresses, reopen bus, **re-flush every cached register** so mute/source/volume survive, retry — rate-limited to once per 20 s so a benign glitch never resets audio;
4. if recovery is on cooldown or fails, raise a user-visible [alert](../operations/alerts-and-error-surfacing.md).[^rt][^commit-alert]

Earlier behaviour only raised an alert after 3 failures with advice to use Settings → Config → Hardware Reset; the in-place recovery makes that the last resort.[^commit-i2c]

[^regs]: fw/preamp_i2c_regs.md
[^commit-i2c]: Commit 4760ec81: Auto-recover a hung preamp on persistent I2C write failures
[^fw-changelog]: fw/preamp/CHANGELOG.md
[^changelog]: CHANGELOG.md
[^gh-240]: PR #240: I2C Arbitration Lost Fix
[^rt]: amplipi/rt.py
[^commit-alert]: Commit 802fa309: Add alert surfacing workflow to the I2C self-healing fix
