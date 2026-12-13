---
type: Playbook
title: "Step 07: amplipi-updater (container lifecycle and API)"
description: "Specification for the static Go host service: release discovery, signature checks and key rotation, container install, health polling, failback with config restore, settings, login, host reboot for the web app and HTTP API."
tags: [plan, updater, go, incus, container]
status: draft
sources:
  - id: display-common
    resource: https://github.com/studcavity/AmpliPi/blob/main/amplipi/display/common.py
    title: amplipi/display/common.py (DefaultPass)
  - id: set-pass
    resource: https://github.com/studcavity/AmpliPi/blob/main/scripts/set_pass
    title: scripts/set_pass
generated: { by: "claude-code/claude-opus-5-5", at: "2026-12-13T00:00:00Z" }
---

`amplipi-updater` is the one long-running AmpliPi program on the host. This step builds its core: settings and state, login, the HTTP API with `/healthcheck`, finding and verifying releases, and running the AmpliPi container with restart and rollback. OS updates are [step 08](step-08-ab-updates.md) and the display [step 09](step-09-display.md); leave clean seams for both (interfaces below) but do not implement them. Part of [the OS and container plan](../operations/os-and-container-plan.md); its Decisions on failback, login and image trust are binding.

# Context

* Depends on: steps 03 (image, `/etc/amplipi/` files), 04 (`os/updater` module, `sig` package, signed releases), 05-06 (host, `/var/lib/amplipi-updater` on the data partition). Branch slug: `07-updater`. Commit type: `feat:`.
* Testable: unit tests with fakes; an integration test on x86_64 in QEMU (step 05 harness) against a local release server. Hardware device passthrough needs a unit.

# Constraints

* Go 1.27, static (`CGO_ENABLED=0`), standard library only in this step (`golang.org/x/image` is allowed from step 09). Build: `go build -trimpath -ldflags '-s -w -X main.version=<v>'`. Binary at `/usr/sbin/amplipi-updater` in the squashfs; `os/build` compiles it for the target arch (cross-compiling Go is fine).
* Talk to Incus through the `incus` CLI with `--format json` (no Incus Go client: it pulls a large dependency tree). Wrap every external command in one helper with a context timeout, captured stderr in errors, and a fake for tests.
* Every state or settings write is atomic: write `name.tmp`, `fsync`, rename, `fsync` the directory.
* Writes to the data partition happen only on user actions, downloads, or state changes (never on a timer).
* Logs go to stderr (OpenRC sends them to syslog, which is in RAM).

# Files on the host

