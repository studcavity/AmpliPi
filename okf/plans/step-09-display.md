---
type: Playbook
title: "Step 09: front-panel display in the updater"
description: Specification for driving the e-ink and TFT panels from Go, the screens and refresh budget, and the display handoff to the container.
tags: [plan, display, eink, tft, updater]
status: draft
sources:
  - id: display-py
    resource: https://github.com/studcavity/AmpliPi/blob/main/amplipi/display/display.py
    title: amplipi/display/display.py
  - id: epd
    resource: https://github.com/studcavity/AmpliPi/blob/main/amplipi/display/epd2in13_V3.py
    title: amplipi/display/epd2in13_V3.py
  - id: tft
    resource: https://github.com/studcavity/AmpliPi/blob/main/amplipi/display/tftdisplay.py
    title: amplipi/display/tftdisplay.py
  - id: eink-codes
    resource: https://github.com/studcavity/AmpliPi/blob/main/docs/manual/EINK_ERROR_CODES.md
    title: docs/manual/EINK_ERROR_CODES.md
generated: { by: "claude-code/claude-opus-5-5", at: "2026-12-13T00:00:00Z" }
---

Implements the updater's `Display` seam from [step 07](step-07-updater.md) in Go, so the unit shows something from power-on until AmpliPi's own display service takes over, and shows errors when the container is not running. Both panels the product ships are supported: the 2.13" e-ink (refresh-limited) and the ILI9341 TFT with an XPT2046 touch controller. Part of [the OS and container plan](../operations/os-and-container-plan.md).

# Context

* Depends on: step 07 (and 08 for the OS-failure screen). Branch slug: `09-display`. Commit type: `feat:`.
* Testable: rendering to PNG and the driver byte streams in unit tests; real panels need a unit. x86_64 has no panel: the display code must find nothing and do nothing.
* Dependency allowed: `golang.org/x/image` (fonts, drawing). Nothing else.

# Read first

* `amplipi/display/display.py`: TFT is probed **before** e-ink because they share pins; the first `init()` that succeeds wins.[^display-py]
* `amplipi/display/epd2in13_V3.py`: the e-ink driver: pins (BCM) RST 12, DC 39, CS 44 (driven as GPIO), BUSY 38; SPI bus 2 device 1 (`/dev/spidev2.1`), 4 MHz, mode 0; the init, full-refresh and sleep sequences, LUTs and wait-for-busy logic.[^epd]
* `amplipi/display/tftdisplay.py`: TFT on SPI2 at 16 MHz, CS 44, DC 39, backlight 12 (PWM; plain on/off is enough here), touch CS 45, touch IRQ 38, rotation 270; presence is detected by reading the XPT2046 temperature: zero means no TFT.[^tft] The ILI9341 init sequence comes from the `adafruit_rgb_display.ili9341` package the Python code uses: copy the command list from its source (MIT licence; keep the notice).
* `amplipi/display/einkdisplay.py`, `common.py`: what the screens show today, fonts (`DejaVuSansMono*.ttf` in the repo), password font sizing.
* `docs/manual/EINK_ERROR_CODES.md`: existing error codes; host codes are added there.[^eink-codes]
* Linux uAPI: `SPI_IOC_MESSAGE` (`linux/spi/spidev.h`), GPIO character device v2 (`GPIO_V2_GET_LINE_IOCTL`, `GPIO_V2_LINE_SET_VALUES_IOCTL`, `GPIO_V2_LINE_GET_VALUES_IOCTL` in `linux/gpio.h`). Implement the few ioctls with `syscall.Syscall` and hand-written structs; add a test that checks struct sizes against the C header values you looked up.

# Design

Package `os/updater/display`:

* `spi.go`, `gpio.go`: minimal device access. Requesting lines through the GPIO character device holds them until closed; `Release()` closes every fd so the container can take them.
* `eink.go`, `tft.go`: drivers with `Probe() bool`, `Show(img image.Image) error`, `Close()`. Probe order: TFT, then e-ink, as `display.py`.
* `render.go`: draws a `Screen` (title, up to 5 lines, optional error code) into an image of the panel's size with the repo's DejaVu Sans Mono (embed the TTF). Same look as today's boot screen: product name, then lines.
* `manager.go`: implements `Display`. Owns the refresh budget and the owner state.

**Screens.**

