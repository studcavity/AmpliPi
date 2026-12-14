# AmpliPi host OS

`sudo os/build [--arch arm64|x86_64] [--alpine 3.NN] [--version V] [--out DIR] [--extra-keys DIR] [--keep]` builds the read-only Alpine
host (step 05 of [the OS and container plan](../okf/operations/os-and-container-plan.md); what exists is described in
[`okf/operations/host-os.md`](../okf/operations/host-os.md)). Run `os/build --help` for all flags.

* Outputs in `--out` (default `./build/os/<arch>`): `slot/` and `amplipi-os-<version>-<arch>-slot.tar` (the slot's `boot/`, `rootfs.squashfs`,
  `VERSION`, `MANIFEST.sha256`), `amplipi-os-<version>-<arch>.img` (+ `.zst`; partitions 1 and 2 only, the initramfs adds 3 and 4 on the first boot, MBR on arm64, GPT on x86_64) and `SHA256SUMS`.
* Native only: `--arch` must match the build machine. Needs root, `go` (compiles `os/updater` into `/usr/sbin/amplipi-updater`; it must be on root's PATH), `lxc` >= 5.0, `curl`, `gpg`, and `root:100000:65536` in `/etc/subuid` and
  `/etc/subgid`. Nothing else: the root filesystem and the image are assembled as root in a throwaway LXC container made from Alpine's
  minirootfs (checked against its SHA-256 and the signature in `keys/alpine/`), with the same unprivileged and idmapped settings as
  `container/build`, so every file keeps its real owner. No loop devices, no container daemon, no Incus.
* `ALPINE_VERSION` pins the release. `packages/` lists what goes in the image (`common`, per arch) and in the builder (`build*`). `rootfs/`
  is copied over the installed root; `config/` files are copied from the repository (`modules.conf`, `sound.conf`, the USB audio udev rule;
  `boot_config.txt` becomes the arm64 `config-hw.txt`). `initramfs/` is the initramfs (`init`, module lists, `build-initramfs`).
  `assemble` is what runs inside the builder. `keys/` holds the trusted release keys and, in `keys/alpine/`, Alpine's.
* Tests: `os/tests/check-image IMAGE [SLOT_TAR]` inspects an image without booting it; `os/tests/test-partition.sh` runs `initramfs/partition.sh` (first-boot
  partitioning) against image files for both architectures, no root needed; `os/tests/qemu-boot IMAGE [--with-data|--refused]` boots an x86_64
  image twice in QEMU with OVMF (first boot partitions the disk, second changes nothing) (KVM when `/dev/kvm` is usable, else slow TCG: give it `--timeout 600`). `tests/test_os_build.py` runs the cheap
  checks always and a real build with both scripts when `AMPLIPI_OS_BUILD_TEST=1` is set (root or passwordless sudo, LXC, network, QEMU, about 5 minutes).
* `OS_BUILD_PRIVILEGED=1` runs the builder privileged, for test hosts that cannot start unprivileged LXC containers (a nested sandbox);
  `OS_BUILD_EMULATED=1` allows a foreign `--arch` through qemu-user binfmt (register `qemu-aarch64` with the `F` flag first). Both are test
  aids and never used for releases.
* A/B updates: `os/tests/ab-qemu` (wrapped by `tests/test_os_build.py::test_ab_updates_in_qemu`, opt in with `AMPLIPI_OS_AB_TEST=1`; root or passwordless sudo, LXC, QEMU with OVMF, go and the repo venv; five builds and about 30 minutes of VM time under TCG) boots a built image in QEMU and runs a good update (trial, commit, reboot), an update whose updater exits, a `system_reset` during a trial and a hang in the initramfs, with the container stub described in its header. `OS_BUILD_TEST_PRIVILEGED_LXC=1` makes the host start the container without a user namespace (the QEMU guest kernel cannot open `/dev/null` in an unprivileged container), `OS_BUILD_TEST_BAD_UPDATER=1` and `OS_BUILD_TEST_TRIAL_HANG=1` make `os/build` produce the two broken variants; they are test aids; `os/build` refuses them without `--extra-keys` or at an `os/*` release tag.
* The Compute Module 3+ go/no-go for `os_prefix` and tryboot, which only hardware can answer, is in [`HARDWARE_TEST.md`](HARDWARE_TEST.md).