| Path | Content |
|---|---|
| `/etc/amplipi-updater/keys/*.pub` | Trusted release keys (squashfs, read-only). |
| `/var/lib/amplipi-updater/keys/endorsed/` | Release keys endorsed by a trusted key during a rotation (`<id>.pub` with its `.pub.sig`); re-verified against the squashfs keys, link by link, every time they are loaded. |
| `/var/lib/amplipi-updater/settings.json` | User settings (below). |
| `/var/lib/amplipi-updater/state.json` | Installed, known-good and blacklisted container versions; the container NIC's MAC; last check times; display owner (step 09); OS trial state (step 08). |
| `/var/lib/amplipi-updater/auth.json` | The system (`pi`) password as a SHA-512 crypt hash, API key hashes, whether the default password is still in use, the default password itself (needed for the display, as today's `default_password.txt`). Mode 0600. |
| `/var/lib/amplipi-updater/pi.hash` | The same `$6$` hash alone on one line (mode 0600), read at boot by the host's `amplipi-users` service (step 05) to set the host `pi` password before SSH starts. |
| `/var/lib/amplipi-updater/downloads/` | In-progress and verified downloads; deleted after import. `downloads/unverified/` holds at most one download per kind (container, OS) that no trusted key verified, for the manual fallback below. |
| `/etc/init.d/amplipi-updater` | OpenRC service, `supervisor=supervise-daemon`, `respawn_delay=5`, `respawn_max=0`, depends on `net incusd`, `after amplipi-clock`. |

`settings.json` (defaults in brackets): `auto_update.container` (`off`/`download`/[`apply`]), `auto_update.os` (`off`/[`download`]/`apply`; consumed in step 08), `source` ([`{"type": "github", "repo": "studcavity/AmpliPi"}`] or `{"type": "index", "url": "..."}` for tests and mirrors), `check_interval_hours` [24]. Unknown keys are kept on rewrite.

# Release discovery and verification (`release` package)

* GitHub source: `GET https://api.github.com/repos/<repo>/releases?per_page=50` (no token; set `User-Agent: amplipi-updater/<version>`; honour 403/429 by backing off to the next scheduled check). Container releases: tag matches `^\d+\.\d+\.\d+$`, not draft, not prerelease. Asset for this machine: `amplipi-<tag>-<arch>.tar.xz` where `<arch>` is `amd64` or `arm64` from `runtime.GOARCH`. Each release must also have `SHA256SUMS` and `SHA256SUMS.sig`; skip releases without them (log once).
* Index source (tests, mirrors): `GET <url>/index.json` = `[{"tag": "...", "assets": {"name": "url", ...}}]`; same filtering.
* Download into `downloads/<name>.part` with HTTP range resume; refuse if free space on the data partition is under 2x the asset size plus 512 MiB. Then: download `SHA256SUMS` and its `.sig`, `sig.Verify` with the trusted keys, find the asset's line, compare SHA-256 of the file. Any failure deletes the files and records the error in the status. **No code path imports or executes an unverified file**: make the verified file a distinct type (for example `type VerifiedFile struct{ path string }` constructed only by the verifier) so the compiler enforces it.
* **Compatibility first** (review G4): before downloading an image, download the release's `amplipi-<version>-container.json` and verify it through `SHA256SUMS` like any asset. If its `min_os_version` is newer than the running OS (`/etc/amplipi-os-release`), skip the release, report `needs_os: <min_os_version>` in the status, and name the newest OS release that satisfies it (step 08 installs it if `auto_update.os` is `apply`). Manual apply of such an image is refused with the same message.
* **Key rotation** (review G5): if no trusted key verifies `SHA256SUMS.sig`, look for release assets `release-mldsa87-<id>.pub` and `.pub.sig`. If `sig.VerifyEndorsement` accepts one with a trusted key (from the squashfs, or an endorsed key whose own chain verifies), save it under `keys/endorsed/` and verify again. Chains may be several links long; every link is checked at load.
* **Unverified downloads** (review G5, manual fallback): if verification still fails, move the file to `downloads/unverified/` (replacing an older one of the same kind), keep the last verified image untouched, and report `unverified_available` with the version. Nothing automatic ever uses it. `GET /api/unverified` shows, per held file: version, SHA-256, the full `SHA256SUMS` text and its signature's key id if any, the keys tried, and the release URL, so the user can check the hash out of band. `POST /api/unverified/apply` (`{"kind": "container", "version", "sha256_prefix"}`) proceeds only if `sha256_prefix` equals the first 8 hex digits of the held file's SHA-256; it logs a WARNING, records the event in state (shown in status) and installs through the normal path. In code, the only other constructor of `VerifiedFile` is `UserConfirmed(path, sha256Prefix)`, called from this handler alone.
* Checks run at boot + random 5-15 min, then every `check_interval_hours` + random 0-6 h. A manual check is an API call.

# Container lifecycle (`container` package)

Naming: image alias `amplipi/<version>`; instance `amplipi-<version with dots replaced by dashes>`; custom volume `amplipi-config`; profile `amplipi`.

**Setup** (idempotent, at every start): storage pool `default` (driver `dir`, source `/var/lib/incus/storage-pools/default`) if missing; custom volume `amplipi-config` if missing; profile `amplipi` (re)written from the template for this arch:

* `root` disk on `default` with `size=8GiB` (project quota; **verify** Incus enforces it on `dir` with `prjquota`, and report what happens when exceeded).
* `eth0`: `nictype=bridged`, `parent=br0`, `hwaddr=<state.mac>` (generate a locally administered MAC once, store in state): a stable MAC keeps the container's DHCP address across image updates. The host keeps the physical MAC (and the unit's existing DHCP reservation); the container's DHCP client sends host name `amplipi` (step 03), so `amplipi.lan`-style names and mDNS find it after its address changes.
* `config`: disk device from volume `amplipi-config` at `/home/pi/.config/amplipi`.
* `state`: disk device from a second custom volume `amplipi-state` at `/var/lib/amplipi` (container SSH host keys, config backups, last version; used by `container/firstboot`, step 03).
* `ssh`: proxy device `listen=tcp:0.0.0.0:22`, `connect=tcp:127.0.0.1:22`, so the host's port 22 reaches the container's SSH (the host's own SSH is on 2222). The container's own address serves port 22 directly.
* arm64 hardware devices (each `required=false` so a missing one does not block start): `unix-char` for `/dev/i2c-1`, `/dev/spidev1.0`, `/dev/spidev1.1`, `/dev/spidev2.0`, `/dev/spidev2.1`, `/dev/gpiochip0`, `/dev/gpiomem` (what `RPi.GPIO` opens: preamp reset and boot pins, the EEPROM write-protect pin, the e-ink panel; created by the `raspberrypi-gpiomem` module, step 05; **verify** the node name on a CM3+), `/dev/ttyAMA0` (and `/dev/serial0` target), every `/dev/snd/*` node present at setup, a `unix-hotplug` device for sound nodes that appear later (USB DACs; **verify** Incus 7 supports a subsystem filter for `unix-hotplug`, otherwise one entry per supported USB audio vendor), a `usb` device for the RTL-SDR dongle (`vendorid=0bda`, `productid=2838`) for FM radio, `gid` set to the matching group in the container (`i2c`, `spi`, `gpio`, `dialout`, `audio`; **verify** the GIDs Debian assigns in the image and set `gid=` accordingly). **Verify** each stream and the preamp firmware flash work with these on a unit; list what fails.
* `security.privileged=false`. `boot.autostart=false` (the updater starts it, so it controls ordering and rollback).

**Environment.** Before each start:

* push `/etc/amplipi/amplipi.env` with **explicit** values: `MOCK_CTRL=false` and `AMPLIPI_EXPECT_HW=true` when the host has `/dev/i2c-1`, else `MOCK_CTRL=true` and `AMPLIPI_EXPECT_HW=false`; `MOCK_STREAMS=false` when sound devices exist, else `true`. `AMPLIPI_EXPECT_HW` makes the app's `/healthcheck` fail if it silently fell back to mock mode (step 02, review B5);
* push `/etc/amplipi/host.json` (`{"updater_url": "http://<host br0 IPv4>:5001"}`);
* set `environment.AMPLIPI_HOST_KEY` on the instance to 32 fresh random bytes (base64) at **every** start (review G2): the key that authenticates the container's host reboot and power-off requests. It is never written to a file by the updater; after an updater restart it is read back with `incus config get`;
* set or clear `environment.AMPLIPI_RESTORE_BACKUP` (rollback, below).

**Starting an instance** (every start: install, restart, rollback, boot) goes through one function: write the environment, start, then apply the stored `pi` hash (`incus exec <instance> -- usermod -p '<hash>' pi`) and only then mark the instance as synced. The password sync never reads a hash from an instance not yet marked synced since its start, so a rollback to an older instance cannot bring back the password it had (review B4).

**Install** a verified image file (`version`):

1. `incus image import <file> --alias amplipi/<version>`.
2. `incus init amplipi/<version> <instance> --profile amplipi`.
3. Password: run the sync (below) first so the stored hash is current, then set it in the new instance: `incus exec <new> -- usermod -p '<hash>' pi` (pass the hash as one argument, never through a shell). Write `/home/pi/.config/amplipi/default_password.txt` only if it does not exist in the volume (mirrors `scripts/set_pass`).[^set-pass]
4. Stop the old instance (timeout 60 s, then force), start the new one, then wait for healthy (below) for up to 5 min.
5. Healthy: mark `known_good`, keep the previous instance stopped as the rollback target, delete older instances and their images (keep exactly two versions). Unhealthy: stop it, start the previous instance with `AMPLIPI_RESTORE_BACKUP=<previous>-to-<failed>` (the config backup `container/firstboot` made before the failed version first ran; changes made on the failed version are lost, which is logged and shown in status), clear the variable once the previous instance is healthy, add the version to `blacklist` with the reason, delete the failed instance and image.

**First install** (no instance yet): same, with no previous instance; on failure keep retrying the newest non-blacklisted release with backoff (1, 2, 4 ... up to 60 min) and report `no_working_image`.

**Health polling** (`monitor` loop, every 30 s): `GET http://<instance IP>/healthcheck` (IP from `incus list --format json`; timeout 5 s). 3 failures in a row: `incus restart`. 3 restarts within 15 min: roll back to the known-good previous instance (restoring the config backup as in Install step 5) and blacklist the current version (if the current version *is* the only known-good one, keep restarting with backoff and report `failing`). The instance stopping by itself counts as a failure.

**Auto-update.** `apply`: install the newest non-blacklisted release newer than the running one after a check. `download`: download and verify, then wait for `POST /api/container/apply`. `off`: only manual checks.

# System password and login (`auth` package)

One password, the **system password**, is the `pi` password on the host and in the container and the updater's login. The web app's admin password is separate and untouched by the updater.

* First start with no `auth.json`: generate a default password the way `scripts/set_pass` does today: 4 words of 3-7 letters, first letter of each capitalised, no separator (`xkcdpass -n 4 --min 3 --max 7 -d '' -C first`, about 48 bits). Embed a word list of at least 4000 such words as `os/updater/auth/words.txt` taken from a list whose licence allows it (record the source and licence in the file header), and pick with `crypto/rand`. Store its hash, set `default_in_use=true`, and apply it to the host and container. The display (step 09) shows it while `default_in_use`.[^display-common]
* Hash format: SHA-512 crypt (`$6$rounds=N$salt$hash`), so the same string works in the host's and the container's `/etc/shadow`. Implement it in Go in `auth/sha512crypt.go` from Ulrich Drepper's published specification ("Unix crypt using SHA-256 and SHA-512"), with every test vector from that document as unit tests. 16-character salt from `crypto/rand`; `rounds` tuned so one hash takes about 250 ms on a CM3+ (**verify** by timing; record N). Compare hashes in constant time. `default_in_use` is recomputed by checking the default password against the current hash whenever the hash changes.
* **Sync** (every 60 s, reads only unless something changed): read the host's `pi` hash from `/etc/shadow` and the container's (`incus exec <instance> -- getent shadow pi`). If one differs from the stored hash, it was changed with `passwd` on that side: store it (both files, atomically), apply it to the other side (`chpasswd -e` on the host with `pi:<hash>` on stdin; `usermod -p` in the container) and recompute `default_in_use`. If both differ from the stored hash, the container's wins and the event is logged. A hash that is not `$6$` (for example `yescrypt` if the container's PAM change was undone) is not adopted: log it, re-apply the stored hash to that side, and report it in `/api/status`.
* Login: `POST /login` (form `password`) checks the password against the stored hash and sets cookie `amplipi-updater-session` (32 random bytes, `HttpOnly`, `SameSite=Strict`, `Path=/`, 24 h, in memory only: a restart logs everyone out). API clients send `Authorization: Bearer <api key>`; API keys are 32 random bytes shown once and stored as SHA-256.
* `POST /api/password` (body `{"current", "new"}`; minimum 8 characters) computes the new hash, stores it, applies it to both sides, and recomputes `default_in_use`.
* Rate limit failed logins: 5 per minute per client IP, then 429.
* State-changing requests must be `POST` with either the Bearer header or the session cookie plus a matching `Origin` header (CSRF).

