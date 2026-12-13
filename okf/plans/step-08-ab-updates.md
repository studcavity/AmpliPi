---
type: Playbook
title: "Step 08: A/B OS updates and liveness"
description: Specification for installing OS images into the inactive slot (a squashfs partition plus a boot directory), trial boots via tryboot and os_prefix or UEFI BootNext, commit and rollback rules, the watchdog armed from the initramfs, and the Incus database snapshot.
tags: [plan, updater, a-b, tryboot, uefi]
status: draft
sources:
  - id: pi-config
    resource: https://raspberrypi.com/documentation/computers/config_txt.html
    title: Raspberry Pi config.txt documentation (os_prefix, tryboot)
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

* Step 05 (partition layout, slot archive, placing a slot, `config.txt`, the initramfs's `/run/amplipi/{slot,committed,trial}` and its trial hook), step 07 (`release` package, `VerifiedFile`, the unverified fallback, state, API, `OSManager`), and [the review](review-2026-12-13.md) (A1, B1-B3, G5).
* Raspberry Pi docs on `os_prefix` and `[tryboot]`; Ubuntu's piboot explanation.[^pi-config][^ubuntu-piboot]
* `man efibootmgr`; the kernel's watchdog API (`WDIOC_SETTIMEOUT`, magic close).

# Concepts

* **Booted slot**: `/run/amplipi/slot`. **Committed slot**: `amplipi/committed` on partition 1, which the initramfs copies to `/run/amplipi/committed`. The firmware's own record (arm64: `os_prefix` in `config.txt`'s `[all]` section; x86_64: the first AmpliPi entry in `BootOrder`) is written first at commit, so if power fails between the two writes the firmware boots the new slot, the initramfs sees a trial, and the trial commits again: harmless.
* **Trial**: booted slot != committed slot (`/run/amplipi/trial` is `1`). Detect it this way on both architectures, not by firmware flags.

# Releases

OS releases are tagged `os/<semver>` (step 10). Asset: `amplipi-os-<version>-<arch>-slot.tar`, covered by the release's signed `SHA256SUMS`. Discovery and verification reuse step 07's `release` package with a tag filter of `^os/\d+\.\d+\.\d+$`, including key endorsements and the unverified fallback (`kind: "os"`). Auto-update setting `auto_update.os` (`off`/`download`/`apply`, default `download`, kept by maintainer decision).

# Install into the inactive slot

1. Refuse if a trial is in progress, if `boot-status` is not `OK`, or if the slot archive's `VERSION` equals the booted one.
2. Inactive slot: `b` (partition 3, directory `slot_b/`) if booted `a`, else `a` (partition 2, `slot_a/`). Refuse unless the disk still matches step 06's `DONE` layout and partition 1 passes a read-only check (`fsck.vfat -n`).
3. Root filesystem: write `rootfs.squashfs` to the inactive partition (`dd`-style copy with `O_DIRECT` or `fsync`), then read back the written length and compare its SHA-256 with `MANIFEST.sha256`.
4. Boot files: remount partition 1 read-write; extract `boot/` into `slot_<x>.new/`; place it as step 05 describes (`cmdline-<x>.txt` to `cmdline.txt` with `@DISKID@` replaced by `amplipi.diskid` **from `/proc/cmdline`**, review B1; or `amplipi-<x>.efi` to `amplipi.efi`); `fsync` every file; compare every file with `MANIFEST.sha256`; remove the old `slot_<x>/` and rename `slot_<x>.new/` to it; `fsync` the directory; remount read-only. The committed slot's directory and the shared files are never touched.
5. **Incus database snapshot** (review B3: Incus schema upgrades are one-way, and an older `incusd` refuses a newer schema): stop the container (60 s, then force), stop `incusd`, copy `/var/lib/incus/database/` to `/var/lib/amplipi-updater/incus-db-before-trial/` (replacing an older copy), `fsync`.
6. Record in state: `{"os_trial": {"version", "slot", "from_version", "started_at": null, "attempts": 0}}`, and the slot's `MANIFEST.sha256` contents under `slot_manifests.<x>` (step 12 checks a slot against it before rolling back to it).
7. Arm the trial and reboot:
   * arm64: `config.txt`'s `[tryboot]` section already names the other slot; reboot with `"0 tryboot"` via the `reboot(2)` syscall (`LINUX_REBOOT_CMD_RESTART2`; `syscall.Syscall6` in the standard library). The firmware boots the `[tryboot]` `os_prefix` once.
   * x86_64: ensure boot entries exist (`efibootmgr --create --disk <disk> --part 1 --label "AmpliPi A|B" --loader '\slot_a\amplipi.efi'|'\slot_b\amplipi.efi'`, created once and recorded by number in state; recreate if missing), `efibootmgr --bootnext <entry for the inactive slot>`, then a normal reboot.

