# CM3+ go/no-go (hardware)

Everything else in step 05 runs without hardware; this part cannot. Run it once on a Compute Module 3+ with 32 GB eMMC and record the
results in the PR or a follow-up. **Status: not run** (no unit was available when step 05 was written).

You need the arm64 image from `os/build` (or the release), a serial console (USB-serial on the CM3+ UART, 115200 8N1; `console=serial0`) and
a way to put the module in USB boot mode (`scripts/image_pi`, which needs `rpiboot`).

1. **Flash and boot.** `scripts/image_pi amplipi-os-<version>-arm64.img`. Pass if the serial console shows `amplipi-partition: state FRESH`
   (the initramfs creates partitions 3 and 4 on the first boot; `lsblk` should then show p3 of 512 MiB without a filesystem and p4 ext4
   `amplipi-data`, and `sfdisk -d` the same disk identifier as before), `amplipi-init: data: OK` and OpenRC reaching the default runlevel (`amplipi: default runlevel reached`), and
   `ssh -p 2222 pi@<unit>` is refused for want of a password (the account is locked until the updater sets one). Record `uname -r`,
   `cat /proc/device-tree/model` and `free -m`.
2. **Tryboot into slot B by hand.** After step 1 the unit has partition 3 (empty slot B, created by the initramfs): `dd if=/dev/mmcblk0p2 of=/dev/mmcblk0p3 bs=1M`. Mount partition 1 read-write (it is not mounted at runtime:
   `mount -t vfat /dev/mmcblk0p1 /mnt`), copy `slot_a/` to `slot_b/` and in `slot_b/cmdline.txt` change `amplipi.slot=a` to `amplipi.slot=b`
   (leave `amplipi.diskid`). Then request a one-shot tryboot reboot. Busybox `reboot` cannot pass the argument, so use this helper, built
   statically on another machine (for example `aarch64-linux-musl-gcc -static -o tryboot tryboot.c`) and copied over, because the host has no compiler:

   ```c
   #include <unistd.h>
   #include <sys/syscall.h>
   #include <linux/reboot.h>
   int main(void) {
     sync();
     return syscall(SYS_reboot, LINUX_REBOOT_MAGIC1, LINUX_REBOOT_MAGIC2, LINUX_REBOOT_CMD_RESTART2, "0 tryboot");
   }
   ```

   (`doas ./tryboot`; the kernel hands the partition number to the firmware through `bcm2835_wdt` and the one-shot flag through the firmware
   mailbox.) **Pass** if after the reboot `cat /run/amplipi/slot` says `b`, `/run/amplipi/trial` says `1`, `/proc/cmdline` is `slot_b/`'s, and
   after a plain `reboot` it says `a` again. **Also record** whether the firmware applied `os_prefix` to `cmdline.txt` and to the overlays
   (`vcgencmd get_config str`, `ls /proc/device-tree/soc/...`, and whether the I2S DAC and SPI devices appeared: `ls /dev/spidev* /dev/i2c-*`,
   `aplay -l` in the container later); if `cmdline.txt` or the overlays were read from the root of partition 1 instead, add explicit
   `cmdline=` and `dtoverlay` handling per `[all]` and `[tryboot]` section and report it.
3. **A missing or truncated `config.txt`.** Rename it away (`mv /mnt/config.txt /mnt/config.txt.off`), reboot, and record what the
   firmware does (hang on the rainbow screen, boot with defaults, or fall back); then truncate it to its first 3 lines and repeat. Step 08's
   commit must survive whichever of these power losses can happen.
4. **With the container running (after step 07).** `free -m` shows at least 150 MiB available; record the RSS of the LXC monitor process
   (`ps -o rss,comm -C lxc-start`) and of `lxcfs`. Inside the container: `/sys/firmware/devicetree/base/model` reads the CM3+ model,
   `/proc/cpuinfo` has `Hardware`, `Revision` and `Model` lines, `RPi.GPIO` can drive the preamp reset pin (GPIO 4), `/dev/gpiomem` exists on the host
   (the `raspberrypi-gpiomem` module is loaded from `/etc/modules`; check the node name) and Adafruit Blinka's `import board` detects the board.
5. **Writes.** With the unit idle and playing for 24 h (after step 07), `/sys/block/mmcblk0/stat`'s write counters stay flat.

**If step 2 fails** on a CM3+, stop and report: the A/B design needs a different mechanism on that hardware (U-Boot with a boot counter is
the next candidate), and steps 06 to 10 must not be built on `os_prefix`.

## Step 07: the updater on a unit (not run; nothing here has been run on hardware)

Record for each item whether it was run and the result.

