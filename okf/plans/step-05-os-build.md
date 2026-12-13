---
type: Playbook
title: "Step 05: Alpine OS build and flashable images"
description: Specification for os/build, which produces the read-only Alpine host (squashfs, initramfs, slot files) and flashable images for arm64 and x86_64, plus the QEMU boot test and the CM3+ go/no-go.
tags: [plan, os, alpine, boot, image]
status: draft
sources:
  - id: boot-config
    resource: https://github.com/studcavity/AmpliPi/blob/main/config/boot_config.txt
    title: config/boot_config.txt
  - id: pi-config
    resource: https://raspberrypi.com/documentation/computers/config_txt.html
    title: Raspberry Pi config.txt documentation (autoboot.txt)
generated: { by: "claude-code/claude-opus-5-5", at: "2026-12-13T00:00:00Z" }
---

`os/build` turns a pinned Alpine release into (1) the files of one OS slot (kernel, initramfs, `rootfs.squashfs`, boot config) and (2) a flashable disk image holding partitions 1 and 2. The host is read-only: its root is the squashfs under a size-capped tmpfs overlay, and only an explicit list of paths persists on the data partition. Part of [the OS and container plan](../operations/os-and-container-plan.md); read its partition and "where writes go" tables first.

# Context

* Depends on: nothing in steps 02-04 (can run in parallel with them, but merges after). Branch slug: `05-os-build`. Commit type: `feat:`.
* The initramfs here mounts partitions 3 and 4 if they exist; creating them is [step 06](step-06-first-boot-partitioning.md). The updater service file is added here but its binary arrives in step 07: until then the service is absent from the image (do not ship a stub).
* Testable: x86_64 build and boot in QEMU with OVMF; arm64 build natively on an arm64 machine (or with `qemu-user-static` binfmt, slowly). Booting arm64 needs a CM3+: the go/no-go below.

# Read first

* The plan's Decisions (partitions, writes, container networking, x86_64 notes).
* `config/boot_config.txt` (overlays the Pi needs: I2C, I2S, SPI1/SPI2, UART, preamp reset/boot GPIOs, HiFiBerry DAC), `config/modules.conf` (`i2c-dev`, `snd-aloop`), `config/sound.conf` (`snd_aloop` options), `config/85-amplipi-usb-audio.rules`, `config/asound.conf`.[^boot-config] These move to the host here.
* Alpine wiki pages on `apk.static`, diskless/`lbu` (for background; we do not use `lbu`), and the `linux-rpi`, `raspberrypi-bootloader`, `incus`, `efi-mkuki` packages (**verify** each name and that it exists for the target arch with `apk search -x <name>` against the pinned release).
* Raspberry Pi `config.txt` and `autoboot.txt` documentation.[^pi-config]

# Interface

`os/build --arch arm64|x86_64 [--alpine 3.NN] [--version V] [--out DIR] [--extra-keys DIR]`. Bash, `set -euo pipefail`, `--help`. Runs **without root** (CI and dev machines), using `apk.static --root` with `--usermode` if supported (**verify**), or `fakeroot`/user namespaces (`unshare -r`) otherwise; document which in `os/README.md`. Default `--alpine` is pinned in `os/ALPINE_VERSION` (one line, for example `3.25`; **verify** it is the current stable). `--version` defaults to `git describe --match 'os/*'` minus the prefix, or `0.0.0-dev`. `--extra-keys` adds trusted release public keys (tests use it for a throwaway key).

Outputs in `--out` (default `build/os/<arch>`):

* `slot/`: the files of one slot (below), and `amplipi-os-<version>-<arch>-slot.tar` of the same.
* `amplipi-os-<version>-<arch>.img`: partitions 1 and 2, plus `.img.zst` compressed copy.
* `SHA256SUMS` for both.

# Root filesystem

1. Download `apk-tools-static` for the build machine's arch from the pinned release and verify its signature with the Alpine keys committed in `os/keys/alpine/` (copy them from an Alpine install or `alpine-keys`; record their source).
2. `apk.static --arch <alpine arch> --root $ROOTFS --initdb --keys-dir os/keys/alpine --repository <main> --repository <community> add` the package list in `os/packages/common` plus `os/packages/<arch>`. Starting list (**verify** names):
   * common: `alpine-base openrc busybox-openrc ca-certificates chrony dropbear doas incus incus-client lxcfs e2fsprogs dosfstools sfdisk kmod iproute2 bridge-utils curl` (curl only if the updater shells out to it; drop otherwise).
   * arm64: `linux-rpi raspberrypi-bootloader`.
   * x86_64: `linux-lts efibootmgr efi-mkuki` (the last one is build-only: install it on the build machine, not in the rootfs).
   No Python, no compilers, no package manager cache in the result (`rm -rf $ROOTFS/var/cache/apk/*`). Keep `apk` itself out of the image if possible (there is no runtime install); if a package depends on it, keep it and say so.
