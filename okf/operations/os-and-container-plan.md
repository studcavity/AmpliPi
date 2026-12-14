---
type: Reference
title: Plan - minimal A/B host OS with AmpliPi in an LXC container
description: The agreed plan and decisions for replacing the Raspberry Pi OS install with a read-only Alpine host, A/B OS slots via the Pi bootloader's tryboot, a Go out-of-band updater, and AmpliPi shipped as a Debian Bookworm system container image run with plain LXC.
tags: [os, container, lxc, updates, a-b, plan, security]
status: draft
sources:
  - id: ticket
    resource: "maintainer ticket: Alpine host OS, Incus, A/B boot, AmpliPi container image, /healthcheck, flashable CM image (pasted into a planning session, 2026-12-13)"
    title: OS and container ticket
  - id: planning
    resource: "planning session between the maintainer and claude-code, 2026-12-13: answers to the plan's open questions"
    title: Planning session decisions
  - id: ubuntu-piboot
    resource: https://ubuntu.com/hardware/docs/boards/explanations/piboot-ab/
    title: A/B boot on Ubuntu for Raspberry Pi
  - id: snapd-piboot
    resource: https://sources.debian.org/src/snapd/2.73-3/bootloader/piboot.md
    title: snapd bootloader/piboot.md
  - id: pi-config
    resource: https://raspberrypi.com/documentation/computers/config_txt.html
    title: Raspberry Pi config.txt documentation (os_prefix, tryboot, autoboot.txt)
  - id: go-mldsa
    resource: https://pkg.go.dev/crypto/mldsa@go1.27.0
    title: Go crypto/mldsa package documentation
  - id: pi3-gpt
    resource: https://github.com/PotatoMania/uconsole-cm3/blob/dev/doc/make_partitions_gpt.md
    title: "uConsole CM3: making GPT partitions (Pi 3 needs MBR or hybrid MBR)"
  - id: rpi-eeprom-126
    resource: https://github.com/raspberrypi/rpi-eeprom/issues/126
    title: "rpi-eeprom issue #126: 2711 and earlier ROMs do not recognise 0xef partitions"
  - id: rt
    resource: https://github.com/studcavity/AmpliPi/blob/main/amplipi/rt.py
    title: amplipi/rt.py (Compute Module 3+ check)
  - id: display-common
    resource: https://github.com/studcavity/AmpliPi/blob/main/amplipi/display/common.py
    title: amplipi/display/common.py (DefaultPass)
  - id: lxc-incus
    resource: "maintainer decisions in a planning session with claude-code, 2026-12-13, after a comparison of Incus, plain LXC and Podman on Alpine 3.25 arm64: drive LXC, on units and for image builds (no Incus anywhere without a substantial reason); RFC 9421 for control endpoints with CNSA-only algorithms"
    title: Maintainer decisions on LXC and request signing
generated: { by: "claude-code/claude-opus-5-5", at: "2026-12-13T00:00:00Z" }
---

This is a **plan, not a description of the code**: nothing below exists yet unless a step's PR has merged. It records what the maintainer and the agent agreed on 2026-12-13 for the ticket that moves AmpliPi to a minimal host OS with the app in a container,[^ticket] so each step can be implemented in its own PR without re-litigating decisions. When a step lands, move what is now true into the relevant page ([updates and releases](updates-and-releases.md), [logging and storage](logging-and-storage.md), [runtime architecture](../architecture/runtime-architecture.md)) and tick it off here. Decisions come from the planning session unless a footnote says otherwise.[^planning]

# Decisions