# HTTP API (port 5001, all interfaces)

| Method and path | Auth | Purpose |
|---|---|---|
| `GET /healthcheck` | none | 200 when the host is healthy, else 503. JSON: `{"status": "ok"|"failing", "version", "slot", "checks": {"data": ..., "incus": ..., "network": ..., "container": ...}}`. Critical: `data` (`/run/amplipi/boot-status` is `OK` and the data mount is writable per `access(2)`, no write), `incus` (`incus query /1.0` succeeds in 5 s), `network` (`br0` has an IPv4 address). `container` is reported (state, version, last health) but **not** critical here; step 08 decides how it affects a trial boot. Must not write anything. |
| `GET /` | login page if not logged in | One small HTML page (embedded with `embed`), no JavaScript framework: status, settings form, password change, check/apply/rollback buttons, SSH keys. |
| `GET /api/status` | yes | Versions (OS, container running/known-good/available/blacklisted), slot, last check, errors, settings. |
| `PUT /api/settings` | yes | Validate then save `auto_update`, `source`, `check_interval_hours`. |
| `POST /api/container/check` | yes | Check now. |
| `POST /api/container/apply` | yes | Body `{"version": "x.y.z"}` (optional: newest). |
| `POST /api/container/rollback` | yes | Body `{"restore_config": true|false}` (required: the page asks). Switch to the previous instance, restoring the config backup if asked, and blacklist the current version. |
| `GET /api/unverified`, `POST /api/unverified/apply` | yes | The manual fallback for downloads no trusted key verifies (above). |
| `POST /api/host/reboot`, `POST /api/host/poweroff` | yes, or the container's HMAC | Stop the container (60 s, then force) and reboot or power off the host. Besides a login or API key, accepts a request from the container's own IP carrying `X-AmpliPi-Time` (Unix seconds, within 60 s of now) and `X-AmpliPi-Signature`, hex HMAC-SHA256 with `AMPLIPI_HOST_KEY` over `<method>\n<path>\n<time>`; each signature is accepted once (in-memory replay cache). |
| `POST /api/container/unblacklist` | yes | Body `{"version"}`. |
| `POST /api/password` | yes | Body `{"current", "new"}`. |
| `POST /api/apikeys`, `DELETE /api/apikeys/<id>` | yes | Create (returns the key once) or revoke. |
| `GET`/`PUT /api/ssh-keys` | yes | The host `pi` user's `authorized_keys`, persisted at `/data/host/ssh/pi_authorized_keys` (validate each line starts with a known key type). Container SSH keys are managed inside the container as usual. |
| `GET /api/display` | none | Read-only display owner for the container's display service (step 09 fills it in; until then always `{"owner": "container"}`). |

