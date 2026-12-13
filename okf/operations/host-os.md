---
type: Reference
title: The Alpine host OS (os/build, boot flow, partitions, mounts)
description: What steps 05 and 06 of the OS plan built - the read-only Alpine host and its flashable images, the initramfs boot flow, first-boot partitioning, partitions, what is mounted and persisted, and how it was tested and what only hardware can answer.
tags: [os, alpine, boot, initramfs, squashfs, image]
status: draft
sources:
  - id: step-05
    resource: ../plans/step-05-os-build.md
    title: "Step 05: Alpine OS build and flashable images (the specification)"
  - id: plan
    resource: os-and-container-plan.md
    title: Plan - minimal A/B host OS with AmpliPi in an LXC container
  - id: os-build
    resource: https://github.com/studcavity/AmpliPi/blob/main/os/build
    title: os/build
  - id: step-06
    resource: ../plans/step-06-first-boot-partitioning.md
    title: "Step 06: first-boot partitioning (the specification)"
  - id: os-partition
    resource: https://github.com/studcavity/AmpliPi/blob/main/os/initramfs/partition.sh
    title: os/initramfs/partition.sh
  - id: os-init
    resource: https://github.com/studcavity/AmpliPi/blob/main/os/initramfs/init
    title: os/initramfs/init
  - id: pi-config
    resource: https://raspberrypi.com/documentation/computers/config_txt.html
    title: Raspberry Pi config.txt documentation (os_prefix, tryboot)
generated: { by: "claude-code/claude-sonnet-5-5", at: "2026-12-13T00:00:00Z" }
---

Step 05 of [the OS and container plan](os-and-container-plan.md) added `os/`: a script that builds the Alpine host (the read-only OS that will run the AmpliPi container) and the images that carry it.[^step-05] The code is authoritative; [`os/README.md`](../../os/README.md) has the commands. Step 06 added the first-boot partitioning described below.[^step-06] What is **not** built yet: the updater (07), installing a slot and the trial boot (08), the display (09), publishing (10).

# Build

`sudo os/build [--arch arm64|x86_64]` (native only; runs as root, and creates `--out` as the invoking user) downloads Alpine's minirootfs for the release pinned in [`os/ALPINE_VERSION`](../../os/ALPINE_VERSION) (3.25; the mirror had 3.25.0 on 2026-12-13), checks its SHA-256 and its GPG signature against [`os/keys/alpine/`](../../os/keys/alpine), unpacks it as the **builder**, and starts it as a throwaway LXC container with the work directory bind-mounted at `/work` and the build machine's network (`lxc.net.0.type = none`). Inside it, as root, [`os/assemble`](../../os/assemble) runs `apk` for the packages in [`os/packages/`](../../os/packages), so every file has its real owner (no `fakeroot`, no `-all-root`), builds the initramfs and the slot's boot files, runs `mksquashfs -comp zstd`, and lays the image out with `mkfs.vfat -C`, `mcopy`, `sfdisk` and `dd` (no loop devices). Outputs: a slot archive (`boot/`, `rootfs.squashfs`, `VERSION`, `MANIFEST.sha256`), the image with partitions 1 and 2 (`.img`, `.img.zst`) and `SHA256SUMS`.

* **Unprivileged and idmapped, like `container/build`** (`root:100000:65536`, `lxc.rootfs.options = idmap=container`, the work directory mounted with `idmap=container`); `OS_BUILD_PRIVILEGED=1` is the test-only seam for hosts that cannot start unprivileged LXC (a Claude sandbox), `OS_BUILD_EMULATED=1` lets arm64 build on x86_64 through qemu-user binfmt.
* **The builder runs with `lxc.apparmor.profile = unconfined`.** apk-tools 3 runs package scripts in a private mount namespace and bind-mounts `/proc` and `/dev` into the new root; the default `lxc-container-default-cgns` profile refuses it with `EACCES`, and every script then fails with `execve: No such file or directory` (found 2026-12-13 on an Ubuntu-derived host). The builder is throwaway and builds nothing it does not trust.
* **Kernel and packages.** x86_64 uses `linux-lts` (7.3.8 in Alpine 3.25.0), arm64 `linux-rpi` (6.18.66) with `raspberrypi-bootloader`. `linux-firmware-none` satisfies the kernels' `linux-firmware-any` without about 860 MiB of firmware. `apk-tools` stays in the image because `alpine-base` depends on it. Size on 2026-12-13: the arm64 squashfs is about 43 MiB and the x86_64 one about 128 MiB (all of `linux-lts`'s modules), under the 150 MiB target.