* **Hardware.** The only target is the shipping **Compute Module 3+** (arm64, 1 GB RAM; see `is_amplipi` in [`rt.py`](../../amplipi/rt.py)) with **32 GB eMMC**, the supported minimum.[^rt] The CM4 is out of scope (a possible future option). **A/B uses `os_prefix` with `[tryboot]`** (decided 2026-12-13 in [the plan review](../plans/review-2026-12-13.md)): one FAT boot partition holds a `slot_a/` and a `slot_b/` directory, and `config.txt` names the committed one with `os_prefix=` and the trial one in a `[tryboot]` section. Raspberry Pi documents the one-shot `tryboot` flag for all models and Ubuntu uses this `config.txt` mechanism on every Pi it supports, whereas no source confirms `autoboot.txt` on the `bootcode.bin` boot path a CM3+ uses.[^ubuntu-piboot][^snapd-piboot][^pi-config] Step 05 still has a go/no-go on a real CM3+ (tryboot into `slot_b/`, fallback, RAM headroom with LXC and the container running, and what the container can see of `/sys/firmware`, `/dev/gpiomem` and `/proc/cpuinfo`) before later steps build on it.
* **Host distro.** Alpine Linux, latest stable pinned at build time, OpenRC, `lxc` and `lxcfs` from Alpine's repos (no container daemon), the Raspberry Pi kernel. No Python on the host.
* **x86_64 builds for testing on commodity hardware.** Both the host OS and the AmpliPi container image (Debian 12, as on arm64) are also built and published for x86_64. This is a test and development target, not a supported product.
  * *Host:* the same Alpine host with Alpine's `linux-lts` kernel, **UEFI only** (no legacy BIOS). Each slot's boot files are a unified kernel image (kernel, initramfs and command line in one EFI binary, built with `efi-mkuki` and the `systemd-efistub` stub, which sets `LoaderDevicePartUUID`) in `slot_a/` or `slot_b/` on the boot partition, and its root filesystem is a raw squashfs partition, exactly as on arm64.
  * *A/B on UEFI:* the firmware's one-shot `BootNext` variable plays the role of `tryboot`, and `BootOrder` the role of `os_prefix` in `config.txt`; the updater writes both with `efibootmgr`. One boot entry per slot points at `\slot_a\amplipi.efi` or `\slot_b\amplipi.efi` on partition 1, an EFI system partition. Its removable-media loader (`\EFI\BOOT\BOOTX64.EFI`) is a copy of the committed slot's image, rewritten only at commit; it boots a freshly written disk that has no firmware boot entries yet, and is the fallback if firmware ignores `BootNext` or loses its entries (inference: some consumer firmware does both).
  * *Watchdog:* commodity boards may have no hardware watchdog driver; the host loads one if present (for example `iTCO_wdt`) and otherwise `softdog`, which does not catch kernel hangs, and the updater's trial timeout reboots into the committed slot.
  * *Container on x86_64:* no AmpliPi hardware, so the updater starts it with the mock controller, and with mock streams unless the host has sound devices; the display code finds no SPI device and does nothing.
  * *Disk discovery:* first-boot partitioning and the updater find their disk from the partition the system booted from (by partition UUID), never by device name, since it may be `mmcblk0`, `sda` or `nvme0n1`.
  * *Payoff:* the x86_64 image boots in QEMU with OVMF (UEFI firmware), so CI can test steps 05-08 end to end without a Pi: first-boot partitioning, container start and `/healthcheck`, and an A/B trial that commits a good OS image and rolls back a deliberately broken one.
* **Partitions** (the same layout on both architectures; decided in [the plan review](../plans/review-2026-12-13.md)):

  | # | Size | Filesystem | Contents | Written when |
  |---|---|---|---|---|
  | 1 | 256 MiB | FAT (EFI system partition on x86_64), label `AMPLIPIBOOT` | Pi: `bootcode.bin`, `start*.elf`, `fixup*.dat`, `config.txt` (hardware lines, `[all] os_prefix=<committed>/`, `[tryboot] os_prefix=<other>/`). Both: `slot_a/` and `slot_b/` with each slot's boot files (Pi: kernel, initramfs, DTBs, overlays, `cmdline.txt`; x86_64: `amplipi.efi`), and `amplipi/committed` (the committed slot letter, for software) | Installing an OS (the inactive slot's directory) and at OS commit (`config.txt` or `BootOrder`, then `amplipi/committed`) |
  | 2 | 512 MiB | raw squashfs, no filesystem around it | Slot A root filesystem | Installing an OS into slot A |
  | 3 | 512 MiB | raw squashfs | Slot B root filesystem | Installing an OS into slot B |
  | 4 | rest of the disk | ext4, `-O quota,project`, mounted `noatime,prjquota`, default 5 s commit | Data: container root filesystems, AmpliPi config and state directories, persisted host files | See the write table below |

  **Partition table: MBR on the Pi.** Community sources agree that the BCM2837 boot ROM (Pi 3, CM3+) finds `bootcode.bin` only through an MBR; GPT works only via a hybrid MBR, which has broken on firmware updates. No official Raspberry Pi statement was found. The layout's four primary partitions fit an MBR exactly, so the Pi images use plain MBR; x86_64 uses GPT.[^pi3-gpt][^rpi-eeprom-126]

  A slot is a directory on partition 1 plus a squashfs partition; the installer writes both, so kernel and root filesystem update together. The large root filesystem goes to its own partition, so writing a slot touches the shared FAT only for the small boot files. Hardware lines in the Pi's `config.txt` are shared by both slots and change only at commit, so a new OS's hardware configuration takes effect on the boot after it commits. The flashable image holds only partitions 1 and 2; first boot creates 3 and 4.