Seams for later steps: an `OSManager` interface (`Status()`, `Check()`, `Install(version)`, `Commit()`) with a no-op implementation now (step 08), and a `Display` interface (`Show(screen)`, `Release()`, `Acquire()`) with a no-op implementation (step 09).

# Web app side (Python, in this repo)

`amplipi/app.py` keeps `POST /api/reboot` and `POST /api/shutdown` (Home Assistant and other clients use them): when `AMPLIPI_HOST_KEY` is set and `/etc/amplipi/host.json` names an `updater_url`, they save state and call the updater's `/api/host/reboot` or `/api/host/poweroff` with the HMAC headers; otherwise they behave as today. A new `POST /api/restart` restarts only the container (`sudo systemctl reboot` inside it), and the web app's settings gain a "Restart AmpliPi" button for it next to Reboot and Shutdown. Tests in `tests/test_rest.py` with a fake updater: signature format, fallback without the key, and that the key never appears in a response or log.

# Tests

* Unit (`go test ./...`, no network, no Incus): release filtering and asset selection; signature and checksum failure paths (each deletes files and never reaches import: test through the `VerifiedFile` type); atomic writes; settings validation; SHA-512 crypt test vectors; password sync cases (host changed, container changed, both changed, non-`$6$` hash); session expiry; rate limit; CSRF rejection; failback state machine driven by a fake clock and a fake Incus runner (3 failures restart; 3 restarts in 15 min roll back and blacklist; known-good-only keeps retrying); install flow with fake Incus (order of commands, password copy, two versions kept). Also: the start function sets a fresh `AMPLIPI_HOST_KEY` on every start and applies the stored hash before the sync may read the instance (a rollback to an instance with an older hash does not change the stored hash); explicit `MOCK_CTRL`/`AMPLIPI_EXPECT_HW` for both host cases; rollback sets and later clears `AMPLIPI_RESTORE_BACKUP`; `min_os_version` filtering; endorsement chains (valid, broken link, unendorsed); unverified holding, wrong and right hash prefix, and that auto-update never applies it; HMAC acceptance, expired time, replay, wrong source IP.
* Integration, `os/tests/updater-qemu` (x86_64): build an OS image with `--extra-keys` holding a throwaway key; serve an `index.json` with two container images signed by that key from a local HTTP server reachable from the guest; set `source` to it via the API. Pass when: first boot installs the newest image and `GET /healthcheck` on 5001 returns 200 with a running container; a third "broken" image (its web unit disabled) is applied, rolled back within 15 min, and blacklisted; the container's DHCP address is the same before and after. Also: a release whose `min_os_version` is above the test OS is skipped with `needs_os`; a release signed by a new key endorsed by the test key is accepted; one signed by an unendorsed key lands in `unverified` and installs only through `POST /api/unverified/apply` with the right hash prefix; `POST /api/reboot` on the container reboots the VM.
* Hardware (in `os/HARDWARE_TEST.md`; state whether run): every stream and the preamp firmware flash work with the passed-through devices; a USB DAC plugged in after start appears in the container; **24 h flash-write test**: record `/sys/block/mmcblk0/stat` write counters over 24 h idle and over 24 h playing, and list (or fix) every writer found (`fatrace` or `inotifywait` on the data mount help) (review G7).
* `go vet`, `gofmt -l` clean.