# Watchdog from the initramfs (review B2)

A hang before the updater starts (initramfs, early OpenRC) must also end the trial. Add `cmd/amplipi-wdarm` to the Go module: a tiny static binary that opens `/dev/watchdog`, sets the timeout with `WDIOC_SETTIMEOUT` (argument, default 300 s), and closes it **without** the magic `V`, so the watchdog keeps running. Step 05's initramfs sources `/lib/amplipi/trial.sh` on trial boots; this step adds that file and the binary to the initramfs: load the watchdog module if needed (x86_64: `iTCO_wdt`, else `softdog`; the CM3+'s `bcm2835_wdt` is built in) and run `amplipi-wdarm 300`. The CM3+ hardware maximum is about 15 s; the kernel's watchdog core keeps the hardware alive up to the requested timeout while the device is not stopped, and `CONFIG_WATCHDOG_NOWAYOUT` is not set in `linux-rpi`, so a later magic close works (checked 2026-12-13). A `softdog` does not catch kernel hangs; that is accepted on x86_64.

# Trial boot: decide and commit

On start, if this is a trial:

1. Open `/dev/watchdog` with a 60 s timeout (taking over from the initramfs) and keep it fed from the main loop only while the trial is progressing; a hung system resets and boots the committed slot.
2. Increment `attempts` in state. If `attempts > 1` (we already tried and came back here, which should not happen with one-shot trials), treat as failed.
3. Within 10 min (deadline from boot), require: the updater's own `/healthcheck` checks pass (`data`, `incus`, `network`), **and** the last known-good container version (from state) reaches healthy. Using the known-good image means a failure is the OS's fault, not the app's.
4. Pass: commit, then clear `os_trial`, keep the Incus database snapshot renamed to `incus-db-before-os-<new version>/` (only the newest is kept; step 12's manual OS rollback needs it), record in state the new OS version as known-good and each slot's version (`slots: {"a": ..., "b": ...}`), stop feeding the watchdog cleanly (magic close `V`).
   * arm64 commit: regenerate `config.txt` from the new slot's `config-hw.txt` with `[all] os_prefix=<new>/` and `[tryboot] os_prefix=<old>/`: write `config.txt.tmp`, `fsync`, keep the previous file as `config.bak`, rename the temporary file over `config.txt`, `fsync` the directory, read it back, then delete `config.bak`. FAT has no atomic rename: use what the CM3+ go/no-go (step 05 item 3) recorded about a missing or truncated `config.txt`, and document the recovery.
   * x86_64 commit: `efibootmgr --bootorder <new>,<old>,<rest>`; copy the new slot's `amplipi.efi` to `EFI/BOOT/BOOTX64.EFI` (same temporary-file-and-rename pattern) so the removable-media fallback boots the committed slot.
   * Both, last: write `amplipi/committed` (same pattern).
5. Fail or deadline: record the failure (version, reason) in state on the data partition, blacklist that OS version, set `incus_db_restore_pending` in state, and reboot normally: the committed slot boots.

**Restoring the Incus database.** `/etc/init.d/amplipi-incus-restore` (new, in `os/rootfs`, runs before `incusd`): if state says `incus_db_restore_pending` and the snapshot exists, replace `/var/lib/incus/database/` with it, clear the flag, and log it. It runs on the committed (old) slot, so the old `incusd` opens the schema it knows. Containers and volumes live outside the database directory and are untouched.

On the next boot of the committed slot, if state shows a failed trial, report it in `/api/status` and on the display (step 09).

# API additions

`POST /api/os/check`, `POST /api/os/apply` (`{"version"}`, optional: newest), `POST /api/os/unblacklist`, the OS case of `POST /api/unverified/apply`, and OS fields in `/api/status` (booted, committed, trial, available, blacklisted, last failure, `needs_os` from step 07).

# Tests

* Unit: slot selection; refusal cases (trial in progress, layout not `DONE`, `fsck.vfat -n` failure, same version, boot-status not OK); disk id taken from `/proc/cmdline`, not the archive; trial detection; slot placement and commit writes (against a FAT image file mounted via a fake mounter: the committed slot's directory and the shared files are untouched by an install); commit write order (firmware record before `amplipi/committed`); x86_64 `efibootmgr` command sequences with a fake runner; the decision state machine with a fake clock (pass, fail, deadline, attempts > 1); Incus database snapshot and restore-pending handling; `amplipi-wdarm` with a fake device.
* QEMU (x86_64), `os/tests/ab-qemu`: boot image v1; serve v2 (good) and v3 (its updater exits at start: build with an env flag that makes `os/build` install a failing `amplipi-updater` init script) signed with the test key. Apply v2: the VM reboots into slot B, commits, and after a further reboot still runs v2 from B. Apply v3: trial into A fails, VM returns to B within 12 min, v3 is blacklisted. Also: kill power (`system_reset` from the QEMU monitor) during the v2 trial: VM comes back on the committed slot. Hang the trial in the initramfs (an env flag that makes `trial.sh` sleep forever after arming): the watchdog resets the VM onto the committed slot (`softdog` does not catch kernel hangs, but this hang is in userspace). Incus database: v3 ships a newer schema stub (or, simpler, the test corrupts `/var/lib/incus/database` during the v3 trial); after rollback the snapshot is restored and the container starts.
* Hardware (document in `os/HARDWARE_TEST.md`; state whether run): the same good/bad flow on a CM3+ with `tryboot` and `os_prefix`, including pulling power during the `config.txt` rewrite.

# Deliverables

`os/updater/osupdate` package and wiring, `cmd/amplipi-wdarm` and `os/initramfs/trial.sh`, `/etc/init.d/amplipi-incus-restore`, watchdog module config in `os/rootfs`, `os/tests/ab-qemu`, `os/HARDWARE_TEST.md` additions. `CHANGELOG.md` (`Updates`: A/B OS updates with automatic rollback). OKF: host updater page (OS updates, trial rules) and the plan.

# Acceptance criteria

- [ ] QEMU: a good OS update commits; a bad one rolls back and is blacklisted; a reset mid-trial returns to the committed slot.
- [ ] Nothing commits unless the updater's checks and the known-good container are healthy.
- [ ] An install writes only the inactive slot's partition and its directory on p1; a commit writes only `config.txt` (or `BootOrder` and the fallback loader) and `amplipi/committed`.
- [ ] A hang anywhere in a trial, including the initramfs, ends on the committed slot.
- [ ] A failed trial restores the Incus database snapshot before the old `incusd` starts.

# Out of scope

Delta updates, signed boot chains (Secure Boot), updating `bootcode.bin`/`start.elf` on p1, a user-triggered OS rollback (step 12).

[^pi-config]: Raspberry Pi config.txt documentation (os_prefix, tryboot)
[^ubuntu-piboot]: A/B boot on Ubuntu for Raspberry Pi