# Boot flow

1. **Firmware.** arm64 (Compute Module 3+, MBR): `bootcode.bin`, `start.elf` and `fixup.dat` on partition 1, then `config.txt`, which has the hardware lines of [`config/boot_config.txt`](../../config/boot_config.txt) (no comments, no `[pi4]`) followed by `[all] os_prefix=slot_a/` and `[tryboot] os_prefix=slot_b/`; the firmware loads `kernel8.img`, `initramfs`, the DTB, `overlays/` and `cmdline.txt` from `slot_a/`. Whether `os_prefix` also applies to `cmdline.txt` and the overlays on a CM3+ is the open **go/no-go** ([`os/HARDWARE_TEST.md`](../../os/HARDWARE_TEST.md); **not run**). x86_64 (GPT, UEFI only): `EFI/BOOT/BOOTX64.EFI` is a copy of the committed slot's unified kernel image `slot_a/amplipi.efi` (`efi-mkuki` with the `systemd-efistub` stub).
2. **Initramfs** ([`os/initramfs/init`](../../os/initramfs/init), busybox `sh`; log lines start with `amplipi-init:` on the console and `/dev/kmsg`): reads `amplipi.slot=a|b` (and on arm64 `amplipi.diskid=0x...`) from the command line; finds the boot disk (x86_64: the `LoaderDevicePartUUID` EFI variable the stub sets names partition 1, verified in OVMF; arm64: the disk whose MBR identifier equals `amplipi.diskid`, read with `blkid -p -s PTUUID`, which `os/tests/check-image` checks against the image); mounts partition 1 read-only to read `amplipi/committed` and writes `/run/amplipi/{committed,trial,slot}`; mounts the slot's squashfs (partition 2 for `a`, 3 for `b`) at `/run/lower`; mounts partition 4 if it is ext4 labelled `amplipi-data` (`e2fsck -p`, then `noatime,prjquota` at `/run/data`; never formats; `boot-status` is `OK`, `DATA_MISSING` or `DATA_FAILED`); puts a 64 MiB tmpfs under an overlay as the root; moves `/dev /proc /sys /run` into it, binds the persisted paths and `exec switch_root`. Any failure prints the error and the kernel's last lines, waits 10 s and reboots, which on a trial boot falls back to the committed slot. Before it mounts the slot, `init` sources `/lib/amplipi/partition.sh` (first-boot partitioning, below); `/lib/amplipi/trial.sh` (step 08) is a hook that is sourced if it exists. With `PARTITION_REFUSED` the data step is skipped, so `boot-status` is `PARTITION_REFUSED` (not `OK`, `DATA_MISSING` or `DATA_FAILED`).
3. **OpenRC** ([`os/rootfs/`](../../os/rootfs) over the Alpine root): `sysinit` `devfs dmesg udev udev-trigger hwdrivers modules`; `boot` `localmount hostname sysctl bootmisc syslog cgroups seedrng amplipi-clock`; `default` `networking amplipi-bridge chronyd amplipi-users dropbear lxcfs local`; `shutdown` `killprocs`. `rc_cgroup_mode="unified"`. `local` runs last and prints `amplipi: default runlevel reached` on the console (what the QEMU test waits for).

# First-boot partitioning

[`os/initramfs/partition.sh`](../../os/initramfs/partition.sh)[^os-partition] is installed as `/lib/amplipi/partition.sh` and sourced by `init`, which calls `amplipi_partition /dev/<disk> <arch>` (busybox `sh`; log lines `amplipi-partition:`; also runnable as `partition.sh --disk DEV|FILE --arch arm64|x86_64 [--dry-run]`). It classifies the disk read-only first and writes only when the state is known:

| State | Condition | Action |
|---|---|---|
| `FRESH` | exactly partitions 1 and 2 at the sectors and types `os/assemble` writes (p1 FAT `AMPLIPIBOOT` holding `amplipi/committed`, p2 `squashfs`), table type matching the architecture (GPT on x86_64, MBR on arm64), disk of 4 GiB or more with 1.5 GiB after p2 | x86_64: `sfdisk --relocate gpt-bak-std` (the image is smaller than the disk); one atomic `sfdisk --append --no-reread` adding p3 (512 MiB at 769 MiB, type of p2) and p4 (the rest, from 1281 MiB); `blockdev --rereadpt` and wait up to 10 s for the nodes; `mke2fs -t ext4 -L amplipi-data -O quota,project -E quotatype=prjquota,lazy_itable_init=0,lazy_journal_init=0` on p4; `sync` |
| `HALF` | p1 and p2 as above, p3 (512 MiB) and p4 (1 GiB or more, right after p3) present with p2's type, p4 with no signature at all | format p4 only (a power cut after partitioning) |
| `DONE` | as `HALF`, but p4 is ext4 labelled `amplipi-data` (p3 may hold anything: it is a slot, never probed) | nothing |
| `UNKNOWN` | anything else (a different number of partitions, wrong sectors, types, labels or table, p2 not a squashfs, p4 with another filesystem or label, a disk under 4 GiB, a sector size other than 512, a probe that errors) | touch nothing, `PARTITION_REFUSED` into `/run/amplipi/boot-status` (written and renamed), exit status 3, boot continues without data |