| Screen | When | Lines |
|---|---|---|
| Starting | Once at updater start | `AmpliPi starting`, `OS <version> (<slot>)`, `IP <host br0 IPv4 or "no network">`, `Password <default password>` only while `default_in_use` |
| Pairing | `POST /api/pair/start` (step 07): 5 min or until used | `Pairing code`, the 8-digit code, `Expires in 5 min` |
| Key added | A key was enrolled with the code | `Key added: <name>`, `Fingerprint`, the first 16 hex digits of its SHA-256 in two groups of 8; shown for 2 min |
| Error | Container `no_working_image` or `failing` for 2 min, data partition `DATA_FAILED`/`DATA_MISSING`/`PARTITION_REFUSED`, or a failed OS trial | `Error <code>`, one short reason, `IP ...`, `Settings http://<ip>:5001` |

Error codes: new `H`-prefixed codes (for example `H1` data partition missing, `H2` data partition failed check, `H3` disk layout not recognised, `H4` no working AmpliPi image, `H5` AmpliPi keeps failing, `H6` OS update rolled back). Add them to `docs/manual/EINK_ERROR_CODES.md` with what a user should do.

**Refresh budget.** E-ink: at most 2 full refreshes per boot (Starting plus one Error; a later different error is not shown, but is in `/api/status`). Count in memory. Pairing and Key added are user-initiated and do not count against the cap; `POST /api/pair/start` is limited to once a minute. While either shows, the updater holds the display (`owner=host`) and hands it back afterwards as in Handoff. With this step the step 07 pairing endpoints stop returning 409. TFT: no cap, but redraw only when content changes.

**Handoff.** `GET /api/display` (from step 07) returns `{"owner": "host"|"container"}`. The updater owns the display at boot. When the container becomes healthy and no Error screen is pending, it calls `Release()` and sets `owner=container`. To show an Error it sets `owner=host`, waits 10 s for the container to let go (the container's display service polls every 5 s), then `Acquire()`s and draws. Owner is in memory, not in state (every boot starts as `host`).

**Container side** (Python, in this repo): `amplipi/display/display.py` gains a wait at start and a check in its loop: read `updater_url` from `/etc/amplipi/host.json`; if present, poll `GET <updater_url>/api/display` every 5 s and only initialise and drive the panel while `owner == "container"`; when it turns `host`, stop the display (existing `stop()`), release SPI/GPIO, and wait. If `host.json` is missing (development runs, and Raspberry Pi OS installs until step 10 deletes that path) or the updater is unreachable for 60 s, behave as today. Add pytest cases with a fake HTTP server for these rules.

# Tests

* Go unit: render each screen to PNG and compare with golden files in `testdata/` (regenerate with a flag); e-ink and TFT drivers against a fake SPI/GPIO that records bytes and pin changes, compared with the sequences in the Python drivers (write the expected sequence by reading the Python code, not by running it); budget: a third e-ink refresh is refused; handoff timings with a fake clock; struct-size test for the ioctls.
* Python: `tests/test_display_handoff.py` for the rules above; `scripts/test` passes.
* QEMU (x86_64): updater starts, finds no panel, logs it once, no errors.
* Hardware (document in `os/HARDWARE_TEST.md`; state whether run): e-ink unit shows Starting, then the container's screen; pulling the container image shows `H4`; a TFT unit does the same; count e-ink refreshes per boot.

# Deliverables

`os/updater/display/...`, the manager wired into the updater, `amplipi/display/display.py` changes and tests, `docs/manual/EINK_ERROR_CODES.md`. `CHANGELOG.md` (`Display`: host shows boot status and errors; container display waits for handoff). OKF: host updater page (display section), `okf/hardware/units-and-boards.md` (display handoff note), the plan.

# Acceptance criteria

- [ ] Golden-image and byte-sequence tests pass; Python handoff tests pass.
- [ ] E-ink never refreshes more than twice per boot from the host.
- [ ] With no panel (x86_64) nothing fails.
- [ ] Without `host.json` (development, and Raspberry Pi OS installs until step 10) the display behaves as today.

# Out of scope

Touch input on the host, partial e-ink refresh, brightness control.

[^display-py]: amplipi/display/display.py
[^epd]: amplipi/display/epd2in13_V3.py
[^tft]: amplipi/display/tftdisplay.py
[^eink-codes]: docs/manual/EINK_ERROR_CODES.md
