---
type: Reference
title: The Alpine host OS (os/build, boot flow, partitions, mounts)
description: What step 05 of the OS plan built - the read-only Alpine host and its flashable images, the initramfs boot flow, partitions, what is mounted and persisted, and how it was tested and what only hardware can answer.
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
  - id: os-init
    resource: https://github.com/studcavity/AmpliPi/blob/main/os/initramfs/init
    title: os/initramfs/init
  - id: pi-config
    resource: https://raspberrypi.com/documentation/computers/config_txt.html
    title: Raspberry Pi config.txt documentation (os_prefix, tryboot)
generated: { by: "claude-code/claude-sonnet-5-5", at: "2026-12-13T00:00:00Z" }
---

Step 05 of [the OS and container plan](os-and-container-plan.md) added `os/`: a script that builds the Alpine host (the read-only OS that will run the AmpliPi container) and the images that carry it.[^step-05] The code is authoritative; [`os/README.md`](../../os/README.md) has the commands. What is **not** built yet: partitions 3 and 4 (step 06), the updater (07), installing a slot and the trial boot (08), the display (09), publishing (10).

# Build

`sudo os/build [--arch arm64|x86_64]` (native only; runs as root, and creates `--out` as the invoking user) downloads Alpine's minirootfs for the release pinned in [`os/ALPINE_VERSION`](../../os/ALPINE_VERSION) (3.25; the mirror had 3.25.0 on 2026-12-13), checks its SHA-256 and its GPG signature against [`os/keys/alpine/`](../../os/keys/alpine), unpacks it as the **builder**, and starts it as a throwaway LXC container with the work directory bind-mounted at `/work` and the build machine's network (`lxc.net.0.type = none`). Inside it, as root, [`os/assemble`](../../os/assemble) runs `apk` for the packages in [`os/packages/`](../../os/packages), so every file has its real owner (no `fakeroot`, no `-all-root`), builds the initramfs and the slot's boot files, runs `mksquashfs -comp zstd`, and lays the image out with `mkfs.vfat -C`, `mcopy`, `sfdisk` and `dd` (no loop devices). Outputs: a slot archive (`boot/`, `rootfs.squashfs`, `VERSION`, `MANIFEST.sha256`), the image with partitions 1 and 2 (`.img`, `.img.zst`) and `SHA256SUMS`.

* **Unprivileged and idmapped, like `container/build`** (`root:100000:65536`, `lxc.rootfs.options = idmap=container`, the work directory mounted with `idmap=container`); `OS_BUILD_PRIVILEGED=1` is the test-only seam for hosts that cannot start unprivileged LXC (a Claude sandbox), `OS_BUILD_EMULATED=1` lets arm64 build on x86_64 through qemu-user binfmt.
* **The builder runs with `lxc.apparmor.profile = unconfined`.** apk-tools 3 runs package scripts in a private mount namespace and bind-mounts `/proc` and `/dev` into the new root; the default `lxc-container-default-cgns` profile refuses it with `EACCES`, and every script then fails with `execve: No such file or directory` (found 2026-12-13 on an Ubuntu-derived host). The builder is throwaway and builds nothing it does not trust.
* **Kernel and packages.** x86_64 uses `linux-lts` (7.3.8 in Alpine 3.25.0), arm64 `linux-rpi` (6.18.66) with `raspberrypi-bootloader`. `linux-firmware-none` satisfies the kernels' `linux-firmware-any` without about 860 MiB of firmware. `apk-tools` stays in the image because `alpine-base` depends on it. Size on 2026-12-13: the arm64 squashfs is about 43 MiB and the x86_64 one about 128 MiB (all of `linux-lts`'s modules), under the 150 MiB target.

# Boot flow

1. **Firmware.** arm64 (Compute Module 3+, MBR): `bootcode.bin`, `start.elf` and `fixup.dat` on partition 1, then `config.txt`, which has the hardware lines of [`config/boot_config.txt`](../../config/boot_config.txt) (no comments, no `[pi4]`) followed by `[all] os_prefix=slot_a/` and `[tryboot] os_prefix=slot_b/`; the firmware loads `kernel8.img`, `initramfs`, the DTB, `overlays/` and `cmdline.txt` from `slot_a/`. Whether `os_prefix` also applies to `cmdline.txt` and the overlays on a CM3+ is the open **go/no-go** ([`os/HARDWARE_TEST.md`](../../os/HARDWARE_TEST.md); **not run**). x86_64 (GPT, UEFI only): `EFI/BOOT/BOOTX64.EFI` is a copy of the committed slot's unified kernel image `slot_a/amplipi.efi` (`efi-mkuki` with the `systemd-efistub` stub).
2. **Initramfs** ([`os/initramfs/init`](../../os/initramfs/init), busybox `sh`; log lines start with `amplipi-init:` on the console and `/dev/kmsg`): reads `amplipi.slot=a|b` (and on arm64 `amplipi.diskid=0x...`) from the command line; finds the boot disk (x86_64: the `LoaderDevicePartUUID` EFI variable the stub sets names partition 1, verified in OVMF; arm64: the disk whose MBR identifier equals `amplipi.diskid`, read with `blkid -p -s PTUUID`, which `os/tests/check-image` checks against the image); mounts partition 1 read-only to read `amplipi/committed` and writes `/run/amplipi/{committed,trial,slot}`; mounts the slot's squashfs (partition 2 for `a`, 3 for `b`) at `/run/lower`; mounts partition 4 if it is ext4 labelled `amplipi-data` (`e2fsck -p`, then `noatime,prjquota` at `/run/data`; never formats; `boot-status` is `OK`, `DATA_MISSING` or `DATA_FAILED`); puts a 64 MiB tmpfs under an overlay as the root; moves `/dev /proc /sys /run` into it, binds the persisted paths and `exec switch_root`. Any failure prints the error and the kernel's last lines, waits 10 s and reboots, which on a trial boot falls back to the committed slot. Hooks for later steps: `/lib/amplipi/partition.sh` (step 06) and `/lib/amplipi/trial.sh` (step 08) are sourced if they exist.
3. **OpenRC** ([`os/rootfs/`](../../os/rootfs) over the Alpine root): `sysinit` `devfs dmesg udev udev-trigger hwdrivers modules`; `boot` `localmount hostname sysctl bootmisc syslog cgroups seedrng amplipi-clock`; `default` `networking amplipi-bridge chronyd amplipi-users dropbear lxcfs local`; `shutdown` `killprocs`. `rc_cgroup_mode="unified"`. `local` runs last and prints `amplipi: default runlevel reached` on the console (what the QEMU test waits for).