3. Copy `os/rootfs/` over `$ROOTFS` (files listed below), and move host configuration out of `config/`: `modules.conf` to `/etc/modules`, `sound.conf` to `/etc/modprobe.d/sound.conf`, the USB-audio udev rule converted for the device manager in use (Alpine uses `mdev` or `eudev`: Incus needs `eudev` for device hotplug? **verify** and pick one; document why).
4. Enable OpenRC services: `sysinit`: `devfs dmesg mdev|udev hwdrivers modules`; `boot`: `hostname sysctl bootmisc syslog cgroups`; `default`: `networking chronyd amplipi-users dropbear incusd`. Use busybox `syslogd` with in-memory ring buffer only (`SYSLOGD_OPTS="-C512"`), never a log file. Set `rc_cgroup_mode="unified"` in `/etc/rc.conf` (Incus needs cgroup v2).
5. `mksquashfs $ROOTFS rootfs.squashfs -comp zstd -noappend -all-root` (use `xz` if the kernel lacks `CONFIG_SQUASHFS_ZSTD`; **verify** in the kernel config shipped by the package).

`os/rootfs/` contents (each small; comment the why in one line):

* `/etc/hostname`: `amplipi-host`. `/etc/hosts`.
* `/etc/network/interfaces`: `lo`, and `br0` with `bridge-ports` set at boot (below), `iface br0 inet dhcp`. A boot script `/etc/init.d/amplipi-bridge` (before `networking`) picks the first wired interface (`/sys/class/net/*/device` exists and it is not wireless) and writes it into a runtime copy of the interfaces file in `/run`; `networking` uses that copy (`INTERFACES` conf or a symlink: **verify** Alpine's ifupdown-ng option).
* `/etc/fstab`: only `proc`, `sysfs`, `devpts`, `tmpfs /tmp size=32m`, `cgroup2`. The root, slot and data mounts are done by the initramfs.
* `/etc/chrony/chrony.conf`: public pool, `makestep 1 -1`, no drift file on disk (`driftfile` omitted).
* `/etc/init.d/amplipi-clock`: at boot set the clock to the newest of the build time (`/etc/amplipi-os-release` `BUILD_TIME`) and `/data/host/clock`; at shutdown save the time to `/data/host/clock`. The Pi has no RTC, and TLS fails with a 1970 clock.
* Users and SSH (the system password is shared with the container and managed by the updater, step 07):
  * `/etc/passwd`, `/etc/group`, `/etc/shadow`: user `pi` (uid 1000, home `/home/pi`, shell `/bin/ash`, groups `wheel`), password locked (`!`) in the squashfs. `/etc/doas.d/amplipi.conf`: `permit persist :wheel`.
  * `/etc/init.d/amplipi-users` (before `dropbear`): if `/var/lib/amplipi-updater/pi.hash` exists, set it with `chpasswd -e` (`pi:<hash>` on stdin); `/etc/shadow` is on the tmpfs layer, so this runs every boot. Without the data partition `pi` stays locked.
  * Make busybox `passwd` write SHA-512 crypt (`$6$`) hashes (**verify** Alpine's busybox default; pass `-a sha512` through a wrapper or config if needed), so the updater can read a password changed on the host.
  * `/etc/conf.d/dropbear`: `DROPBEAR_OPTS="-p 2222 -w"` (port 2222, no root login; password and key logins for `pi`). Port 22 is left for the container (the updater forwards it, step 07). Host keys and `pi`'s `authorized_keys` persist on the data partition (initramfs step 7).
* `/etc/amplipi-os-release`: `VERSION=`, `ARCH=`, `BUILD_TIME=` (epoch), `GIT_COMMIT=`.
* `/etc/amplipi-updater/keys/`: the trusted release public keys from `os/keys/*.pub` (plus `--extra-keys`). They live in the squashfs so the data partition can never add trust.
* `/etc/sysctl.d/amplipi.conf`: `kernel.panic=10` (reboot 10 s after a panic, so a trial boot falls back).

# Initramfs

Custom, small, built by `os/initramfs/build-initramfs`: a static busybox (`busybox-static`), plus `blkid`, `sfdisk`, `e2fsck`, `mkfs.ext4`, `mkfs.vfat`, `resize2fs` (not used yet) copied with their libraries (`lddtree` from `pax-utils`), the kernel modules needed before root (`squashfs`, `overlay`, `loop`, `ext4`, `vfat`, `nls_cp437`, `nls_iso8859_1`, plus storage drivers not built in: **verify** with `modinfo`/kernel config; for x86_64 include `nvme`, `ahci`, `sd_mod`, `usb_storage`, `xhci_pci`, `virtio_blk`, `virtio_scsi`), and `os/initramfs/init`.

`os/initramfs/init` (busybox `sh`, `set -eu`, every step logged to `/dev/kmsg` with the prefix `amplipi-init:`):

1. Mount `proc`, `sys`, `devtmpfs`. Parse the kernel command line: `amplipi.slot=a|b`, and on arm64 `amplipi.diskid=0xXXXXXXXX` (the MBR disk identifier set at image build).
2. Find the boot disk: x86_64: read the EFI variable `LoaderDevicePartUUID-4a67b082-0a4c-41cf-b6c7-440b29bb8c4f` set by the systemd stub inside the UKI (**verify** `efi-mkuki` uses the systemd stub; the first 4 bytes of the efivarfs file are attributes, the rest is UTF-16), find that partition with `blkid`, and its parent disk. arm64: the disk whose MBR identifier equals `amplipi.diskid` (`blkid -p` on each `/dev/mmcblk*`/`/dev/sd*` disk; poll up to 10 s for the device to appear). Fail (step 8) if none or more than one disk matches.
3. Mount the slot partition (2 for `a`, 3 for `b`) read-only at `/run/slot`; loop-mount `/run/slot/rootfs.squashfs` read-only at `/run/lower`.
4. Hook for step 06 (`/lib/amplipi/partition.sh`, absent in this step: skip if missing).
5. If partition 4 exists and is ext4 labelled `amplipi-data`: `e2fsck -p` (exit codes 0-1 continue; 2 reboot; 4 or more: continue **without** data and write `DATA_FAILED` to `/run/amplipi/boot-status`), then mount at `/run/data` with `noatime,prjquota`. If it does not exist, continue without data (`DATA_MISSING`). Never format here.
6. Mount a tmpfs at `/run/upper` (`size=64m`: a host process that writes too much gets ENOSPC instead of exhausting RAM), make `upper` and `work`, and mount `overlay` at `/newroot` (`lowerdir=/run/lower,upperdir=/run/upper/upper,workdir=/run/upper/work`).
7. Move `/run/slot`, `/run/lower`, `/run/data` and `/run/upper` under `/newroot/run/...` (`mount --move`). If data is mounted, bind the persisted paths (create the source directories on first use): `/data/host/ssh/dropbear` to `/etc/dropbear` (host keys), `/data/host/ssh/pi_authorized_keys` to `/home/pi/.ssh/authorized_keys`, `/data/host/machine-id` to `/etc/machine-id`, `/data/incus` to `/var/lib/incus`, `/data/updater` to `/var/lib/amplipi-updater`. Write `/run/amplipi/boot-status` (`OK`, `DATA_MISSING` or `DATA_FAILED`) and `/run/amplipi/slot` (`a`/`b`), which the updater reads.
8. `exec switch_root /newroot /sbin/init`. On any failure before that: print the error to the console and `/dev/kmsg`, wait 10 s, reboot (`reboot -f`); on a trial boot this falls back to the committed slot.

# Slot contents

* arm64: `bootcode.bin`, `start*.elf`, `fixup*.dat` (from `raspberrypi-bootloader`), the CM3+ and CM4 DTBs (`bcm2710-rpi-cm3.dtb`, `bcm2711-rpi-cm4.dtb`; **verify** names) and `overlays/` (only the ones `config.txt` uses plus their dependencies), the kernel as `kernel8.img`, `initramfs`, `rootfs.squashfs`, `VERSION`, `cmdline.txt` (`console=serial0,115200 console=tty1 amplipi.slot=<a|b> amplipi.diskid=<id> quiet`; the slot letter differs per slot, so the build writes `cmdline.txt` when placing the slot, and the step 08 installer rewrites it), `config.txt`: the lines of `config/boot_config.txt` plus `arm_64bit=1`, `kernel=kernel8.img`, `initramfs initramfs followkernel`, `enable_uart=1`. **Verify** that the CM3+ firmware boots a compressed arm64 kernel; if not, decompress it at build time.
* x86_64: `EFI/BOOT/BOOTX64.EFI` = a UKI built with `efi-mkuki` from the kernel, initramfs and command line `amplipi.slot=<a|b> console=ttyS0,115200 console=tty0 quiet` (so each slot's UKI is built at placement time, like `cmdline.txt`), plus `rootfs.squashfs` and `VERSION`.

Because the slot letter is baked into `cmdline.txt`/the UKI, the build produces the slot files for slot `a`; the `-slot.tar` carries both variants' boot command lines (`cmdline-a.txt`, `cmdline-b.txt`; for x86_64 `BOOTX64-a.EFI`, `BOOTX64-b.EFI`) and the installer picks one. Keep this simple: two small files, not a templating system.

# Disk image

Assemble with no root and no loop devices: create the FAT filesystems as files (`mkfs.vfat -C`), fill them with `mcopy -s -i`, lay out the image with `sfdisk` on the image file, and `dd conv=notrunc` the filesystem files into place. Partitions are 1 MiB aligned.

* arm64 (MBR, disk identifier random per build and written into `cmdline.txt`): p1 32 MiB FAT (type `0x0c`), label `AMPLIPIBOOT`, containing `autoboot.txt` and `bootcode.bin` (the CM3+ ROM loads `bootcode.bin` from the first FAT partition before it reads `autoboot.txt`; **verify** on hardware), p2 512 MiB FAT (`0x0c`) label `AMPLIPI_A`. `autoboot.txt`:

  ```
  [all]
  tryboot_a_b=1
  boot_partition=2
  [tryboot]
  boot_partition=3
  ```
* x86_64 (GPT): p1 32 MiB EFI system partition containing `EFI/BOOT/BOOTX64.EFI` (a copy of slot A's UKI), p2 512 MiB, also typed EFI system partition, label `AMPLIPI_A`.

# Tests

* `os/tests/qemu-boot` (x86_64): copies the image, extends it to 8 GiB (`truncate`), boots `qemu-system-x86_64 -machine q35 -m 1024` with OVMF (`ovmf` package; KVM if `/dev/kvm` exists), serial console to a log file, user networking with `hostfwd=tcp::2222-:2222` (host SSH). Pass when the console log shows OpenRC reaching the `default` runlevel and `incusd` started, within 180 s. Without step 06 there is no data partition: expect `DATA_MISSING` in the log, and that is a pass for this step.
* `os/tests/check-image`: inspects an image without booting: partition table type and sizes, labels, `autoboot.txt` content (arm64), presence of every slot file, the squashfs lists `/sbin/init` and has no `/var/cache/apk/*` files, and no file in the squashfs is larger than expected (prints the 10 largest).
* Report the squashfs and image sizes in the PR (target: squashfs under 150 MiB; not a gate).

# CM3+ go/no-go (hardware; the maintainer or someone with a unit)

Write `os/HARDWARE_TEST.md` with exact steps, and record results in the PR or a follow-up:

1. Flash the arm64 image with `scripts/image_pi`. It boots to the `default` runlevel (serial console).
2. Manually create p3 with a copy of p2's files whose `cmdline.txt` says `amplipi.slot=b`; run `reboot '0 tryboot'` (busybox `reboot` may not pass the argument: use a tiny helper calling the `reboot` syscall with `LINUX_REBOOT_CMD_RESTART2` and `"0 tryboot"`; **verify**). Pass if `/run/amplipi/slot` says `b`, then after a plain reboot it says `a` again.
3. With the container running (after step 07), `free -m` shows at least 150 MiB available.

If step 2 fails on a CM3+, stop and report: the plan's A/B design needs a different mechanism on that hardware.

# Deliverables

`os/build`, `os/ALPINE_VERSION`, `os/packages/*`, `os/rootfs/**`, `os/initramfs/*`, `os/keys/alpine/*`, `os/tests/{qemu-boot,check-image}`, `os/README.md`, `os/HARDWARE_TEST.md`. `CHANGELOG.md` (`System`: new Alpine host OS images). OKF: a new page `okf/operations/host-os.md` describing what now exists (boot flow, mounts, persisted paths), step ticked in the plan. Leave `config/boot_config.txt` and the other `config/` files in place (Pi OS installs still use them) but note in each that the host OS copies it.

# Acceptance criteria

- [ ] `os/build --arch x86_64` and `--arch arm64` succeed without root and produce the listed outputs.
- [ ] `os/tests/check-image` passes for both; `os/tests/qemu-boot` passes for x86_64.
- [ ] Nothing on the host writes to a disk at runtime except the explicitly bind-mounted paths (check: after boot in QEMU, `mount` shows only those binds and `/run/data` as writable disk mounts).
- [ ] The CM3+ go/no-go procedure is written; whether it ran is stated.

# Out of scope

Creating partitions 3-4 (step 06), the updater binary (07), installing OS updates (08), the display (09), publishing (10).

[^boot-config]: config/boot_config.txt
[^pi-config]: Raspberry Pi config.txt documentation (autoboot.txt)
