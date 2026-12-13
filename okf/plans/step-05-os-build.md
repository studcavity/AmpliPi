---
type: Playbook
title: "Step 05: Alpine OS build and flashable images"
description: Specification for os/build, which builds the read-only Alpine host (slot boot files and root squashfs) as root in a throwaway container, and flashable images for arm64 and x86_64 using os_prefix slot directories, plus the QEMU boot test and the CM3+ go/no-go.
tags: [plan, os, alpine, boot, image]
status: draft
sources:
  - id: boot-config
    resource: https://github.com/studcavity/AmpliPi/blob/main/config/boot_config.txt
    title: config/boot_config.txt
  - id: review
    resource: review-2026-12-13.md
    title: Review of the OS and container plan (decisions and validation results)
  - id: pi-config
    resource: https://raspberrypi.com/documentation/computers/config_txt.html
    title: Raspberry Pi config.txt documentation (os_prefix, tryboot)
generated: { by: "claude-code/claude-opus-5-5", at: "2026-12-13T00:00:00Z" }
---

`os/build` turns a pinned Alpine release into (1) an OS **slot archive** (the slot's boot files and its root filesystem as a squashfs) and (2) a flashable disk image holding partitions 1 (boot, with slot A's boot files in `slot_a/`) and 2 (slot A's squashfs). The host is read-only: its root is the squashfs under a size-capped tmpfs overlay, and only an explicit list of paths persists on the data partition. Part of [the OS and container plan](../operations/os-and-container-plan.md); read its partition and "where writes go" tables first, and the review's decisions and validation results.[^review]

# Context

* Depends on: nothing in steps 02-04 (can run in parallel with them, but merges after). Branch slug: `05-os-build`. Commit type: `feat:`.
* The initramfs here mounts partition 4 if it exists; creating partitions 3 and 4 is [step 06](step-06-first-boot-partitioning.md). The updater service file is added here but its binary arrives in step 07: until then the service is absent from the image (do not ship a stub). Trial-boot handling (the watchdog) is step 08; this step only provides the hook.
* Testable: x86_64 build and boot in QEMU with OVMF; arm64 build natively on an arm64 machine (CI: `ubuntu-24.04-arm`). Booting arm64 needs a CM3+: the go/no-go below.
* CM3+ only (32 GB eMMC). The CM4 is out of scope: no CM4 DTB, no `[pi4]` section.

# Read first

* The plan's Decisions (partitions, writes, container networking, x86_64 notes) and [the review](review-2026-12-13.md) (decisions A1, N1; validation results A4, A9, A14, A15).
* `config/boot_config.txt` (overlays the Pi needs: I2C, I2S, SPI1/SPI2, UART, preamp reset/boot GPIOs, HiFiBerry DAC), `config/modules.conf` (`i2c-dev`, `snd-aloop`), `config/sound.conf` (`snd_aloop` options), `config/85-amplipi-usb-audio.rules`, `config/asound.conf`.[^boot-config] These are copied into the host here.
* Raspberry Pi `config.txt` documentation: `os_prefix`, `[tryboot]` conditional sections, `cmdline`, `initramfs`.[^pi-config]

# Interface

`os/build --arch arm64|x86_64 [--alpine 3.NN] [--version V] [--out DIR] [--extra-keys DIR] [--keep]`. Bash, `set -euo pipefail`, `--help`. The script itself runs as a normal user, but **assembles the root filesystem and the image as root inside a throwaway LXC container**, so every file gets its real owner (maintainer decision, review N1: a rootless `apk --usermode` install leaves every file owned by the builder, and `fakeroot` cannot intercept the statically linked `apk.static`). The builder is Alpine's official minirootfs for the pinned release and arch (`alpine-minirootfs-<version>-<arch>.tar.gz` from `dl-cdn.alpinelinux.org`), checked against its published SHA-256 and the `.asc` signature with Alpine's key in `os/keys/alpine/` before it is unpacked. It runs with the same LXC settings as `container/build`'s build container: unprivileged and idmapped, `lxc.net.0.type = none` (the build machine's network, no bridge), `lxc.init.cmd = /bin/sleep infinity`. The work directory is bind-mounted at `/work`, so sources go in and outputs come out with no copy step. No container daemon and no Incus: the maintainer wants LXC as the one container platform. Like `container/build`, `os/build` runs as root (`sudo`), needs `lxc` 5.0+ and the `root:100000:65536` subordinate ID range, and needs a machine of the target architecture; it exits with a clear error otherwise. Image assembly uses no loop devices (below), so it works in an unprivileged container. Default `--alpine` is pinned in `os/ALPINE_VERSION` (`3.25`, the current stable on 2026-12-13). `--version` defaults to `git describe --match 'os/*'` minus the prefix, or `0.0.0-dev`. `--extra-keys` adds trusted release public keys (tests use it for a throwaway key).

