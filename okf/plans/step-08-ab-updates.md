---
type: Playbook
title: "Step 08: A/B OS updates and liveness"
description: Specification for installing OS images into the inactive slot, trial boots via tryboot or UEFI BootNext, commit and rollback rules, and the watchdog.
tags: [plan, updater, a-b, tryboot, uefi]
status: draft
sources:
  - id: pi-config
    resource: https://raspberrypi.com/documentation/computers/config_txt.html
    title: Raspberry Pi config.txt documentation (autoboot.txt)
  - id: ubuntu-piboot
    resource: https://ubuntu.com/hardware/docs/boards/explanations/piboot-ab/
    title: A/B boot on Ubuntu for Raspberry Pi
generated: { by: "claude-code/claude-opus-5-5", at: "2026-12-13T00:00:00Z" }
---

Implements the updater's `OSManager` seam from [step 07](step-07-updater.md): download and verify an OS slot archive, write it into the inactive slot, reboot once into it (a *trial*), and make it the default (*commit*) only when the new OS proves healthy. Any failure, hang or crash during a trial ends with the old slot booting again. Part of [the OS and container plan](../operations/os-and-container-plan.md).

# Context

* Depends on: steps 05-07. Branch slug: `08-ab-updates`. Commit type: `feat:`.
* Testable: the whole flow on x86_64 in QEMU with OVMF (UEFI variables persist in the OVMF vars file between boots). The Pi `tryboot` path needs a unit; its code shares everything except the "arm trial" and "commit" primitives.

# Read first

* Step 05 (slot contents, `autoboot.txt`, `cmdline-a/b.txt` and `BOOTX64-a/b.EFI` in the slot archive, `/run/amplipi/slot`), step 07 (`release` package, `VerifiedFile`, state, API, `OSManager`).
* Raspberry Pi docs on `autoboot.txt`/`tryboot`; Ubuntu's piboot explanation.[^pi-config][^ubuntu-piboot]
* `man efibootmgr`.

# Concepts

* **Booted slot**: `/run/amplipi/slot`. **Committed slot**: arm64: `boot_partition` in the `[all]` section of `autoboot.txt` on p1 (2 = `a`, 3 = `b`); x86_64: the AmpliPi entry first in `BootOrder`.
* **Trial**: booted slot != committed slot. Detect it this way on both architectures, not by firmware flags.

# Releases

OS releases are tagged `os/<semver>` (step 10). Asset: `amplipi-os-<version>-<arch>-slot.tar`, covered by the release's signed `SHA256SUMS`. Discovery and verification reuse step 07's `release` package with a tag filter of `^os/\d+\.\d+\.\d+$`. Auto-update setting `auto_update.os` (`off`/`download`/`apply`, default `download`).

# Install into the inactive slot

