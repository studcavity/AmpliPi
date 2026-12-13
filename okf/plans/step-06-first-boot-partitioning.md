---
type: Playbook
title: "Step 06: first-boot partitioning"
description: Specification for the initramfs code that creates partition 3 (empty slot B) and partition 4 (data) when missing, safely and idempotently, with loop-image and QEMU tests.
tags: [plan, os, partitioning, initramfs]
status: draft
sources:
  - id: old-partitioning
    resource: https://github.com/studcavity/AmpliPi/blob/main/scripts/first_boot_partitioning
    title: scripts/first_boot_partitioning
generated: { by: "claude-code/claude-opus-5-5", at: "2026-12-13T00:00:00Z" }
---

The flashable image holds partitions 1 (boot, with `slot_a/`) and 2 (slot A's squashfs) only. On the first boot, before the root filesystem is assembled, the initramfs creates partition 3 (slot B's root partition: created, **never formatted**, since the OS installer writes a squashfs into it raw) and partition 4 (data, ext4 with project quotas) in the rest of the disk. This code runs on users' disks, so its first duty is to never destroy data. Part of [the OS and container plan](../operations/os-and-container-plan.md).

# Context

* Depends on: step 05 (the initramfs, its hook point 4, and the image layout). Branch slug: `06-first-boot-partitioning`. Commit type: `feat:`.
* Testable: the script runs against image files with loop devices (`sudo losetup`) on any Linux machine, and in the step 05 QEMU test. eMMC behaviour needs a unit.

# Read first

* Step 05's spec (layout, `init` steps 2-5, disk discovery).
* `scripts/first_boot_partitioning`: the Pi OS predecessor; reuse its lessons (it bails if partition 3 exists; it re-reads the table), not its code.[^old-partitioning]
* `man sfdisk` (`--append`, `--no-reread`, `--relocate gpt-bak-std`, script format), `man mkfs.ext4` (`-O quota,project`, `-L`, `-E lazy_itable_init`), `man blkid`.

# Design

`os/initramfs/partition.sh`, installed as `/lib/amplipi/partition.sh` and sourced by `init` at step 4. Also runnable standalone for tests: `partition.sh --disk /dev/loopN --arch arm64|x86_64` (the `init` passes the disk it found). Busybox `sh`, `set -eu`.

**Classify the disk** (read-only first; no writes until a state is known):

| State | Condition | Action |
|---|---|---|
| `FRESH` | Exactly partitions 1 and 2; p1 is FAT labelled `AMPLIPIBOOT` (on x86_64 also typed EFI system partition) and holds `amplipi/committed`; p2 holds a squashfs (`blkid -p` reports `TYPE=squashfs`); at least 512 MiB + 1 GiB free after p2 | Create p3 and p4; format p4 only |
| `HALF` | Partitions 1-4 exist with the expected types and sizes, and p4 has no filesystem signature (`blkid -p` finds none) | Format p4 (a power cut after partitioning) |
| `DONE` | Partitions 1-4 as expected and p4 is ext4 labelled `amplipi-data` (p3 may hold anything: it is a slot) | Nothing |
| `UNKNOWN` | Anything else: more or fewer partitions, wrong labels or types, p2 not a squashfs, p4 with a different filesystem, a disk smaller than 4 GiB | Touch nothing; write `PARTITION_REFUSED` to `/run/amplipi/boot-status` and continue booting without data |

**Never** format a partition that has any filesystem signature, and never format p3 at all. **Never** move, shrink or delete an existing partition. Shipped units have 32 GB eMMC; the 4 GiB floor only keeps tests small.

**Create** (`FRESH`):

1. x86_64 only: move the backup GPT header to the real end of the disk (`sfdisk --relocate gpt-bak-std`), since the image was smaller than the disk.
2. `sfdisk --append --no-reread` with: p3 = 512 MiB (same type as p2: `83` on MBR, Linux filesystem GUID on GPT), p4 = the rest (same type). 1 MiB alignment. arm64 MBR has room for exactly 4 primary partitions: never create an extended partition.
3. Make the kernel see them: `blockdev --rereadpt` (or `partx -a`); poll up to 10 s for `/dev/<disk>p3` and `p4` (or `<disk>3`, `<disk>4` for `sdX`) to appear.
4. `mkfs.ext4 -L amplipi-data -O quota,project -E lazy_itable_init=0,lazy_journal_init=0` on p4 (lazy init writes in the background for minutes after boot; doing it now keeps later writes predictable).
5. `sync`. Log each step to `/dev/kmsg` with prefix `amplipi-partition:`.

Power can fail at any point: every step must be safe to repeat, which the `HALF` state covers. Add `--dry-run` that classifies and prints the planned commands without running them.

# Tests

`os/tests/test-partition.sh` (runs with `sudo` for `losetup`; skips with a message if `sudo -n true` fails), for both `--arch` values, each on a fresh copy of the step 05 image extended to 4 GiB:

1. `FRESH`: after running, p3 exists with the specified size and type and no filesystem signature, p4 is ext4 `amplipi-data` with the `project` and `quota` features (`dumpe2fs -h`), p1/p2 bytes unchanged (compare SHA-256 of the first 769 MiB before and after).
2. Idempotent: running again reports `DONE` and changes nothing (SHA-256 of the whole image unchanged).
3. `HALF`: partition, then wipe p4's signature (`wipefs -a`), write a squashfs into p3, run: p4 is formatted, p3 byte-for-byte unchanged.
4. `UNKNOWN` cases, each leaving the image byte-for-byte unchanged: a fifth partition; p4 holding an XFS or FAT filesystem; p1 label changed; p2 not a squashfs; disk too small; p3 missing but p4 present.
5. Power cut simulation: stop after step 2 (an env var `AMPLIPI_PARTITION_STOP_AFTER=2` honoured only when `--disk` is given) and rerun: ends `DONE`.
6. The step 05 QEMU test now expects `OK` in `/run/amplipi/boot-status` and `/run/data` mounted, on the second boot as well (no re-partitioning).

# Deliverables

`os/initramfs/partition.sh`, the `init` hook call, initramfs packaging of any new binaries (`wipefs` only in tests, not the initramfs), `os/tests/test-partition.sh`. `CHANGELOG.md` (`System`: first-boot partitioning for the new host OS). OKF: the host OS page gains the partitioning rules; step ticked in the plan.

# Acceptance criteria

- [ ] All test cases pass for both architectures; the run is stated with its output summary.
- [ ] No code path formats a partition with an existing signature or touches an `UNKNOWN` disk.
- [ ] QEMU first boot creates p3/p4 and mounts data; second boot does nothing.

# Out of scope

Growing p4 later, data migration from Raspberry Pi OS units (flashing is the only path), repairing an `UNKNOWN` disk (reflash).

[^old-partitioning]: scripts/first_boot_partitioning