# Deliverables

`os/updater/...` (packages `release`, `container`, `auth`, `api`, `state`, `cmd/amplipi-updater`), `os/rootfs/etc/init.d/amplipi-updater`, `os/build` compiling and installing the binary, `os/tests/updater-qemu`, the `amplipi/app.py` and web app changes with their tests, `os/HARDWARE_TEST.md` additions. `CHANGELOG.md` (`Updates`: new host updater with automatic container updates, rollback with config restore and key rotation; `Web App`: Restart AmpliPi button, Reboot and Shutdown act on the host). OKF: a page `okf/operations/host-updater.md` (API, files, failback, settings), the host OS page and the plan updated.

# Acceptance criteria

- [ ] All unit tests pass; the QEMU integration test passes (or what blocked it is stated).
- [ ] An unsigned, wrongly signed or checksum-mismatched image is never imported (tests prove it).
- [ ] Auto-update settings `off`/`download`/`apply` behave as specified for the container.
- [ ] `/healthcheck` needs no login, writes nothing, answers within 5 s.
- [ ] The container keeps its MAC/IP, config and state volumes, and SSH host keys across updates.
- [ ] Automatic rollback restores the pre-upgrade config backup; manual rollback asks.
- [ ] Images needing a newer OS are never installed; key rotation through an endorsement works without an OS update; unverified downloads install only after the typed hash prefix.
- [ ] The web app's Reboot and Shutdown act on the host through the per-start key; Restart AmpliPi restarts only the container.
- [ ] On hardware, the app never silently runs mock: `AMPLIPI_EXPECT_HW` is set and `/healthcheck` fails when the preamp bus is mocked.
- [ ] One system password: changing it through the API, or with `passwd` on the host or in the container, changes it on both sides within 60 s and survives reboots and container updates (unit tests with fakes; QEMU test changes it in the container and logs in to the host on port 2222 with it).

# Out of scope

OS slot updates and trial commit (08), display (09), Wi-Fi, USB storage sharing into the container (record as a follow-up if not trivially solved by a host mount plus an Incus disk device with `propagation=rslave`).

[^display-common]: amplipi/display/common.py (DefaultPass)
[^set-pass]: scripts/set_pass