* **Where writes go.** Goal: steady-state operation writes nothing to flash.

  | Writer | Location | Flash writes |
  |---|---|---|
  | Host logs, PID files, runtime state | tmpfs | Never |
  | Host root filesystem, including `/etc` | squashfs with a size-capped (64 MiB) tmpfs overlayfs upper | Never (discarded at reboot) |
  | Host files that must persist (SSH host keys, machine-id, updater settings, password and enrolled client keys) | `/data/host/...` on partition 4, bind-mounted from an explicit list | Rarely |
  | Container root filesystem | A plain directory per instance on partition 4, each an ext4 project with a quota | Only when a new image is installed; the previous container is kept stopped as the rollback target |
  | AmpliPi config | Separate directory bind-mounted into the container, survives image swaps | When settings change (the app already batches saves via `delay_saves`) |
  | Container logs | tmpfs inside the container, as today | Never |
  | Container `/tmp`, Python bytecode caches | Size-capped tmpfs; `PYTHONPYCACHEPREFIX=/tmp/pycache` sends `.pyc` files there | Never (recompiled at each container start; precompiling at build is the fallback if start-up time matters) |
  | Lyrion Music Server state (only in images built `--with-lms`) | Container root | Lost on every image update (accepted; persistent LMS state is a possible future feature) |

  A 24 h hardware test (step 07) checks that `mmcblk0`'s write counters stay flat idle and while playing.

  *Why not a persistent overlay over the whole host root:* a persistent upper layer drifts and shadows files that later OS images change (the classic A/B "new OS, old `/etc`" breakage), and makes writes unbounded. *Why ext4:* mature power-loss recovery (amps get unplugged) and project quotas cap each container directory; btrfs snapshots duplicate what keeping the previous container gives and copy-on-write amplifies writes; f2fs has a weaker power-loss record and the eMMC already does its own wear levelling. *Why not LVM thin pools:* with a single container nothing is shared, so 64 KiB copy-on-write chunks only add writes; the thin-pool metadata is a single point of failure on power loss; a full pool stops every volume; and it adds lvm2, thin tools and device-mapper activation to the host and initramfs. LVM's one real benefit, per-volume size caps, comes from ext4 project quotas instead. Revisit if several containers share one base image (for example separate AirPlay containers).