Outputs in `--out` (default `build/os/<arch>`):

* `slot/` and `amplipi-os-<version>-<arch>-slot.tar` of the same: `boot/` (the slot's boot files, below), `rootfs.squashfs`, `VERSION`, and `MANIFEST.sha256` (SHA-256 of every other file in the archive; step 08 checks a written slot against it).
* `amplipi-os-<version>-<arch>.img`: partitions 1 and 2, plus `.img.zst` compressed copy.
* `SHA256SUMS` for both.

# Root filesystem

All inside the builder container, as root.

1. `apk --root $ROOTFS --initdb --arch <alpine arch> --keys-dir os/keys/alpine --repository <main> --repository <community> add` the package list in `os/packages/common` plus `os/packages/<arch>`. `os/keys/alpine/` holds Alpine's repository keys, copied from the `alpine-keys` package (record the version in a README there), so trust comes from the repo, not from the builder image. Every package below was checked to exist for both architectures in Alpine 3.25 on 2026-12-13:[^review]
   * common: `alpine-base openrc busybox-openrc ca-certificates chrony dropbear doas lxc lxcfs e2fsprogs dosfstools sfdisk kmod iproute2 bridge-utils eudev` (`curl` only if the updater shells out to it; it should not).
   * arm64: `linux-rpi raspberrypi-bootloader` (6.18 and 1.20261203 at the time; `bootcode.bin` comes from the dependency `raspberrypi-bootloader-common`).
   * x86_64: `linux-lts efibootmgr`.
   * Build tools, installed in the builder only: `squashfs-tools mtools dosfstools sfdisk busybox-static pax-utils`, and for x86_64 `efi-mkuki systemd-efistub`. Install `systemd-efistub` explicitly: it is `efi-mkuki`'s default stub provider (priority 100 over `stubbyboot-efistub`) and the one documented to set `LoaderDevicePartUUID`, which step 2 of the initramfs needs.
   No Python, no compilers, no package manager cache in the result (`rm -rf $ROOTFS/var/cache/apk/*`). Keep `apk` itself out of the image if possible (there is no runtime install); if a package depends on it, keep it and say so.
2. **Device manager: `eudev`.** Step 07's udev rule gives the device nodes passed to the container (I2C, SPI, GPIO, serial, sound, USB) the container's mapped groups, including nodes that appear later (USB audio, the RTL-SDR dongle), so a real udev is needed; use `eudev` and convert `config/85-amplipi-usb-audio.rules` for it (**verify** the rule works unchanged).
3. Copy `os/rootfs/` over `$ROOTFS`, and copy host configuration from `config/`: `modules.conf` to `/etc/modules` (arm64: also `raspberrypi-gpiomem`, the module behind `/dev/gpiomem`, which `RPi.GPIO` in the container uses; it is a module in `linux-rpi` 6.18), `sound.conf` to `/etc/modprobe.d/sound.conf`.
4. Enable OpenRC services: `sysinit`: `devfs dmesg udev udev-trigger hwdrivers modules`; `boot`: `hostname sysctl bootmisc syslog cgroups`; `default`: `networking chronyd amplipi-users dropbear lxcfs` (no container daemon: the updater, step 07, starts the container with `lxc-start`). Use busybox `syslogd` with in-memory ring buffer only (`SYSLOGD_OPTS="-C512"`), never a log file. Set `rc_cgroup_mode="unified"` in `/etc/rc.conf` (step 07's LXC configuration uses cgroup v2 device rules). **Verify** `lxc-checkconfig` reports no missing kernel feature on both kernels (user namespaces, veth, cgroup v2, idmapped mounts on ext4).
5. `mksquashfs $ROOTFS rootfs.squashfs -comp zstd -noappend` (no `-all-root`: ownership is real). `linux-rpi` 6.18 has `CONFIG_SQUASHFS_ZSTD=y`; **verify** `linux-lts` too, or use `xz`. A trial arm64 root with the main packages came to 66 MiB on 2026-12-13.

`os/rootfs/` contents (each small; comment the why in one line):

* `/etc/hostname`: `amplipi-host`. `/etc/hosts`.
* `/etc/network/interfaces`: `lo`, and `br0` with `bridge-ports` set at boot (below), `iface br0 inet dhcp`. The bridge keeps the physical port's MAC (the lowest port MAC; nothing else is attached at boot), so the host keeps the unit's existing DHCP reservation; the container gets its own MAC (step 07). A boot script `/etc/init.d/amplipi-bridge` (before `networking`) picks the first wired interface (`/sys/class/net/*/device` exists and it is not wireless) and writes it into a runtime copy of the interfaces file in `/run`; `networking` uses that copy (`INTERFACES` conf or a symlink: **verify** Alpine's ifupdown-ng option). Manual static IP settings come in step 11.
* `/etc/fstab`: only `proc`, `sysfs`, `devpts`, `tmpfs /tmp size=32m`, `cgroup2`. Root and data mounts are done by the initramfs.
* `/etc/chrony/chrony.conf`: public pool, `makestep 1 -1`, no drift file on disk (`driftfile` omitted).
* `/etc/init.d/amplipi-clock`: at boot set the clock to the newest of the build time (`/etc/amplipi-os-release` `BUILD_TIME`) and `/data/host/clock`; at shutdown save the time to `/data/host/clock`. The Pi has no RTC, and TLS fails with a 1970 clock.
* Users and SSH (the system password is shared with the container and managed by the updater, step 07):
  * `/etc/passwd`, `/etc/group`, `/etc/shadow`: user `pi` (uid 1000, home `/home/pi`, shell `/bin/ash`, groups `wheel`), password locked (`!`) in the squashfs. `/etc/doas.d/amplipi.conf`: `permit persist :wheel`.
  * `/etc/init.d/amplipi-users` (before `dropbear`): if `/var/lib/amplipi-updater/pi.hash` exists, set it with `chpasswd -e` (`pi:<hash>` on stdin); `/etc/shadow` is on the tmpfs layer, so this runs every boot. Without the data partition `pi` stays locked.
  * Busybox `passwd` already writes SHA-512 crypt (`$6$`) hashes: Alpine builds it with `CONFIG_FEATURE_DEFAULT_PASSWD_ALGO="sha512"` (checked 2026-12-13), so no wrapper is needed.
  * `/etc/conf.d/dropbear`: `DROPBEAR_OPTS="-p 2222 -w"` (port 2222, no root login; password and key logins for `pi`; **verify** the options against `dropbear -h` of the packaged version). Port 22 is left for the container (the updater forwards it, step 07). Host keys and `pi`'s `authorized_keys` persist on the data partition (initramfs step 8).
* `/etc/amplipi-os-release`: `VERSION=`, `ARCH=`, `BUILD_TIME=` (epoch), `GIT_COMMIT=`.
* `/etc/amplipi-updater/keys/`: the trusted release public keys from `os/keys/*.pub` (plus `--extra-keys`). They live in the squashfs; the data partition can add trust only through a key endorsed by one of them (step 07).
* `/etc/subuid`, `/etc/subgid`: `root:100000:65536`, the range step 07's container maps to. If root has subordinate ranges, LXC maps through `newuidmap`, which refuses anything outside them (seen with LXC 6.0.6 on 2026-12-13); listing the range makes both paths work.
* `/etc/sysctl.d/amplipi.conf`: `kernel.panic=10` (reboot 10 s after a panic, so a trial boot falls back).

# Initramfs

Custom, small, built by `os/initramfs/build-initramfs`: a static busybox (`busybox-static`), plus `blkid`, `sfdisk`, `e2fsck`, `mkfs.ext4`, `resize2fs` (not used yet) copied with their libraries (`lddtree` from `pax-utils`), the kernel modules needed before root (`squashfs` and `overlay`, both modules in `linux-rpi` 6.18; `ext4` and `vfat` are built in there; plus `nls_cp437`, `nls_iso8859_1` and storage drivers not built in: **verify** with the kernel config; for x86_64 include `nvme`, `ahci`, `sd_mod`, `usb_storage`, `xhci_pci`, `virtio_blk`, `virtio_scsi`), and `os/initramfs/init`.

`os/initramfs/init` (busybox `sh`, `set -eu`, every step logged to `/dev/kmsg` with the prefix `amplipi-init:`):

1. Mount `proc`, `sys`, `devtmpfs`. Parse the kernel command line: `amplipi.slot=a|b`, and on arm64 `amplipi.diskid=0xXXXXXXXX` (the MBR disk identifier, written into `cmdline.txt` when a slot is placed).
2. Find the boot disk: x86_64: read the EFI variable `LoaderDevicePartUUID-4a67b082-0a4c-41cf-b6c7-440b29bb8c4f` set by the systemd stub (the first 4 bytes of the efivarfs file are attributes, the rest is UTF-16); it names partition 1 for both slots; find it with `blkid` and take its parent disk. arm64: the disk whose MBR identifier equals `amplipi.diskid` (`blkid -p` on each `/dev/mmcblk*`/`/dev/sd*` disk; poll up to 10 s for the device to appear). Fail (step 10) if none or more than one disk matches.
3. Mount partition 1 read-only at `/run/boot`, read `amplipi/committed` (missing means `a`), write it to `/run/amplipi/committed`, and write `/run/amplipi/trial` (`1` when the booted slot differs from the committed one, else `0`). If `/lib/amplipi/trial.sh` exists and this is a trial, source it (step 08 adds it). Unmount partition 1.
4. Hook for step 06 (`/lib/amplipi/partition.sh`, absent in this step: skip if missing).
5. Mount the slot's root partition (2 for `a`, 3 for `b`) read-only as squashfs at `/run/lower`. A slot partition that does not hold a squashfs is a failure (step 10).
6. If partition 4 exists and is ext4 labelled `amplipi-data`: `e2fsck -p` (exit codes 0-1 continue; 2 reboot; 4 or more: continue **without** data and write `DATA_FAILED` to `/run/amplipi/boot-status`), then mount at `/run/data` with `noatime,prjquota`. If it does not exist, continue without data (`DATA_MISSING`). Never format here.
7. Mount a tmpfs at `/run/upper` (`size=64m`: a host process that writes too much gets ENOSPC instead of exhausting RAM), make `upper` and `work`, and mount `overlay` at `/newroot` (`lowerdir=/run/lower,upperdir=/run/upper/upper,workdir=/run/upper/work`).
8. Move `/run/lower`, `/run/data`, `/run/upper` and `/run/amplipi` under `/newroot/run/...` (`mount --move`, or copy the small `/run/amplipi` files). If data is mounted, bind the persisted paths (create the source directories on first use): `/data/host/ssh/dropbear` to `/etc/dropbear` (host keys), `/data/host/ssh/pi_authorized_keys` to `/home/pi/.ssh/authorized_keys`, `/data/host/machine-id` to `/etc/machine-id`, `/data/updater` to `/var/lib/amplipi-updater`. Write `/run/amplipi/boot-status` (`OK`, `DATA_MISSING`, `DATA_FAILED` or `PARTITION_REFUSED`) and `/run/amplipi/slot` (`a`/`b`), which the updater reads.
9. `exec switch_root /newroot /sbin/init`.
10. On any failure before that: print the error to the console and `/dev/kmsg`, wait 10 s, reboot (`reboot -f`); on a trial boot this falls back to the committed slot.

# Slot contents

`boot/` in the slot archive:

* arm64: `kernel8.img` (`linux-rpi`'s `vmlinuz-rpi`, an uncompressed arm64 `Image`, checked 2026-12-13), `initramfs`, `bcm2710-rpi-cm3.dtb` (shipped in `linux-rpi`; the DTB a CM3+ uses: **verify** on hardware), `overlays/` with only the overlays `config-hw.txt` uses (`hifiberry-dac`, `i2s-gpio28-31`, `spi1-2cs`, `spi2-2cs`, all present in `linux-rpi` 6.18) and their dependencies, `cmdline-a.txt` and `cmdline-b.txt` (`console=serial0,115200 console=tty1 amplipi.slot=<a|b> amplipi.diskid=@DISKID@ quiet`), and `config-hw.txt`: the lines of `config/boot_config.txt` without comments and without the `[pi4]` section, plus `arm_64bit=1`, `enable_uart=1`, `kernel=kernel8.img`, `initramfs initramfs followkernel`.
* x86_64: `amplipi-a.efi` and `amplipi-b.efi`, UKIs built with `efi-mkuki` from the kernel, initramfs and command line `amplipi.slot=<a|b> console=ttyS0,115200 console=tty0 quiet`.

The slot letter is in the command line, so the archive carries both variants and **placing** a slot picks one: copy `boot/` to `slot_<x>/` on partition 1, rename `cmdline-<x>.txt` to `cmdline.txt` with `@DISKID@` replaced by the disk's own identifier (the build uses the image's; step 08's installer uses the value from `/proc/cmdline`, so an updated slot always finds its own disk: review B1), or `amplipi-<x>.efi` to `amplipi.efi`, and delete the other variant. Write the squashfs to the slot's partition. Keep this simple: two small files, not a templating system.

Shared files at the root of partition 1, written only at image build (updating them is out of scope):

* arm64: `bootcode.bin`, `start.elf`, `fixup.dat` from the bootloader packages; `config.txt`, generated as the committed slot's `config-hw.txt` followed by

  ```
  [all]
  os_prefix=slot_a/
  [tryboot]
  os_prefix=slot_b/
  ```

  (the two names swapped when `b` is committed). The firmware prefixes `os_prefix` to the kernel, initramfs, `cmdline.txt`, DTBs and overlays; **verify** on a CM3+ that it applies to `cmdline.txt` and the overlays (go/no-go below), and if it does not, add explicit `cmdline=` lines per section. Hardware lines are shared by both slots, so a new OS's `config-hw.txt` takes effect at commit.
* x86_64: `EFI/BOOT/BOOTX64.EFI`, a copy of the committed slot's `amplipi.efi`.
* Both: `amplipi/committed`, one line, `a`.

# Disk image

Assemble with file-based tools (no loop devices): create the FAT filesystem as a file (`mkfs.vfat -C`), fill it with `mcopy -s -i`, lay out the image with `sfdisk` on the image file, and `dd conv=notrunc` the filesystem and the squashfs into place. Partitions are 1 MiB aligned.

* arm64 (MBR, disk identifier random per build and written into `slot_a/cmdline.txt`): p1 256 MiB FAT32 (type `0x0c`), label `AMPLIPIBOOT`, holding the shared files and `slot_a/`; p2 512 MiB type `0x83` holding slot A's squashfs, no filesystem around it.
* x86_64 (GPT): p1 256 MiB EFI system partition, label `AMPLIPIBOOT`, holding `EFI/BOOT/BOOTX64.EFI`, `slot_a/amplipi.efi` and `amplipi/committed`; p2 512 MiB, Linux filesystem type, slot A's squashfs.

# Tests

* `os/tests/qemu-boot` (x86_64): copies the image, extends it to 8 GiB (`truncate`), boots `qemu-system-x86_64 -machine q35 -m 1024` with OVMF (`ovmf` package; KVM if `/dev/kvm` exists), serial console to a log file, user networking with `hostfwd=tcp::2222-:2222` (host SSH). Pass when the console log shows OpenRC reaching the `default` runlevel and `lxcfs` started, within 180 s. Without step 06 there is no data partition: expect `DATA_MISSING` in the log, and that is a pass for this step.
* `os/tests/check-image`: inspects an image without booting: partition table type and sizes, p1 label, `config.txt` (arm64: hardware lines, `os_prefix` lines), `amplipi/committed`, every file of `slot_a/`, `cmdline.txt` carrying the image's disk identifier, p2 is a squashfs (`unsquashfs -s`) that lists `/sbin/init` and has no `/var/cache/apk/*` files; ownership: print every path in the squashfs not owned by root and check that at least one service directory (for example chrony's) has its service owner; prints the 10 largest files.
* Report the squashfs and image sizes in the PR (target: squashfs under 150 MiB; not a gate).

# CM3+ go/no-go (hardware; the maintainer or someone with a unit)

Write `os/HARDWARE_TEST.md` with exact steps, and record results in the PR or a follow-up:

1. Flash the arm64 image with `scripts/image_pi`. It boots to the `default` runlevel (serial console).
2. Tryboot into slot B by hand: create p3 (or use step 06), `dd` p2 onto it, copy `slot_a/` to `slot_b/` on p1 with `amplipi.slot=b` in its `cmdline.txt`; run `reboot '0 tryboot'` (busybox `reboot` does not pass the argument: use a tiny helper calling the `reboot` syscall with `LINUX_REBOOT_CMD_RESTART2` and `"0 tryboot"`; the kernel passes the partition through `bcm2835_wdt` and the one-shot flag through the firmware mailbox). Pass if `/run/amplipi/slot` says `b`, `/proc/cmdline` is `slot_b/`'s, and after a plain reboot it says `a` again.
3. Record what the firmware does when `config.txt` is missing or truncated (rename it away, boot), which step 08's commit must survive.
4. With the container running (after step 07): `free -m` shows at least 150 MiB available (and record the RSS of LXC's monitor process and `lxcfs`); inside the container `/sys/firmware/devicetree/base/model` reads the CM3+ model, `/proc/cpuinfo` has its `Hardware`/`Revision`/`Model` lines, `RPi.GPIO` can drive the preamp reset pin and Adafruit Blinka's `import board` detects the board.

If step 2 fails on a CM3+, stop and report: the A/B design needs a different mechanism on that hardware (U-Boot with a boot counter is the next candidate).

# Deliverables

`os/build`, `os/ALPINE_VERSION`, `os/packages/*`, `os/rootfs/**`, `os/initramfs/*`, `os/keys/alpine/*`, `os/tests/{qemu-boot,check-image}`, `os/README.md`, `os/HARDWARE_TEST.md`. `CHANGELOG.md` (`System`: new Alpine host OS images). OKF: a new page `okf/operations/host-os.md` describing what now exists (boot flow, partitions, mounts, persisted paths), step ticked in the plan. Leave `config/boot_config.txt` and the other `config/` files in place (the Raspberry Pi OS install path uses them until step 10) but note in each that the host OS copies it.

# Acceptance criteria

- [ ] `os/build --arch x86_64` and `--arch arm64` succeed (each on its own architecture) and produce the listed outputs, with real file ownership in the squashfs.
- [ ] `os/tests/check-image` passes for both; `os/tests/qemu-boot` passes for x86_64.
- [ ] Nothing on the host writes to a disk at runtime except the explicitly bind-mounted paths (check: after boot in QEMU, `mount` shows only those binds and `/run/data` as writable disk mounts).
- [ ] The CM3+ go/no-go procedure is written; whether it ran is stated.

# Out of scope

Creating partitions 3-4 (step 06), the updater binary (07), installing OS updates and trial-boot handling (08), the display (09), publishing (10), static IP (11), the CM4, updating `bootcode.bin`/`start.elf` on partition 1.

[^review]: Review of the OS and container plan (decisions and validation results)
[^boot-config]: config/boot_config.txt
[^pi-config]: Raspberry Pi config.txt documentation (os_prefix, tryboot)