1. Refuse if a trial is in progress, if `boot-status` is not `OK`, or if the slot archive's `VERSION` equals the booted one.
2. Inactive slot partition: p3 if booted `a`, else p2. Unmount it if mounted. `mkfs.vfat -n AMPLIPI_A|AMPLIPI_B` on it (it is ours: the label check of step 06 applies; refuse if the label is not one of the two).
3. Mount it, extract the verified tar into it, then place the slot-specific boot file: arm64 copies `cmdline-<letter>.txt` to `cmdline.txt`; x86_64 copies `BOOTX64-<letter>.EFI` to `EFI/BOOT/BOOTX64.EFI`. Remove the other variant files. `sync`, unmount, remount read-only and compare every file's SHA-256 with the archive's manifest (`MANIFEST.sha256` inside the tar, added by step 10's build; add it to `os/build` here). Unmount.
4. Record in state: `{"os_trial": {"version", "slot", "started_at": null, "attempts": 0}}`.
5. Arm the trial and reboot:
   * arm64: reboot with `"0 tryboot"` via the `reboot(2)` syscall (`LINUX_REBOOT_CMD_RESTART2`; `syscall.Syscall6` in the standard library). The firmware boots the `[tryboot]` partition once.
   * x86_64: ensure boot entries exist (`efibootmgr --create --disk <disk> --part <2|3> --label "AmpliPi A|B" --loader '\EFI\BOOT\BOOTX64.EFI'`, created once and recorded by number in state; recreate if missing), `efibootmgr --bootnext <entry for the inactive slot>`, then a normal reboot.

# Trial boot: decide and commit

On start, if this is a trial (booted != committed):

1. Open `/dev/watchdog` (if present; on x86_64 load `iTCO_wdt` or fall back to `softdog` in the host's module list) with a 60 s timeout and keep it fed from the main loop only while the trial is progressing; a hung system resets and boots the committed slot.
2. Increment `attempts` in state. If `attempts > 1` (we already tried and came back here, which should not happen with one-shot trials), treat as failed.
3. Within 10 min (deadline from boot), require: the updater's own `/healthcheck` checks pass (`data`, `incus`, `network`), **and** the last known-good container version (from state) reaches healthy. Using the known-good image means a failure is the OS's fault, not the app's.
4. Pass: commit, then clear `os_trial`, record the new OS version as known-good, stop feeding the watchdog cleanly (magic close `V`).
   * arm64 commit: write `autoboot.txt` with `[all] boot_partition=<new>` and `[tryboot] boot_partition=<old>`: write `autoboot.tmp` on p1, `fsync`, rename over `autoboot.txt`, `fsync` the directory, unmount p1. FAT has no atomic rename, so a power cut at this moment can leave `autoboot.txt` missing or truncated. **Verify** on a CM3+ what the firmware then does and record it; if it cannot boot, keep the previous file as `autoboot.bak` until the new one reads back correctly, and document the recovery.
   * x86_64 commit: `efibootmgr --bootorder <new>,<old>,<rest>`; copy the new slot's `EFI/BOOT/BOOTX64.EFI` to p1's `EFI/BOOT/BOOTX64.EFI` (same temp-file-and-rename pattern) so the removable-media fallback boots the committed slot.
5. Fail or deadline: record the failure (version, reason) in state on the data partition, blacklist that OS version, and reboot normally: the committed slot boots.

On the next boot of the committed slot, if state shows a failed trial, report it in `/api/status` and on the display (step 09).

# API additions

`POST /api/os/check`, `POST /api/os/apply` (`{"version"}`, optional: newest), `POST /api/os/unblacklist`, and OS fields in `/api/status` (booted, committed, trial, available, blacklisted, last failure).

# Tests

* Unit: slot selection; refusal cases (trial in progress, bad label, same version, boot-status not OK); trial detection; commit writes (against a FAT image file mounted via a fake mounter); x86_64 `efibootmgr` command sequences with a fake runner; the decision state machine with a fake clock (pass, fail, deadline, attempts > 1).
* QEMU (x86_64), `os/tests/ab-qemu`: boot image v1; serve v2 (good) and v3 (its updater exits at start: build with an env flag that makes `os/build` install a failing `amplipi-updater` init script) signed with the test key. Apply v2: the VM reboots into slot B, commits, and after a further reboot still runs v2 from B. Apply v3: trial into A fails, VM returns to B within 12 min, v3 is blacklisted. Also: kill power (`system_reset` from the QEMU monitor) during the v2 trial: VM comes back on the committed slot.
* Hardware (document in `os/HARDWARE_TEST.md`; state whether run): the same good/bad flow on a CM3+ with `tryboot`.

# Deliverables

`os/updater/osupdate` package and wiring, `MANIFEST.sha256` in `os/build`'s slot archive, watchdog module config in `os/rootfs`, `os/tests/ab-qemu`, `os/HARDWARE_TEST.md` additions. `CHANGELOG.md` (`Updates`: A/B OS updates with automatic rollback). OKF: host updater page (OS updates, trial rules) and the plan.

# Acceptance criteria

- [ ] QEMU: a good OS update commits; a bad one rolls back and is blacklisted; a reset mid-trial returns to the committed slot.
- [ ] Nothing commits unless the updater's checks and the known-good container are healthy.
- [ ] Only the inactive slot and, at commit, p1 are ever written.

# Out of scope

Delta updates, signed boot chains (Secure Boot), updating the Pi EEPROM or `bootcode.bin` on p1.

[^pi-config]: Raspberry Pi config.txt documentation (autoboot.txt)
[^ubuntu-piboot]: A/B boot on Ubuntu for Raspberry Pi