* **Container.** Debian Bookworm (built with `buildah` from `debian:bookworm-slim`, an unpinned moving tag since 2026-12-19; it is on Debian LTS until June 2028, and a follow-up moves to Debian 13 once the Python pins build on 3.13) system container, **unprivileged**, run with **plain LXC**, with only the devices it needs passed through (I2C, SPI, `/dev/gpiomem` for `RPi.GPIO`, the GPIO character device, the serial port used for preamp firmware, sound, USB). USB audio and the RTL-SDR dongle hotplug by bind-mounting `/dev/snd` and `/dev/bus/usb` and allowing their device majors. *Why LXC, not the Incus the ticket named (decided 2026-12-13):*[^lxc-incus]
  * about 4 MiB installed, or 9 MiB with lxcfs, against about 100 MiB for Incus (measured on Alpine 3.25 arm64);
  * no resident daemon, against `incusd`'s 76 MB;
  * no database, so nothing migrates one way across OS versions and an OS rollback has no container state to restore;
  * the updater generates the whole configuration at each start;
  * one platform: the image builds (`container/build`, `os/build`) use the same LXC, so nothing anywhere needs Incus (maintainer decision; use Incus only for a substantial reason).

  Podman was ruled out: about 85 MiB, and it is built for application containers rather than a systemd system container. It gets its own LAN address via DHCP on a host bridge, so mDNS, AirPlay and Spotify Connect work from the container; the host does not advertise `amplipi.local`. **The host keeps the physical MAC** (and so the unit's existing DHCP reservation); the container gets its own stable MAC and therefore a new address after flashing, and sends host name `amplipi` in its DHCP request so names like `amplipi.lan` resolve; a late step adds manual static IP settings for host and container. Each image carries a `min_os_version`; the updater does not install an image that needs a newer OS. Fall back to a privileged container only if passthrough proves impossible, and record why.
* **SSH.** The host runs `dropbear` on **port 2222** (user `pi`, password or key; no root login; `pi` gets admin rights with `doas`). The container runs OpenSSH on **port 22** at its own address, and the updater also forwards the host's port 22 to it, so `ssh pi@<either address>` reaches AmpliPi on 22. Host and container SSH host keys are generated once per unit and persisted, so updates do not change them.
* **Container images.** One standalone build script (`buildah` from `debian:bookworm-slim`, baked into an OCI image archive, LXC to run the setup and a smoke test, as on units) produces a trimmed **production** image and, only on request, a **debug** image that keeps everything including `requirements-dev.txt` and CI requirements. Lyrion Music Server is left out unless the build is run with `--with-lms`, so published images do not include it. arm64 and x86_64 production images are published, signed, on every release; PR CI builds an x86_64 image and checks that `/healthcheck` returns 200 in mock mode. CI builds each architecture natively, arm64 on `ubuntu-24.04-arm` runners (the repo is public; arm64 runners also exist for private repos). The image is set up by a new, purpose-written script (`container/setup`, plus a first-boot unit inside the container for tasks that need the real hardware), not by modifying `scripts/configure.py`; step 03 maps every `configure.py` task to the build, the container's first boot, the host OS, the updater, or nothing.
* **The old tarball updater is removed** (the `amplipi/updater` service on port 5001, its install and configure steps). Updates are out of band, handled by the host. Step 03 moves its non-update settings into the app and keeps it out of the container image; the deletion itself happens in step 10, together with the first OS image release, so that no release is left without a supported install path.
* **The Raspberry Pi OS install path is deleted outright,** not frozen or kept: `scripts/configure.py`, `scripts/deploy`, `scripts/bootstrap_pi`, `scripts/first_boot_partitioning` and the other scripts that only work on a Raspberry Pi OS install (listed in step 10, which deletes them together with the first OS image release; until then they keep working). The **only supported way onto this fork**, from upstream `micro-nova/AmpliPi` or from any older unit, is **flashing the OS image** (`docs/os_imaging.md`, step 10). Consequence the maintainer accepted: a field unit that runs the old updater against a release made after this change copies the new tree over the old one (`cp -a`, which deletes nothing) and then imports the stale `configure.py` left from its previous install, so the result is undefined and the unit may not come back. The first such release's notes and `docs/os_imaging.md` say so in bold: do not use the old updater, flash instead.
* **`amplipi-updater` (working name): host-side, static Go.** One binary with no C library dependency and as few system dependencies as possible (pure-Go modules are fine; the point is a binary that keeps working across OS images, kernels and half-broken recovery states), built into each OS slot and kept alive by OpenRC, so it survives many kinds of broken OS update. It:
  * manages container images: check, download, verify, import, start, health-poll, restart, roll back (restoring the config backup taken before the failed upgrade);
  * manages OS images: write the inactive slot, reboot into `tryboot` (or `BootNext`), commit;
  * has separate auto-update settings for the container and the OS: `off`, `download` or `apply` (defaults: container `apply`, OS `download`); only stable releases, checked daily with jitter;
  * serves a small HTTP API and page on the **host** IP, port 5001, plus `/healthcheck` (open, no login) reporting host health: data partition mounted, network up;
  * reboots or powers off the host on request from the web app, which signs the request (RFC 9421, ML-DSA-87) with a key the updater generates at every container start and passes to the container as an environment variable;
  * drives the front-panel display before the container takes over (below).
* **System password (one `pi` password for host and container).** The host and the container each have a `pi` user, and they always share one password, which is also the updater's login. The web app's admin password stays separate: it lives in the container's config volume and is set on the web app's Admin page, as today.
  * On first boot the updater generates a default password the way `scripts/set_pass` does, stores it on partition 4 and shows it on the display until changed, mirroring today's `default_password.txt`/`DefaultPass` behaviour.[^display-common]
  * One stored hash is the source of truth: a SHA-512 crypt (`$6$`) hash, which Alpine's busybox, Debian's PAM and the updater (its own small Go implementation, checked against the published test vectors) all understand. Debian's default `yescrypt` is switched to SHA-512 crypt in the image so `passwd` inside the container stays compatible.
  * The password can be changed through the updater page/API, or with `passwd` over SSH on either side: the updater reads both `pi` hashes every 60 s (reads only) and copies a changed one to the other side and to partition 4. If both changed since the last sync, the container's wins and the event is logged.
  * The updater page's login with this password only enrolls the browser's signing key (an exception to the ground rule below); after that, and for every other client, requests are signed.
* **Image trust.** CI signs release artifacts (container and OS images, `SHA256SUMS`) with **ML-DSA-87** (FIPS 204, the CNSA 2.0 general-purpose signature; pure mode, empty context) using a private key held in the secret of a protected GitHub environment, `release-signing`, restricted to `main` and release tags (no required reviewer: `main` is protected and contributions are off; a required reviewer can be added later); the device verifies with Go's standard library `crypto/mldsa` (Go 1.27) before importing or flashing anything, with no library beyond the standard one for this check.[^go-mldsa] OpenSSL 3.5+ signs and verifies the same keys and signatures, so operators can check a release by hand with `openssl pkeyutl -verify` (Go/OpenSSL interop checked both ways on 2026-12-13). *Why not LMS/XMSS (CNSA 2.0's scheme for software and firmware signing):* they are stateful; reusing a one-time key leaf breaks security, and a repo secret on ephemeral CI runners cannot track that state safely without an HSM or offline signing host. Revisit if such a host appears. *Why not ed25519 (the first choice):* not quantum-resistant and not in CNSA 2.0; the maintainer asked for a CNSA 2.0 scheme. GitHub build-provenance attestations stay for humans to check. The maintainer creates the key and secret.
  * *Key rotation:* OS auto-update stays at `download`, so rotation must work for units that never apply OS updates. A rotation release carries the new public key signed by the old one; the updater trusts a new key only through such a signature chain from a key in its OS image. Old keys stay trusted for at least 12 months of OS releases.
  * *Manual fallback:* a download that no trusted key verifies is kept apart from the last verified one (which is kept). The user may apply it only from the host admin page after manual confirmation: the page shows its SHA-256, the signed `SHA256SUMS` and the signer key id for out-of-band checking and requires typing the hash's first 8 hex digits; the event is logged and shown in status.
