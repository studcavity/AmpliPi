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
| `host` | `/healthcheck` facts (boot-status, writable data mount through `access(2)`, `br0` address), power actions, and the seams `OSManager` (step 08) and `Display` (step 09), both no-ops now. |
| `daemon` | Check/apply/auto-update (`off`, `download`, `apply`), first install with backoff, settings, SSH keys, password change, the single background operation, the status. |
| `api` | The HTTP API on port 5001 and its signature middleware. |
| `osupdate` | A/B OS updates (step 08): slot archive scan, layout check and install into the inactive slot, the `Firmware` implementations (`EFI`: `efibootmgr`; `Pi`: `config.txt` and tryboot), the trial decision and commit, `Reconcile`. See [OS updates](#os-updates-a-b-slots). |
| `wdt` | `/dev/watchdog`: set the timeout, keep it fed, close with or without the magic `V` (also used by `cmd/amplipi-wdarm`). |
| `auth` | SHA-512 crypt, the default password and its word list, the stored hash and the host/container password sync. |

# Release verification

* **`release.VerifiedFile` has an unexported path and no exported constructor except `UserConfirmed`**, so an installer that takes a `VerifiedFile` cannot be given an unverified file; the zero value has an empty path and is refused. A source test checks that `UserConfirmed` is called only from the `POST /api/unverified/apply` handler.
* `SHA256SUMS.sig` is checked with `sig.Verify` against the keys in `/etc/amplipi-updater/keys` plus endorsed keys. The container manifest `amplipi-<v>-container.json` is verified through `SHA256SUMS` before the image is downloaded; a `min_os_version` above the running OS gives `needs_os` and nothing is downloaded. Fetches run one at a time (the check loop and an API call never write the same download).
* **Key rotation:** when no trusted key verifies, the release's `release-mldsa87-<id>.pub` assets are tried; one that a trusted key endorsed is saved under `keys/endorsed/` and the signature is checked again. Endorsed keys are re-verified link by link against the OS image's keys on every load, so a chain that no longer reaches an OS key is ignored.
* **Unverified downloads** (no trusted key verifies, but the image matches the unsigned `SHA256SUMS`) are moved to `downloads/unverified/` with an info file (version, SHA-256, the `SHA256SUMS` text and signature, keys tried, release URL), replacing the older one. A mismatching image is deleted. Nothing automatic uses a held file.

# Container lifecycle

* **Unpack** reads the verified OCI image archive (`amplipi-<version>-<arch>.oci.tar`, the file `container/build` writes and the release publishes) in `container/unpack.go`: it indexes the outer tar, follows `index.json` to the manifest and the image config, checks the config's `os`, `version` label and `architecture` against the release before touching the disk, then applies the gzip (or plain) layers in order into `containers/<instance>/rootfs.tmp` (one `syncfs` of the tree instead of an fsync per file, then rename). Whiteouts (`.wh.<name>`) and opaque directories (`.wh..wh..opq`) delete what lower layers made; an entry replaces whatever an earlier entry or layer put at its name (a symlink is unlinked, never followed). Entries with `..` or an absolute path are refused; every parent directory is opened with `openat2(RESOLVE_BENEATH|RESOLVE_NO_SYMLINKS)` and files with `O_EXCL|O_NOFOLLOW` after the old entry is unlinked, so a symlink in the image can never redirect a later write; hard links are resolved the same way; device nodes are skipped; other layer types (zstd) are refused. Owners are applied as numeric ids (the instance is mounted idmapped, so files stay owned by host ids); `security.capability` and other xattrs come from the PAX `SCHILY.xattr.*` records and are set before the mode.
* **The start function** (`Manager.start`) is the only way an instance starts: it writes `/etc/amplipi/amplipi.env` and `host.json` into the rootfs only when their content changed, makes a fresh ML-DSA-87 key (the 32-byte seed goes only into `lxc.environment = AMPLIPI_HOST_KEY=` of `/run/amplipi-updater/lxc/<instance>/config`, mode 0600 on tmpfs), runs `lxc-start`, applies the stored password hash with `lxc-attach ... usermod -p`, and only then marks the instance synced. The password sync never reads an instance that is not marked synced since its start (review B4). After an updater restart `Boot` adopts a running instance by deriving the public key from the seed in the tmpfs config.
* **Volumes**: `volumes/config` is created owned by uid/gid 1000 (the app's user; the mounts are idmapped, so the number on disk is the number in the container) and an existing one keeps its owner; made root-owned, the app cannot write `house.json` and never starts (found by running a real image under LXC). `volumes/state` stays root's.
* **Install** refuses the version that is already installed (unpacking would delete the running instance's rootfs). Order: unpack, stop the old instance, start the new one, wait up to 5 minutes for `/healthcheck`; healthy means known-good, the old one stays as the stopped rollback target and older instances are deleted (two are kept); unhealthy means stop it, start the previous instance with `AMPLIPI_RESTORE_BACKUP=<previous>-to-<failed>` (cleared once it is healthy), blacklist the version and delete its instance.
* **Monitor** (every 30 s): a stopped instance, a failing health check or an instance that is installed but not started (a start that failed before `lxc-start`, for example while `br0` has no address) is a failure, except after a deliberate stop before a host reboot or power off; three in a row restart; three restarts within 15 minutes roll back to the previous known-good instance with the config backup restored and blacklist the version. When the current version is the only known-good one it keeps restarting with a doubling backoff (1 to 15 minutes) and reports `failing`. The state machine takes a fake clock and fake LXC and has tests for each rule.
* **Project quota**: `SetProjectQuota` sets the project id with the inherit flag (`FS_IOC_FSSETXATTR`) and an 8 GiB hard limit (`quotactl Q_SETQUOTA`, `PRJQUOTA`) with raw syscalls, since `golang.org/x/sys/unix` has no wrappers. A failure is shown in the status and does not stop the install. The `ENOSPC` check inside a container is a hardware/QEMU **verify** item (see the tests section).
* **lxcfs**: Alpine's `lxc` package's `common.conf` includes `common.conf.d/00-lxcfs.conf`, which holds `lxc.hook.mount = /usr/share/lxcfs/lxc.mount.hook` and `lxc.hook.post-stop = /usr/share/lxcfs/lxc.reboot.hook`; the generated configuration includes `common.conf` and so needs no lxcfs lines of its own (checked in the built image, 2026-12-13).

# Signed requests and enrollment

* **Profile** ([ground rule](../architecture/network-security.md#signature-profile)): `auth.Verifier` picks the verifier by `keyid` (unknown key: 401), builds only the key's own algorithm (`ml-dsa-87` or `ecdsa-p384-sha384`; `ed25519`, `hmac-sha256` and RSA can never be constructed), requires tag `amplipi`, `alg` equal to the key's, a nonce of at least 22 characters and a `created` time (no older than 5 minutes, at most 30 seconds ahead; checked by the verifier's own clock and again by `httpsign`), and covers `@method`, `@target-uri` and `content-digest`. `Content-Digest` (`sha-512` only) is validated against the body separately, because `httpsign.VerifyRequest` does not. The nonce cache has 10 000 entries and 5 minutes; a full cache refuses (fail closed). **Nonces are recorded only after the signature verified**, because `httpsign` runs the nonce callback before it checks the signature, which would let unsigned requests fill the cache.
* The key id of an enrolled key is the first 16 hex digits of the SHA-256 of its `SubjectPublicKeyInfo` DER (what the display shows as the fingerprint). The key id `container` is the running instance's per-start ML-DSA-87 key; it is accepted only from the instance's IP and only for `POST /api/host/reboot`, `POST /api/host/poweroff` and `POST /api/container/restart`.
* **Enrollment**: `amplipi-updater keys add NAME ALG PEMFILE`, `keys list` and `keys remove ID` edit `clients.json` over SSH (the running service notices the file change; no signal needed); `POST /api/pair/start` and `POST /api/pair` (code shown through the `Display` seam, so 409 until step 09); `POST /login` (password, browser keys only, P-384, exception in the ground rule). Five failed password or code attempts per minute per client IP give 429. A pairing code is spent by the first correct use, expires after 5 minutes and dies after 5 wrong attempts; a key that fails validation is refused before the code is spent.
* `PUT /api/ssh-keys` accepts only blank lines, comments and lines starting with a known key type (no `command=` or other options). The file is bind-mounted over `/home/pi/.ssh/authorized_keys`, so it is rewritten in place and synced rather than renamed (a rename would leave the mount showing the old file); **shortcut:** a power cut mid-write can truncate it.
* **No cookies, sessions, bearer tokens or API keys**: a middleware strips any `Set-Cookie`, a test checks every kind of response, and `GET /api/status` holds no hash, seed or default password (the default password is for the display only). Every response has `Date` and `Cache-Control: no-store`.

# HTTP API

| Method and path | Auth | Notes |
|---|---|---|
| `GET /healthcheck` | none | 200 or 503 (the container state is read within 3 s), `{"status","version","slot","checks":{"data","network","container"}}`; `data` and `network` are critical, `container` is reported only; writes nothing. |
| `GET /`, `GET /static/...` | none | The embedded page. |
| `POST /login`, `POST /api/pair/start`, `POST /api/pair` | open | Enrollment (above). |
| `GET /api/display` | none | `{"owner": "container"}` until step 09. |
| `GET /api/status`, `PUT /api/settings` | signed | Status (versions, available, blacklisted, `needs_os`, `unverified_available`, `failing`, `no_working_image`, events, notes) and validated settings (partial updates; unknown keys are rejected). |
| `POST /api/container/check`, `/apply`, `/rollback`, `/unblacklist` | signed | Check and apply (`{"version"}` optional), rollback (`{"restore_config": true|false}` required) and unblacklist. Long operations run in the background (202) and show in `status.operation`; one at a time (409). |
| `POST /api/container/restart`, `/api/host/reboot`, `/api/host/poweroff` | signed or key `container` | Reboot and power off stop the container first (60 s, then kill), forget it so the monitor does not restart it, and run after the answer has left. |
| `GET /api/unverified`, `POST /api/unverified/apply` | signed | Held downloads and their manual install by typed hash prefix. |
| `POST /api/password`, `GET`/`POST`/`DELETE /api/keys`, `GET`/`PUT /api/ssh-keys` | signed | Password change (exception: passwords in clear), key list/add/revoke (a key cannot revoke itself when it is the last one) and the host `pi` user's `authorized_keys`. |

Endpoints with serious impact are all signed, which is the ground rule's assessment: updates, power, keys, passwords and the update source. The only open endpoints are health, the page, the display owner and the enrollment entry points.

# Page, app and image

* **Page** (`os/updater/web`, served at `/`): status, settings, check, apply, rollback, password, SSH keys and enrolled keys. It signs in the browser with `static/sign.js`, a pure-JavaScript ECDSA P-384 RFC 9421 signer (`crypto.subtle` does not exist on plain HTTP) over the vendored `@noble/curves` bundle (versions and SHA-256 in `static/vendor/VENDOR.md`; the two npm RFC 9421 libraries sign through WebCrypto, so none was usable). The key is generated on `POST /login` and kept in `localStorage`.
* **Fixtures**: `testdata/gen_python_fixtures.py` (http-message-signatures 3.1.0, ML-DSA-87 and P-384) and `testdata/gen_js_fixtures.mjs` (the page's signer) write the JSON that `auth/verify_test.go` verifies through the Go `Verifier` (`TestPythonFixtures`, `TestJSSignerFixtures`).
* **App** (`amplipi/host_updater.py`, `amplipi/app.py`): with `AMPLIPI_HOST_KEY` (base64 ML-DSA-87 seed) and `updater_url` in `/etc/amplipi/host.json`, `POST /api/reboot` and `/api/shutdown` call `/api/host/reboot` and `/api/host/poweroff`, and the new `POST /api/restart` calls `/api/container/restart`, signed with key id `container`. A failure is a 502 and never a silent container-only action. Without them the app runs `systemctl` as before. Tested against a fake updater in `tests/test_rest.py`.
* **Image**: `os/build` compiles the binary on the host (`go` required) and `os/assemble` installs `/usr/sbin/amplipi-updater`, the `amplipi-updater` service (supervise-daemon, respawn forever, stops containers on shutdown or reboot) and `90-amplipi-container.rules`, which sets device groups to 100000 plus the container gid. The i2c, spi and gpio gids (999, 998, 997) are inferred from `groupadd --system` order, not checked on a unit.
* **Not done**: `os/tests/updater-qemu` (an end-to-end boot of the Alpine host OS in QEMU) was not written; the sandbox has no `/dev/kvm`. Instead `os/tests/updater-lxc IMAGE` (opt in with `AMPLIPI_UPDATER_LXC_IMAGE` in `tests/test_os_build.py`) runs the real updater binary as root against real LXC and a local release server signed with a throwaway key: it makes `br0`, installs a container image built by `container/build`, and checks verify, unpack, `lxc-start`, the container's `/healthcheck`, the stored password hash in the container's shadow, a 401 for an unsigned request, refusal of an image that does not match the signed `SHA256SUMS`, an image signed by an untrusted key held and not installed, then install-time rollback and the monitor's restart-then-rollback. Run on 2026-12-19 against an OCI image from `sudo CONTAINER_BUILD_PRIVILEGED=1 container/build` (x86_64 sandbox, privileged container, static address because systemd-networkd cannot start in a nested sandbox): all six steps passed, including both rollback scenarios (install-time rollback with blacklisting, and the monitor's restart-then-rollback). Still not exercised: DHCP, reboot, SSH forwarding, USB hotplug and pairing, as listed above. It does not cover the Alpine host, an unprivileged container with idmapped mounts, DHCP, reboot, the SSH forward, USB hotplug or pairing. It found three bugs that the fake-LXC unit tests could not: the xz input was read one byte per syscall (an image took hours to unpack), `volumes/config` was created root-owned so the app could not start, and `unverified_available` was missing from the status after a manual apply. The real-hardware items are listed in `os/HARDWARE_TEST.md`.

# System password

* Hash format `$6$rounds=N$salt$hash` (SHA-512 crypt) written from Drepper's specification; every test vector of the document is a unit test and the result is also checked against `openssl passwd -6`. `HashRounds` is 120000: one hash takes about 27 ms on a Ryzen 5 PRO 6650U, and the CM3+ is estimated to be about ten times slower, which gives the 250 ms target. **Not timed on a CM3+** (inference).
* The default password is four capitalised words of 3-7 letters, from the 4438 such words of the EFF Long Wordlist (CC BY 3.0 US, header of `auth/words.txt`).
* The sync reads both `pi` hashes from the shadow files (the container's from its rootfs, no exec), adopts only `$6$` hashes, lets the container win when both changed, and restores the stored hash on a side that holds anything else (`!`, `*`, yescrypt).

[^step-07]: Step 07: amplipi-updater (the specification)
[^plan]: Plan - minimal A/B host OS with AmpliPi in an LXC container