* **Safety rules, each with a test that tries to break it:** partition 4 is formatted only after a `blkid -p` probe of exactly its sectors finds nothing (exit 2), and the probe is repeated right before `mke2fs`, so a signature that appeared meanwhile, or a probe that fails (any other exit status), refuses instead of formatting. Partition 3 is never probed nor formatted. No partition is moved, shrunk or deleted, and no `wipefs` or `dd` is in the script or the initramfs. Every step is safe to repeat: the table is written by one `sfdisk` call (no half-written table), and the only intermediate state, partitions without a filesystem, is `HALF`. A power cut during `mke2fs` leaves a table that the next boot classifies again; if a cut ever leaves a recognisable `amplipi-data` superblock, the `DONE` path hands it to `e2fsck -p` and `init` reports `DATA_FAILED` rather than reformatting (inference from the code; mke2fs writes the superblocks last, not tested by cutting power during a format).
* **Quota features:** `-O quota,project` alone creates user and group quota inodes only; `-E quotatype=prjquota` also creates the project quota inode that `init` needs for `mount -o prjquota`. Checked with `tune2fs -l` on the test images.
* **Logging and status:** each step goes to the console and `/dev/kmsg` with the prefix `amplipi-partition:` (not `/dev/kmsg` when run standalone). Failures other than a refusal (a tool failing, the nodes not appearing) return 1; `init` logs it and goes on, and the next boot classifies again and resumes. `AMPLIPI_PARTITION_STOP_AFTER=N` (1 relocate, 2 append, 3 nodes, 4 mkfs) simulates a power cut and is honoured only with `--disk`.
* **Disk image files:** with a regular file as `--disk` (no loop devices in a sandbox) the script probes at the partitions' byte offsets with `blkid -p -O -S`, reads `amplipi/committed` with `mtype`, and formats with `mke2fs -F -E offset=`; with a block device it mounts p1 read-only, uses the partition nodes, and `blockdev --rereadpt`.
* **Tests.** [`os/tests/test-partition.sh`](../../os/tests/test-partition.sh) (wrapped by `tests/test_os_build.py`; no root) runs both architectures on synthetic 4 GiB image files laid out like `os/assemble`'s: FRESH (p3 size and type, no signature on p3, p4 ext4 `amplipi-data` with `quota` and `project` and a project quota inode, p1 and p2 bytes unchanged, the MBR disk identifier kept, the GPT backup at the real end, `sfdisk --verify`), a second run that is `DONE` and leaves the image byte-identical, `--dry-run`, `HALF` with a squashfs in p3 left byte-identical, power cuts after each step, twelve `UNKNOWN` layouts that must leave the image byte-identical (also with `--dry-run`) and never call `mke2fs` or a writing `sfdisk` (a fifth partition, XFS, FAT or another ext4 label in p4, p1 label changed or without `amplipi/committed`, p2 not a squashfs, a disk under 4 GiB, p3 missing with p4 present, a wrong p3 size, the other architecture's table, no table), and failure injection (`blkid` failing, a signature appearing between classification and `mkfs`, `sfdisk --append` failing, `mke2fs` failing). `os/tests/qemu-boot` boots the x86_64 image twice (first boot `FRESH` and `data: OK`, second `DONE` and `data: OK`) and then inspects the disk from outside.
* **Not tested:** real eMMC behaviour (the 32 GB module's size, erase blocks, `mmcblk0p` node naming and the `blockdev --rereadpt` timing), the arm64 initramfs run (arm64 is tested on image files only: four primary MBR partitions, the disk identifier and the table preserved, no extended partition), and cutting power during `mke2fs`.

# Partitions, mounts and persisted paths

Partition 1 (256 MiB FAT32, label `AMPLIPIBOOT`, ESP on x86_64) and 2 (512 MiB raw squashfs, slot A) are in the image; the initramfs creates 3 and 4 on the first boot (next section). The image is mounted at runtime only as: `/run/lower` (squashfs, read-only), the overlay `/` on a 64 MiB tmpfs, `/run/data` (partition 4, if any) and these binds from it, the explicit list in `init`: `/data/host/ssh/dropbear` to `/etc/dropbear`, `/data/host/ssh/pi_authorized_keys` to `/home/pi/.ssh/authorized_keys`, `/data/host/machine-id` to `/etc/machine-id`, `/data/updater` to `/var/lib/amplipi-updater`. `/data` is a symlink to `/run/data`. Partition 1 is mounted read-only only during the initramfs, so nothing writes to partitions 1 or 2 at runtime. `amplipi-clock` keeps the clock from running backwards without an RTC (newest of `BUILD_TIME` in `/etc/amplipi-os-release` and `/data/host/clock`, saved at shutdown).

* **Network.** `br0` takes the DHCP address, so the container can later get its own on the LAN; `amplipi-bridge` picks the first wired interface (it has `/sys/class/net/<if>/device` and no `wireless`) and writes `/run/amplipi/interfaces`, which `networking` reads through `cfgfile` in `/etc/conf.d/networking` (Alpine's `networking` script supports it).
* **Users.** `pi` (uid 1000, group `wheel`, `doas` with `permit persist :wheel`) is appended by the build, not shipped as a `passwd` file, so the users packages create keep their ids; it is locked until `amplipi-users` sets the hash in `/var/lib/amplipi-updater/pi.hash` with `chpasswd -e` at every boot. Busybox `passwd` writes `$6$` hashes (checked 2026-12-13). `dropbear` listens on 2222 without root login (`-p 2222 -w`, options checked against `dropbear -h` of 2026.94).
* **Trust.** `/etc/amplipi-updater/keys/` holds `os/keys/*.pub` plus `--extra-keys`; the build warns when there are none (no key is committed yet, see [`os/keys/README.md`](../../os/keys/README.md)).
* **Kernel facts checked from the packages' configs (2026-12-13).** `linux-lts` has `squashfs`, `overlay`, `ext4`, `vfat`, `efivarfs`, the storage drivers and the quota formats as modules, so the initramfs loads them from per-arch lists (`os/initramfs/modules.*`, resolved with `modprobe --show-depends`; `nls_ascii` and `nls_cp437` because the FAT default charset is `ascii`, `quota_v2` because an ext4 with the `quota` feature will not mount without it). `linux-rpi` has MMC, ext4, vfat and NLS built in, `squashfs` and `overlay` as modules, `CONFIG_SQUASHFS_ZSTD=y`, the four overlays `config-hw.txt` names, `bcm2710-rpi-cm3.dtb`, an uncompressed arm64 `Image`, and the `raspberrypi-gpiomem` module (loaded from `/etc/modules`).

# Tests and what was not run

* `os/tests/check-image` (no root, no boot) and `os/tests/qemu-boot` (OVMF; it boots twice and checks the first-boot partitioning; `--with-data` gives the disk throwaway partitions 3 and 4 instead and logs in over ssh to check mounts, partition write counters, the `br0` bridge, the udev rule and `lxc-checkconfig`) are wrapped by `tests/test_os_build.py`, which runs the real build only with `AMPLIPI_OS_BUILD_TEST=1`.
* `lxc-checkconfig` on both kernels reports nothing missing that LXC needs here; it lists `CONFIG_IP_NF_TARGET_MASQUERADE` and the IPv6 one as missing on both (LXC's own NAT bridge, unused), `PACKET_DIAG`/`NETLINK_DIAG` on `linux-rpi` (CRIU, unused), and cgroup v1 controllers on a cgroup v2 host. It needs `zgrep` (`gzip` is in the image for it) and, on `linux-lts`, the `configs` module (in `/etc/modules`). It warns that `newuidmap` is not setuid-root: Alpine's `shadow-subids` gives it file capabilities, which the squashfs keeps.
* **Not run: any arm64 boot.** The arm64 image is built (through qemu-user on x86_64 here) and passes `check-image`, but booting it needs a CM3+; the `os_prefix`/tryboot go/no-go, the DTB the CM3+ loads and `/dev/gpiomem`'s node name are untested.

[^step-05]: Step 05: Alpine OS build and flashable images (the specification)
[^step-06]: Step 06: first-boot partitioning (the specification)
[^os-partition]: os/initramfs/partition.sh
