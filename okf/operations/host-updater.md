---
type: Reference
title: The host updater (amplipi-updater)
description: What step 07 of the OS plan built - the static Go service on the host that finds, verifies and runs the AmpliPi container, rolls it back, keeps the system password in sync and serves the signed HTTP API on port 5001.
tags: [updater, go, lxc, container, rfc9421, signatures, updates]
status: draft
sources:
  - id: step-07
    resource: ../plans/step-07-updater.md
    title: "Step 07: amplipi-updater (the specification)"
  - id: plan
    resource: os-and-container-plan.md
    title: Plan - minimal A/B host OS with AmpliPi in an LXC container
  - id: updater-code
    resource: https://github.com/studcavity/AmpliPi/tree/main/os/updater
    title: os/updater (Go module)
  - id: drepper
    resource: https://www.akkadia.org/drepper/SHA-crypt.txt
    title: "Ulrich Drepper: Unix crypt using SHA-256 and SHA-512"
generated: { by: "claude-code/claude-sonnet-5-5", at: "2026-12-13T00:00:00Z" }
---

`amplipi-updater` is one static Go binary (`CGO_ENABLED=0`) in [`os/updater`](../../os/updater) that runs on the host.[^step-07] The code is authoritative; this page records what exists and why. The specification is [step 07](../plans/step-07-updater.md) and the decisions are in [the plan](os-and-container-plan.md).[^plan] OS slot updates (step 08) and the display (step 09) are seams only.

# Packages

| Package | What it does |
|---|---|
| `state` | Atomic file writes (`name.tmp`, fsync, rename, fsync the directory), `state.json` and `settings.json` (unknown keys are kept on rewrite; settings are validated before they are saved). |
| `run` | The one helper that starts external commands (context timeout, stderr in the error, never a shell) and its fake. |
| `release` | Release sources (GitHub API or an `index.json`), filtering, downloads with range resume and a free-space check, SHA256SUMS signature checks, key rotation, the `VerifiedFile` type, held unverified downloads. |
| `container` | Unpacking verified images (`openat2` `RESOLVE_BENEATH`, xattrs, owners), project quota, the generated LXC configuration, the start function, install with rollback, the 30 s health monitor and the SSH forward. |
| `auth` | SHA-512 crypt, the default password and its word list, the stored hash and the host/container password sync. |

# Release verification

* **`release.VerifiedFile` has an unexported path and no exported constructor except `UserConfirmed`**, so an installer that takes a `VerifiedFile` cannot be given an unverified file; the zero value has an empty path and is refused. A source test checks that `UserConfirmed` is called only from the `POST /api/unverified/apply` handler.
* `SHA256SUMS.sig` is checked with `sig.Verify` against the keys in `/etc/amplipi-updater/keys` plus endorsed keys. The container manifest `amplipi-<v>-container.json` is verified through `SHA256SUMS` before the image is downloaded; a `min_os_version` above the running OS gives `needs_os` and nothing is downloaded.
* **Key rotation:** when no trusted key verifies, the release's `release-mldsa87-<id>.pub` assets are tried; one that a trusted key endorsed is saved under `keys/endorsed/` and the signature is checked again. Endorsed keys are re-verified link by link against the OS image's keys on every load, so a chain that no longer reaches an OS key is ignored.
* **Unverified downloads** (no trusted key verifies, but the image matches the unsigned `SHA256SUMS`) are moved to `downloads/unverified/` with an info file (version, SHA-256, the `SHA256SUMS` text and signature, keys tried, release URL), replacing the older one. A mismatching image is deleted. Nothing automatic uses a held file.

# Container lifecycle

* **Unpack** streams the image through `xz` and `archive/tar` into `containers/<instance>/rootfs.tmp` (then fsync, rename). `metadata.json` must be the first member and must name the version and architecture being installed. Only `rootfs/` entries are taken; entries with `..` or an absolute path are refused; every parent directory is opened with `openat2(RESOLVE_BENEATH|RESOLVE_NO_SYMLINKS)` and files with `O_EXCL|O_NOFOLLOW`, so a symlink in the image can never redirect a later write; hard links are resolved the same way; device nodes are skipped. Owners are applied as numeric ids (the instance is mounted idmapped, so files stay owned by host ids); `security.capability` and other xattrs come from the PAX `SCHILY.xattr.*` records and are set before the mode.
* **The start function** (`Manager.start`) is the only way an instance starts: it writes `/etc/amplipi/amplipi.env` and `host.json` into the rootfs only when their content changed, makes a fresh ML-DSA-87 key (the 32-byte seed goes only into `lxc.environment = AMPLIPI_HOST_KEY=` of `/run/amplipi-updater/lxc/<instance>/config`, mode 0600 on tmpfs), runs `lxc-start`, applies the stored password hash with `lxc-attach ... usermod -p`, and only then marks the instance synced. The password sync never reads an instance that is not marked synced since its start (review B4). After an updater restart `Boot` adopts a running instance by deriving the public key from the seed in the tmpfs config.
* **Install** order: unpack, stop the old instance, start the new one, wait up to 5 minutes for `/healthcheck`; healthy means known-good, the old one stays as the stopped rollback target and older instances are deleted (two are kept); unhealthy means stop it, start the previous instance with `AMPLIPI_RESTORE_BACKUP=<previous>-to-<failed>` (cleared once it is healthy), blacklist the version and delete its instance.
* **Monitor** (every 30 s): a stopped instance or a failing health check is a failure; three in a row restart; three restarts within 15 minutes roll back to the previous known-good instance with the config backup restored and blacklist the version. When the current version is the only known-good one it keeps restarting with a doubling backoff (1 to 15 minutes) and reports `failing`. The state machine takes a fake clock and fake LXC and has tests for each rule.
* **Project quota**: `SetProjectQuota` sets the project id with the inherit flag (`FS_IOC_FSSETXATTR`) and an 8 GiB hard limit (`quotactl Q_SETQUOTA`, `PRJQUOTA`) with raw syscalls, since `golang.org/x/sys/unix` has no wrappers. A failure is shown in the status and does not stop the install. The `ENOSPC` check inside a container is a hardware/QEMU **verify** item (see the tests section).
* **lxcfs**: Alpine's `lxc` package's `common.conf` includes `common.conf.d/00-lxcfs.conf`, which holds `lxc.hook.mount = /usr/share/lxcfs/lxc.mount.hook` and `lxc.hook.post-stop = /usr/share/lxcfs/lxc.reboot.hook`; the generated configuration includes `common.conf` and so needs no lxcfs lines of its own (checked in the built image, 2026-12-13).

# System password

* Hash format `$6$rounds=N$salt$hash` (SHA-512 crypt) written from Drepper's specification; every test vector of the document is a unit test and the result is also checked against `openssl passwd -6`. `HashRounds` is 120000: one hash takes about 27 ms on a Ryzen 5 PRO 6650U, and the CM3+ is estimated to be about ten times slower, which gives the 250 ms target. **Not timed on a CM3+** (inference).
* The default password is four capitalised words of 3-7 letters, from the 4438 such words of the EFF Long Wordlist (CC BY 3.0 US, header of `auth/words.txt`).
* The sync reads both `pi` hashes from the shadow files (the container's from its rootfs, no exec), adopts only `$6$` hashes, lets the container win when both changed, and restores the stored hash on a side that holds anything else (`!`, `*`, yescrypt).

[^step-07]: Step 07: amplipi-updater (the specification)
[^plan]: Plan - minimal A/B host OS with AmpliPi in an LXC container