* **Failback** (the ticket's open "todo"):
  * health-poll the container's `/healthcheck` every 30 s; restart it after 3 failures in a row;
  * after 3 restarts within 15 minutes, roll back to the last known-good image, restore the config backup taken before the failed upgrade (changes made on the failed version are lost; logged and shown), and blacklist the failing version; a manual rollback asks whether to restore the config;
  * with no known-good image, show an error code on the display and keep retrying with backoff.
* **OS liveness (tryboot commit).** A trial boot commits (rewrites `config.txt`'s `os_prefix` lines, or `BootOrder`, then `amplipi/committed` on partition 1) only if, within a timeout, the updater's own `/healthcheck` passes **and** the last known-good container image comes up healthy, so a failure is attributable to the OS. Otherwise, or if the updater itself is broken, the next reboot returns to the old slot. On a trial boot the initramfs arms the hardware watchdog with a long timeout before anything else can hang, and the updater takes it over, so a hang anywhere in the trial resets into the committed slot. With plain LXC there is no container database to migrate, so nothing on the data partition needs restoring after a failed trial.
* **Display.** Implemented in the updater for both panels: e-ink at most **2 refreshes per boot** (a starting screen with OS version, IP and default password; one error screen if something fails), TFT without a refresh cap. It drives SPI/GPIO through the Linux device files and renders text with `golang.org/x/image`. Handoff: the container's display service waits until the updater releases the display (it polls an updater endpoint; the updater closes the SPI device), and the updater takes the display back only to show an error.
* **`/healthcheck` in AmpliPi** (root path, no login): 200 or 503 with JSON details. Core checks decide the status: API responsive (controller state readable), config writable, and the app not running mock when the host says hardware is present. Preamp state (from the last successful I2C transaction, with no new bus traffic) and stream health are reported but never fail the check: a hardware fault or a broken stream login cannot cause restarts, rollbacks or blacklisting.
* **OS releases** are versioned separately on `os/*` tags (like firmware's `fw/*`); the flashable images for both architectures (raw `.img`, partitions 1-2 (boot and slot A): MBR on arm64, GPT on x86_64; the x86_64 one can be written to a USB stick or SSD, or booted directly in QEMU) are attached to that release.
* **Control endpoints on the LAN (ground rule).** Units are reached over plain HTTP by IP or a local name that no public CA certifies, so TLS is not available, and other services such as Home Assistant are supported clients. Every endpoint with serious security impact needs an RFC 9421 HTTP Message Signature with a CNSA algorithm (ML-DSA-87 preferred, ECDSA P-384 for interop; never ed25519 or HMAC-SHA256) and sends nothing private. The updater is the first user. Clients enroll public keys over SSH, with a pairing code on the display, or, for browsers only, with the system password (a listed exception). The full rule, the exceptions with their removal plans, and the libraries are in [the ground rule](../architecture/network-security.md).[^lxc-incus]
* **Support tunnel.** Kept, but enabled only when the user enters a support API endpoint on the Admin page, so MicroNova or anyone self-hosting the upstream service (`micro-nova/support_tunnel`) can use it. A future v2 would live on the host, in Go like the updater.
* **Recovery.** Reflashing is the only recovery path (forgotten system password, refused or failed data partition, factory reset); `docs/os_imaging.md` says to download the config first.
* **Out of scope:** in-place migration of existing Raspberry Pi OS units and their configs (flashing is the only path; `docs/os_imaging.md` tells users to save their config with the web app's Download Config first and restore it with Upload Config after flashing), multiple AirPlay containers, the CM4, persistent Lyrion Music Server state, web UI for OS or container updates in the AmpliPi app.

# Repository layout

New code goes in two new top-level directories, so the existing Python app and its tooling stay where they are:

* `container/`: the container image build (`container/build`) and files copied into the image.
* `os/`: the host OS. `os/build` (image build), `os/rootfs/` (files copied over the Alpine root), `os/initramfs/` (the `init` script and its helpers), `os/updater/` (the Go module for `amplipi-updater`), `os/keys/` (trusted release public keys, Alpine's repo keys), `os/tests/` (QEMU and loop-image tests).

# Rules for executing the steps

The detailed specification for each step is in [the step specs](../plans/index.md). Whoever executes a step (person or model) follows these rules in addition to `AGENTS.md`:

1. Read the step's spec, this page, and every file the spec lists under "Read first" before writing code. If the code disagrees with the spec, the code wins: stop and report the disagreement rather than guessing.
2. Do only that step. Do not start the next one, and do not add features the spec does not list. Anything the spec marks **verify** must be checked (by reading a man page, `apk info`, `go doc`, running a command) and the result written in the PR description; never assume.
3. A step is done only when every box in its "Acceptance criteria" holds and the commands under "Tests" pass. Say exactly what ran, what did not, and why (hardware steps cannot be fully run in CI).
4. Never weaken a safety rule from a spec: signature checks before using a download, refusal to repartition an unrecognised disk, refusal to format a partition that already has a filesystem, atomic writes of state files.
5. Update `CHANGELOG.md` under `# Future Release` and the OKF in the same commit (see `AGENTS.md`). When a step lands, mark it done in the table below and move what is now true into the matching OKF page.
6. Branch per step, named `<prefix>/NN-<slug>` with the step number; conventional-commit subjects.

# Steps

Each step is one branch and PR, merged in this order. Each has a detailed spec in [the step specs](../plans/index.md). "Hardware" means it cannot be fully verified without a real unit; each PR must say what ran.

| # | Step | Testable without hardware |
|---|---|---|
| 01 | This plan | OKF validator |
| [02](../plans/step-02-healthcheck.md) (done) | AmpliPi `/healthcheck` endpoint, with pytest cases | Yes (mock mode) |
| [03](../plans/step-03-container-build.md) (done) | Container build script (production and `--debug`, arm64 and x86_64); the old updater's settings move into the app (its deletion is step 10) | x86_64 build where LXC can start containers; arm64 in CI |
| [04](../plans/step-04-container-release.md) (done) | Release workflow publishes the signed arm64 and x86_64 production images; PR CI smoke test of an x86_64 image's `/healthcheck` (touches `.github/`, needs maintainer confirmation) | CI only |
| [05](../plans/step-05-os-build.md) (done; [what exists](host-os.md); CM3+ go/no-go not run) | Alpine OS build script and flashable images for arm64 and x86_64 (partitions 1-2), read-only root, bridge networking, LXC, built as root in a throwaway LXC container; CM3+ `os_prefix`/tryboot go/no-go | x86_64: build and boot in QEMU/OVMF. arm64: build yes (qemu-user), boot needs hardware |
| [06](../plans/step-06-first-boot-partitioning.md) (done; [what exists](host-os.md)) | First-boot partitioning in the initramfs: create partitions 3 (empty slot B) and 4 (data) if missing, idempotent, refuse unknown layouts | x86_64 in QEMU; eMMC needs hardware |
| [07](../plans/step-07-updater.md) (done; [what exists](host-updater.md); no x86_64 QEMU or on-unit run yet) | `amplipi-updater`: LXC container lifecycle, failback with config restore, signature check and key rotation, signed API with key enrollment, `/healthcheck`, auto-update settings, default password, host reboot for the web app | Mostly (x64 container) |
| [08](../plans/step-08-ab-updates.md) (done; [what exists](host-updater.md#os-updates-ab-slots); Pi tryboot not run on hardware, QEMU test uses a stub container) | A/B: OS slot install, trial reboot (`tryboot` on Pi, `BootNext` on UEFI), commit, watchdog armed from the initramfs | x86_64 in QEMU/OVMF; Pi tryboot needs hardware |
| [09](../plans/step-09-display.md) | Display in the updater: e-ink and TFT, handoff to the container | Hardware |
| [10](../plans/step-10-os-release.md) | OS image release for both architectures on `os/*` tags, plus a CI job that boots the x86_64 image in QEMU and exercises A/B commit and rollback; deletion of the Raspberry Pi OS install path and the old updater (touches `.github/`, needs maintainer confirmation) | CI only |
| [11](../plans/step-11-static-ip.md) | Manual static IP settings for the host and the container | x86_64 in QEMU |
| [12](../plans/step-12-rollback-ui.md) | User-controlled rollback in the host admin page: container and OS | x86_64 in QEMU; Pi needs hardware |

[^ticket]: OS and container ticket
[^planning]: Planning session decisions
[^ubuntu-piboot]: A/B boot on Ubuntu for Raspberry Pi
[^snapd-piboot]: snapd bootloader/piboot.md
[^pi-config]: Raspberry Pi config.txt documentation (os_prefix, tryboot, autoboot.txt)
[^go-mldsa]: Go crypto/mldsa package documentation
[^pi3-gpt]: uConsole CM3: making GPT partitions (Pi 3 needs MBR or hybrid MBR)
[^rpi-eeprom-126]: rpi-eeprom issue #126: 2711 and earlier ROMs do not recognise 0xef partitions
[^rt]: amplipi/rt.py (Compute Module 3+ check)
[^display-common]: amplipi/display/common.py (DefaultPass)
[^lxc-incus]: Maintainer decisions on LXC and request signing
