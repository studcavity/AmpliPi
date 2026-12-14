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