# Partitions, mounts and persisted paths

Partition 1 (256 MiB FAT32, label `AMPLIPIBOOT`, ESP on x86_64) and 2 (512 MiB raw squashfs, slot A) are in the image; 3 and 4 do not exist until step 06. The image is mounted at runtime only as: `/run/lower` (squashfs, read-only), the overlay `/` on a 64 MiB tmpfs, `/run/data` (partition 4, if any) and these binds from it, the explicit list in `init`: `/data/host/ssh/dropbear` to `/etc/dropbear`, `/data/host/ssh/pi_authorized_keys` to `/home/pi/.ssh/authorized_keys`, `/data/host/machine-id` to `/etc/machine-id`, `/data/updater` to `/var/lib/amplipi-updater`. `/data` is a symlink to `/run/data`. Partition 1 is mounted read-only only during the initramfs, so nothing writes to partitions 1 or 2 at runtime. `amplipi-clock` keeps the clock from running backwards without an RTC (newest of `BUILD_TIME` in `/etc/amplipi-os-release` and `/data/host/clock`, saved at shutdown).

* **Network.** `br0` takes the DHCP address, so the container can later get its own on the LAN; `amplipi-bridge` picks the first wired interface (it has `/sys/class/net/<if>/device` and no `wireless`) and writes `/run/amplipi/interfaces`, which `networking` reads through `cfgfile` in `/etc/conf.d/networking` (Alpine's `networking` script supports it).
* **Users.** `pi` (uid 1000, group `wheel`, `doas` with `permit persist :wheel`) is appended by the build, not shipped as a `passwd` file, so the users packages create keep their ids; it is locked until `amplipi-users` sets the hash in `/var/lib/amplipi-updater/pi.hash` with `chpasswd -e` at every boot. Busybox `passwd` writes `$6$` hashes (checked 2026-12-13). `dropbear` listens on 2222 without root login (`-p 2222 -w`, options checked against `dropbear -h` of 2026.94).
* **Trust.** `/etc/amplipi-updater/keys/` holds `os/keys/*.pub` plus `--extra-keys`; the build warns when there are none (no key is committed yet, see [`os/keys/README.md`](../../os/keys/README.md)).
* **Kernel facts checked from the packages' configs (2026-12-13).** `linux-lts` has `squashfs`, `overlay`, `ext4`, `vfat`, `efivarfs`, the storage drivers and the quota formats as modules, so the initramfs loads them from per-arch lists (`os/initramfs/modules.*`, resolved with `modprobe --show-depends`; `nls_ascii` and `nls_cp437` because the FAT default charset is `ascii`, `quota_v2` because an ext4 with the `quota` feature will not mount without it). `linux-rpi` has MMC, ext4, vfat and NLS built in, `squashfs` and `overlay` as modules, `CONFIG_SQUASHFS_ZSTD=y`, the four overlays `config-hw.txt` names, `bcm2710-rpi-cm3.dtb`, an uncompressed arm64 `Image`, and the `raspberrypi-gpiomem` module (loaded from `/etc/modules`).

# Tests and what was not run

* `os/tests/check-image` (no root, no boot) and `os/tests/qemu-boot` (OVMF; `--with-data` adds a throwaway partition 4 and logs in over ssh to check mounts, partition write counters, the `br0` bridge, the udev rule and `lxc-checkconfig`) are wrapped by `tests/test_os_build.py`, which runs the real build only with `AMPLIPI_OS_BUILD_TEST=1`.
* `lxc-checkconfig` on both kernels reports nothing missing that LXC needs here; it lists `CONFIG_IP_NF_TARGET_MASQUERADE` and the IPv6 one as missing on both (LXC's own NAT bridge, unused), `PACKET_DIAG`/`NETLINK_DIAG` on `linux-rpi` (CRIU, unused), and cgroup v1 controllers on a cgroup v2 host. It needs `zgrep` (`gzip` is in the image for it) and, on `linux-lts`, the `configs` module (in `/etc/modules`). It warns that `newuidmap` is not setuid-root: Alpine's `shadow-subids` gives it file capabilities, which the squashfs keeps.
* **Not run: any arm64 boot.** The arm64 image is built (through qemu-user on x86_64 here) and passes `check-image`, but booting it needs a CM3+; the `os_prefix`/tryboot go/no-go, the DTB the CM3+ loads and `/dev/gpiomem`'s node name are untested.

[^step-05]: Step 05: Alpine OS build and flashable images (the specification)
