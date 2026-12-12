---
type: Architecture
title: Audio signal path (stream to speaker)
description: How audio travels from a stream process or RCA input through ALSA, the USB DAC/ADC and the preamp firmware to amplified zones, and why there are only 4 real and 12 virtual sources.
tags: [architecture, audio, alsa]
sources:
  - id: asound
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/config/asound.conf
    title: config/asound.conf
  - id: utils
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/amplipi/utils.py
    title: amplipi/utils.py (ALSA device naming)
  - id: base-streams
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/amplipi/streams/base_streams.py
    title: amplipi/streams/base_streams.py
  - id: gh-957
    resource: https://github.com/micro-nova/AmpliPi/issues/957
    title: "Issue #957: loopback dmix devices sharing one ipc_key"
  - id: changelog
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/CHANGELOG.md
    title: CHANGELOG.md
generated: { by: "claude-code/claude-sonnet-5-5", at: "2026-12-12T00:00:00Z" }
---

AmpliPi is a **4-source matrix**. Audio is produced in software by player processes, mixed through ALSA, converted to analog by DAC hardware, and then the **preamp board** (controlled over I2C, see [preamp firmware](../hardware/preamp-firmware-and-i2c.md)) chooses which of the 4 analog source buses each zone listens to and at what volume. The Pi never mixes zones itself; zone routing and volume are analog/firmware operations.

# Layers

1. **Stream process** writes PCM to an ALSA device chosen by [`utils.py`](../../amplipi/utils.py): either `ch0`–`ch3` (a real output, when a stream is directly connected to source N) or a virtual output `lbNc` (a loopback playback side; `alsaloop` captures the matching `lbNp`), used when the stream is "activated" in the background before being assigned to a source. If the named device is missing (e.g. a dev machine) the code falls back to `default`.[^utils]
2. **ALSA config** ([`config/asound.conf`](../../config/asound.conf)): `ch0` is `plug` → `softvol` ("Ch0 Volume") → `dmix` onto the Pi's own DAC card (`sndrpihifiberry`) and is also the ALSA default device. `ch1`–`ch3` are `plug` devices with channel `ttable` mappings onto a shared `dmixer` (dmix) over the 8-channel **CM6206 USB audio device** (alias `cmedia8chint`), each taking a different channel pair. The ch0 softvol `max_dB` limits output to ~44% of full scale to avoid clipping the preamp op-amps on early board revisions; the file comments say that no longer applies from Preamp Rev4 but is retained for backwards compatibility.[^asound]
3. **Analog stage**: the DAC outputs feed the preamp board, whose STM32 firmware drives the source-select muxes, digital volume controllers, mute and amp enable lines per zone.
4. **Inputs** work the other way: RCA inputs and the 3.5 mm Aux come in through the USB device's capture side; [`utils.configure_inputs`](../../amplipi/utils.py) un-mutes/sets capture levels at startup because those inputs were found muted/misconfigured after boot, and `enable_aux_input` selects the Line capture source.[^utils]

# Why 12 virtual sources

Streams built on `PersistentStream` (Spotify Connect, AirPlay, Pandora, LMS, media-device) run their player in the background *before* being attached to a physical source (e.g. so a Spotify/AirPlay speaker stays discoverable from phones); `is_persistent()` is only true for LMS and media-device, the others are activated on demand. ALSA loopback cards supply that: there are 6 loopback cards × 2 sides = **12** virtual outputs, hence the hard-coded `VirtualSources(12)` allocator and the assert in `virtual_output_device`.[^base-streams][^utils] Loopback audio is copied onto the real source's `chN` device by an `alsaloop` child process (wrapped in [`streams/process_monitor.py`](../../streams/process_monitor.py)). See [stream lifecycle](../streams/stream-lifecycle.md).

# Known sharp edges

* All `dmix` devices need a **unique `ipc_key`**. A bug where every loopback dmix shared one key made loopback playback devices intermittently fail to open with EINVAL; fixed in 0.4.12 (issue #957).[^gh-957][^changelog]
* The USB audio device's autosuspend had to be disabled (0.4.12) — the fix is a udev rule (comment: prevents a mid-stream suspend hang) in [`config/85-amplipi-usb-audio.rules`](../../config/85-amplipi-usb-audio.rules).[^changelog]
* Mono→stereo conversion is automatic (PR #455 "make mono to stereo conversion automatic (fixes fmradio)"); FM radio is mono and used to play on one channel only.
* Developers without hardware can swap in a generic 7.1 USB card by editing the "Old Prototype" section of `asound.conf` ([developing and testing](../operations/development-and-testing.md)).

[^utils]: amplipi/utils.py (ALSA device naming)
[^asound]: config/asound.conf
[^base-streams]: amplipi/streams/base_streams.py
[^gh-957]: Issue #957: loopback dmix devices sharing one ipc_key
[^changelog]: CHANGELOG.md