1. **Devices in the container.** `getent group i2c spi gpio` inside the container reads 999, 998 and 997 (the udev rule `90-amplipi-container.rules` assumes it;
   fix the rule if not). `ls -ln /dev/i2c-1 /dev/spidev* /dev/gpiochip0 /dev/gpiomem /dev/ttyAMA0` in the container shows group 20, 29, 997..999 and mode 0660,
   not 65534. Check that `/dev/gpiomem` is the node name on a CM3+. Each stream type plays, and the preamp firmware flashes.
2. **Hotplug.** A USB DAC and the RTL-SDR dongle plugged in after the container started appear in `/dev/snd` and `/dev/bus/usb` inside it.
3. **Quota and idmapped mounts.** Fill the container's project quota (`dd` into `/data` of the container) and record that the container sees ENOSPC and the host stays healthy;
   `ping` (a file-capability binary) works from the unprivileged container; the idmapped rootfs mount works on the CM3+ kernel (`lxc.rootfs.options = idmap=container`).
4. **Password hash cost.** Time `HashRounds` (120000 SHA-512 rounds) on the CM3+ took about 27 ms on a Ryzen 5 PRO 6650U; the CM3+ time is unmeasured, record it.
5. **Reboot and shutdown.** The web app's Reboot, Shutdown and Restart AmpliPi buttons reboot the unit, power it off, and restart only the container.
6. **Rollback.** Apply a deliberately broken container image: the updater rolls back within 15 minutes, blacklists the version and keeps the same DHCP address.
7. **24 h flash writes.** Record `/sys/block/mmcblk0/stat` write counters over 24 h idle and 24 h playing; list (or fix) each writer found (`fatrace` or `inotifywait` on the data mount help).

## Step 08: A/B OS updates on a unit (not run; the x86_64 flow is in QEMU, the Pi path has never run on hardware)

`os/tests/ab-qemu` runs the whole flow on x86_64 in QEMU/OVMF; nothing below has been run on a Compute Module 3+. The Pi path shares
everything but the arm and commit primitives (`osupdate.Pi`: `config.txt` and `reboot(2)` with `"0 tryboot"`). Record for each item
whether it was run and the result. Step 2 of the section above (the tryboot go/no-go) must have passed first.

1. **Good update.** Apply a newer OS (`POST /api/os/apply`, or the `auto_update.os` `apply` setting). The unit reboots once into slot B
   (`/run/amplipi/slot` `b`, `trial` `1`; the log line `trial: watchdog armed for 300 s` on the serial console), the updater commits within
   a few minutes (`/api/status` `os.manager.committed` is `b`, `trial` false), `config.txt` has `[all] os_prefix=slot_b/` and
   `[tryboot] os_prefix=slot_a/`, `amplipi/committed` says `b`, and after a plain `reboot` it still runs slot B. Check that the new slot's
   `cmdline.txt` carries this disk's `amplipi.diskid` (not the build machine's).
2. **Bad update.** Apply an OS whose updater cannot start (build it with `OS_BUILD_TEST_BAD_UPDATER=1`) and one whose initramfs hangs after
   arming (`OS_BUILD_TEST_TRIAL_HANG=1`): the unit must come back on the committed slot, within 12 minutes, and `/api/status` shows
   the failure and the blacklisted version. Record whether the CM3+'s `bcm2835_wdt` kept the watchdog running after `amplipi-wdarm`
   closed it without `V` (the kernel logs `watchdog did not stop!`) with the 300 s timeout, although the hardware maximum is about 15 s.
3. **Power cut during the trial** (pull power while slot B boots): the unit boots the committed slot; the failure is recorded.
4. **Power cut during the `config.txt` rewrite.** The commit writes `config.txt.tmp`, copies the old file to `config.bak`, renames over
   `config.txt`, reads it back and deletes `config.bak`. Pull power at each of these points (a `sync`-and-sleep patch of `Pi.Commit`, or a
   very slow SD/eMMC, helps hit them) and record what the firmware does with a missing, empty or truncated `config.txt` (step 3 above):
   if the unit does not boot at all, the recovery is to mount partition 1 on any PC and rename `config.bak` to `config.txt` (or, with no
   `config.bak`, recreate it from `slot_<x>/config-hw.txt` followed by `[all]`, `os_prefix=slot_<committed>/`, `[tryboot]`,
   `os_prefix=slot_<other>/`). When the unit does boot, the updater's `Pi.Recover` finishes the job.
5. **Power cut between `config.txt` and `amplipi/committed`.** The firmware then boots the new slot by default; the initramfs sees a trial,
   and the trial commits again (a failing one puts `config.txt` back first).
6. **Memory and writes.** Partition 1 is written only during an install and a commit; `/sys/block/mmcblk0/stat` shows no writes to
   `mmcblk0p1` to `p3` in between.
