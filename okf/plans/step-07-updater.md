---
type: Playbook
title: "Step 07: amplipi-updater (container lifecycle and API)"
description: "Specification for the static Go host service: release discovery, signature checks and key rotation, LXC container install, health polling, failback with config restore, settings, RFC 9421 signed requests and key enrollment, host reboot for the web app and HTTP API."
tags: [plan, updater, go, lxc, container, rfc9421]
status: draft
sources:
  - id: display-common
    resource: https://github.com/studcavity/AmpliPi/blob/main/amplipi/display/common.py
    title: amplipi/display/common.py (DefaultPass)
  - id: set-pass
    resource: https://github.com/studcavity/AmpliPi/blob/main/scripts/set_pass
    title: scripts/set_pass
  - id: lxc-conf
    resource: https://linuxcontainers.org/lxc/manpages/man5/lxc.container.conf.5.html
    title: lxc.container.conf(5)
  - id: decision
    resource: "maintainer decisions in a planning session with claude-code, 2026-12-13: LXC instead of Incus; RFC 9421 for control endpoints; CNSA-only algorithms; library policy for the updater"
    title: Maintainer decisions on LXC and request signing
generated: { by: "claude-code/claude-opus-5-5", at: "2026-12-13T00:00:00Z" }
---

`amplipi-updater` is the one long-running AmpliPi program on the host. This step builds its core: settings and state, signed requests and key enrollment, the HTTP API with `/healthcheck`, finding and verifying releases, and running the AmpliPi container with restart and rollback. OS updates are [step 08](step-08-ab-updates.md) and the display [step 09](step-09-display.md); leave clean seams for both (interfaces below) but do not implement them. Part of [the OS and container plan](../operations/os-and-container-plan.md); its Decisions on failback, login and image trust are binding, and so is [the LAN security ground rule](../architecture/network-security.md) for every endpoint.

# Context

* Depends on: steps 03 (image, `/etc/amplipi/` files), 04 (`os/updater` module, `sig` package, signed releases), 05-06 (host, `/var/lib/amplipi-updater` on the data partition). Branch slug: `07-updater`. Commit type: `feat:`.
* Testable: unit tests with fakes; an integration test on x86_64 in QEMU (step 05 harness) against a local release server. Hardware device passthrough needs a unit.

# Constraints

* Go 1.27, static (`CGO_ENABLED=0`). The goal is **as few system dependencies as possible**, so the binary keeps working across OS images and kernels and in a broken or partly updated recovery state (maintainer decision).[^decision] Pure-Go modules are fine: `github.com/yaronf/httpsign` (request signatures), `github.com/ulikunitz/xz` (image decompression) and `golang.org/x/sys/unix` here, and `golang.org/x/image` from step 09. Prefer a syscall from Go over shelling out to a host tool where both are simple; never link C. Pin every module in `go.sum` and list it with its licence in the PR. Build: `go build -trimpath -ldflags '-s -w -X main.version=<v>'`. Binary at `/usr/sbin/amplipi-updater` in the squashfs; `os/build` compiles it for the target arch (cross-compiling Go is fine).
* Drive the container with the **LXC command-line tools** (`lxc-start`, `lxc-stop`, `lxc-info`, `lxc-attach`), not `liblxc` (it needs cgo).[^decision] Wrap every external command in one helper with a context timeout, captured stderr in errors, and a fake for tests.
* Every state or settings write is atomic: write `name.tmp`, `fsync`, rename, `fsync` the directory.
* Writes to the data partition happen only on user actions, downloads, or state changes (never on a timer).
* Logs go to stderr (OpenRC sends them to syslog, which is in RAM).

# Files on the host

| Path | Content |
|---|---|
| `/etc/amplipi-updater/keys/*.pub` | Trusted release keys (squashfs, read-only). |
| `/var/lib/amplipi-updater/keys/endorsed/` | Release keys endorsed by a trusted key during a rotation (`<id>.pub` with its `.pub.sig`); re-verified against the squashfs keys, link by link, every time they are loaded. |
| `/var/lib/amplipi-updater/settings.json` | User settings (below). |
| `/var/lib/amplipi-updater/state.json` | `schema` (1; files only gain keys, see step 12), installed, known-good and blacklisted container versions; the container NIC's MAC; last check times; display owner (step 09); OS trial state (step 08). |
| `/var/lib/amplipi-updater/auth.json` | The system (`pi`) password as a SHA-512 crypt hash, whether the default password is still in use, the default password itself (needed for the display, as today's `default_password.txt`). Mode 0600. |
| `/var/lib/amplipi-updater/clients.json` | Enrolled client public keys for request signatures: per key id, its name, algorithm (`ml-dsa-87` or `ecdsa-p384-sha384`), public key (PEM), when and how it was enrolled (`ssh`, `pairing`, `password`). Public data, mode 0644. |
| `/var/lib/amplipi-updater/containers/<instance>/rootfs/` | Unpacked container root filesystems (at most two instances), each its own ext4 project with an 8 GiB quota. |
| `/var/lib/amplipi-updater/volumes/config/`, `volumes/state/` | The container's persistent directories, bind-mounted into every instance (below). |
| `/run/amplipi-updater/lxc/<instance>/config` | The LXC configuration, **generated at every start** from a template in the binary (tmpfs, mode 0600: it holds the per-start key). Nothing LXC needs survives a reboot, so an OS rollback has no LXC state to restore. |
| `/var/lib/amplipi-updater/pi.hash` | The same `$6$` hash alone on one line (mode 0600), read at boot by the host's `amplipi-users` service (step 05) to set the host `pi` password before SSH starts. |
| `/var/lib/amplipi-updater/downloads/` | In-progress and verified downloads; deleted after import. `downloads/unverified/` holds at most one download per kind (container, OS) that no trusted key verified, for the manual fallback below. |
| `/etc/init.d/amplipi-updater` | OpenRC service, `supervisor=supervise-daemon`, `respawn_delay=5`, `respawn_max=0`, depends on `net cgroups lxcfs`, `after amplipi-clock`. |

`settings.json` (defaults in brackets): `auto_update.container` (`off`/`download`/[`apply`]), `auto_update.os` (`off`/[`download`]/`apply`; consumed in step 08), `source` ([`{"type": "github", "repo": "studcavity/AmpliPi"}`] or `{"type": "index", "url": "..."}` for tests and mirrors), `check_interval_hours` [24]. Unknown keys are kept on rewrite.

# Release discovery and verification (`release` package)

* GitHub source: `GET https://api.github.com/repos/<repo>/releases?per_page=50` (no token; set `User-Agent: amplipi-updater/<version>`; honour 403/429 by backing off to the next scheduled check). Container releases: tag matches `^\d+\.\d+\.\d+$`, not draft, not prerelease. Asset for this machine: `amplipi-<tag>-<arch>.oci.tar` where `<arch>` is `amd64` or `arm64` from `runtime.GOARCH`. Each release must also have `SHA256SUMS` and `SHA256SUMS.sig`; skip releases without them (log once).
* Index source (tests, mirrors): `GET <url>/index.json` = `[{"tag": "...", "assets": {"name": "url", ...}}]`; same filtering.
* Download into `downloads/<name>.part` with HTTP range resume; refuse if free space on the data partition is under 2x the asset size plus 512 MiB. Then: download `SHA256SUMS` and its `.sig`, `sig.Verify` with the trusted keys, find the asset's line, compare SHA-256 of the file. Any failure deletes the files and records the error in the status. **No code path imports or executes an unverified file**: make the verified file a distinct type (for example `type VerifiedFile struct{ path string }` constructed only by the verifier) so the compiler enforces it.
* **Compatibility first** (review G4): before downloading an image, download the release's `amplipi-<version>-container.json` and verify it through `SHA256SUMS` like any asset. If its `min_os_version` is newer than the running OS (`/etc/amplipi-os-release`), skip the release, report `needs_os: <min_os_version>` in the status, and name the newest OS release that satisfies it (step 08 installs it if `auto_update.os` is `apply`). Manual apply of such an image is refused with the same message.
* **Key rotation** (review G5): if no trusted key verifies `SHA256SUMS.sig`, look for release assets `release-mldsa87-<id>.pub` and `.pub.sig`. If `sig.VerifyEndorsement` accepts one with a trusted key (from the squashfs, or an endorsed key whose own chain verifies), save it under `keys/endorsed/` and verify again. Chains may be several links long; every link is checked at load.
* **Unverified downloads** (review G5, manual fallback): if verification still fails, move the file to `downloads/unverified/` (replacing an older one of the same kind), keep the last verified image untouched, and report `unverified_available` with the version. Nothing automatic ever uses it. `GET /api/unverified` shows, per held file: version, SHA-256, the full `SHA256SUMS` text and its signature's key id if any, the keys tried, and the release URL, so the user can check the hash out of band. `POST /api/unverified/apply` (`{"kind": "container", "version", "sha256_prefix"}`) proceeds only if `sha256_prefix` equals the first 8 hex digits of the held file's SHA-256; it logs a WARNING, records the event in state (shown in status) and installs through the normal path. In code, the only other constructor of `VerifiedFile` is `UserConfirmed(path, sha256Prefix)`, called from this handler alone.
* Checks run at boot + random 5-15 min, then every `check_interval_hours` + random 0-6 h. A manual check is an API call.

# Container lifecycle (`container` package)

Plain LXC, no daemon (maintainer decision, replacing Incus: about 4 MiB installed (9 MiB with lxcfs) and no resident manager, against about 100 MiB installed and a 76 MB resident `incusd`, measured 2026-12-13; no image or instance database, so nothing to migrate or restore across OS versions).[^decision] The updater owns all container state as plain directories and files, and generates the LXC configuration every time. Naming: instance `amplipi-<version with dots replaced by dashes>`; LXC path `-P /run/amplipi-updater/lxc` on every command.

**Install a verified image** (`version`; step 03's OCI image archive: the config labels (`version`, `min_os_version`, `os=amplipi`) are checked against the release, and the layers are unpacked in order into one root filesystem):

1. Create `containers/<instance>/` and give it an ext4 project id with the inherit flag (`FS_IOC_FSSETXATTR` with `FS_XFLAG_PROJINHERIT`) and an 8 GiB hard limit (`quotactl` `Q_SETQUOTA` on `PRJQUOTA`), both through `golang.org/x/sys/unix`. **Verify** on the data partition (`prjquota`) that writing past the limit fails with `ENOSPC` inside the container, and report what the app does then.
2. Read the archive with `archive/tar`: `index.json` → manifest → config (labels, and the layer order) → layer blobs (gzip or plain tar, by media type; check each blob's SHA-256 against its digest). Unpack the layers in order into `rootfs.tmp/`, honouring OCI whiteouts (`.wh.<name>` deletes a lower entry, `.wh..wh..opq` clears a directory) so the result equals the image's final filesystem. Keep owners, modes, symlinks, hard links and xattrs; skip device nodes (LXC populates `/dev`). Refuse entries whose path is absolute or contains `..`, and never follow a symlink while extracting (open with `openat2` `RESOLVE_BENEATH`): the archive is signed, but this is a trust boundary. `fsync`, rename to `rootfs/`, delete the archive. The image's entrypoint (`/sbin/init`) and stop signal come from the config; the generated LXC configuration uses them as `lxc.init.cmd` and `lxc.signal.halt`.
3. Password: run the sync (below) so the stored hash is current; the start function applies it. Write `/home/pi/.config/amplipi/default_password.txt` in `volumes/config/` only if it does not exist (mirrors `scripts/set_pass`).[^set-pass]
4. Stop the old instance (`lxc-stop -t 60`, then `-k`), start the new one, wait for healthy for up to 5 min.
5. Healthy: mark `known_good`, keep the previous instance stopped as the rollback target, delete older instance directories (keep exactly two). Unhealthy: stop it, start the previous instance with `AMPLIPI_RESTORE_BACKUP=<previous>-to-<failed>` (the config backup `container/firstboot` made before the failed version first ran; changes made on the failed version are lost, which is logged and shown in status), clear the variable once the previous instance is healthy, blacklist the version with the reason, delete the failed instance.

**The generated LXC configuration** (one template per arch, in the binary; values from state):[^lxc-conf]

* `lxc.uts.name = amplipi`; `lxc.rootfs.path = dir:/var/lib/amplipi-updater/containers/<instance>/rootfs`; `lxc.include` of LXC's `common.conf` and `userns.conf`; `lxc.idmap = u 0 100000 65536` and `g 0 100000 65536` (unprivileged). The files on disk stay owned by host root, and `lxc.rootfs.options = idmap=container` maps them (an idmapped mount, kernel 5.12+ on ext4; it also handles file capabilities). **Verify** with Alpine's LXC that the container boots and that `ping` (a file-capability binary) works. If idmapped mounts fail, shift the IDs at unpack instead: add 100000 to each owner, and rewrite `security.capability` as v3 with root id 100000. Record which method was used.
* lxcfs for `/proc/cpuinfo`, `/proc/meminfo` and friends: the `lxc.hook.mount` and `lxc.mount.entry` lines Alpine's `lxcfs` package documents (**verify** the path).
* Network: `lxc.net.0.type = veth`, `link = br0`, `flags = up`, `hwaddr = <state.mac>`. Generate a locally administered MAC once and store it in state: a stable MAC keeps the container's DHCP address across image updates. The host keeps the physical MAC (and the unit's existing DHCP reservation). The container's DHCP client sends host name `amplipi` (step 03), so `amplipi.lan`-style names and mDNS find it after its address changes.
* Persistent directories: `lxc.mount.entry` binds `volumes/config` to `home/pi/.config/amplipi`, and `volumes/state` to `var/lib/amplipi` (container SSH host keys, config backups, last version; used by `container/firstboot`, step 03). Both are mounted `bind,create=dir,idmap=container` (**verify** that the option is accepted on mount entries; otherwise shift their owners as above).
* Hardware (arm64, each entry `optional` so a missing node does not block start):
  * `lxc.mount.entry` binds for `/dev/i2c-1`, `/dev/spidev1.0`, `/dev/spidev1.1`, `/dev/spidev2.0`, `/dev/spidev2.1`, `/dev/gpiochip0`, `/dev/gpiomem` (what `RPi.GPIO` opens; created by `raspberrypi-gpiomem`, step 05; **verify** the name on a CM3+) and `/dev/ttyAMA0`.
  * `lxc.cgroup2.devices.allow` for each of those, with the major and minor read from the host node at start (some majors are dynamic).
  * **Hotplug without a manager**: the *directories* `/dev/snd` and `/dev/bus/usb` are bind-mounted, and `c 116:* rwm` (ALSA) and `c 189:* rwm` (USB) are allowed, so a USB DAC or the RTL-SDR dongle plugged in later appears in the container by itself.
  * Ownership: device nodes are not idmapped, so a host udev rule (`os/rootfs/etc/udev/rules.d/90-amplipi-container.rules`, step 05 installs eudev) sets each node's group to 100000 plus the matching container group (`i2c`, `spi`, `gpio`, `dialout`, `audio`, `plugdev`) and mode 0660. **Verify** the GIDs Debian assigns in the image, and that each stream and the preamp firmware flash work on a unit; list what fails.
* `lxc.environment = AMPLIPI_HOST_KEY=<seed>` and, during a rollback, `AMPLIPI_RESTORE_BACKUP=<...>`.
* Not started at boot by anything but the updater, so it controls ordering and rollback.

**Environment.** Before each start the updater writes, into the instance's rootfs and only when the content changed (so unchanged starts write nothing to flash):

* `/etc/amplipi/amplipi.env` with **explicit** values:
  * `MOCK_CTRL=false` and `AMPLIPI_EXPECT_HW=true` when the host has `/dev/i2c-1`, else `MOCK_CTRL=true` and `AMPLIPI_EXPECT_HW=false`;
  * `MOCK_STREAMS=false` when sound devices exist, else `true`.

  `AMPLIPI_EXPECT_HW` makes the app's `/healthcheck` fail if the app silently fell back to mock mode (step 02, review B5).
* `/etc/amplipi/host.json` with `{"updater_url": "http://<host br0 IPv4>:5001"}`.

The **per-start key** (review G2) is a fresh **ML-DSA-87** key pair made at **every** start. Only its 32-byte seed goes to the container, base64-encoded in `AMPLIPI_HOST_KEY` through `lxc.environment` in the tmpfs config. The updater keeps the public key in memory under key id `container`, and after an updater restart re-derives it from the seed in that tmpfs config. The seed is never written to flash or logged.

**SSH on the host's port 22.** The updater listens on the host's TCP port 22 and copies each connection to the container's address, port 22, while the container runs (a few lines of `net` and `io.Copy`, replacing Incus's proxy device; the host's own SSH is on 2222). The container sees the connection as coming from the host's address. Its own address serves port 22 directly.

**Starting an instance** (every start: install, restart, rollback, boot) goes through one function:

1. Generate the config and write the environment.
2. `lxc-start -n <instance>`.
3. Apply the stored `pi` hash (`lxc-attach --clear-env -n <instance> -- usermod -p <hash> pi`, with the hash as one argument, never through a shell).
4. Only then mark the instance as synced.

The password sync never reads a hash from an instance not yet marked synced since its start, so a rollback to an older instance cannot bring back the password it had (review B4).

**First install** (no instance yet): same, with no previous instance; on failure keep retrying the newest non-blacklisted release with backoff (1, 2, 4 ... up to 60 min) and report `no_working_image`.

**Health polling** (`monitor` loop, every 30 s): `GET http://<instance IP>/healthcheck` (IP from `lxc-info -iH`; timeout 5 s). 3 failures in a row: restart (stop, then the start function). 3 restarts within 15 min: roll back to the known-good previous instance (restoring the config backup as in Install step 5) and blacklist the current version. If the current version *is* the only known-good one, keep restarting with backoff and report `failing`. The instance stopping by itself (`lxc-info -sH` is `STOPPED`) counts as a failure.

**Auto-update.** `apply`: install the newest non-blacklisted release newer than the running one after a check. `download`: download and verify, then wait for `POST /api/container/apply`. `off`: only manual checks.

# System password, request signatures and key enrollment (`auth` package)

One password, the **system password**, is the `pi` password on the host and in the container. It is also the updater page's login, which enrolls a browser key (a listed exception to the ground rule). The web app's admin password is separate and untouched by the updater.

* First start with no `auth.json`: generate a default password the way `scripts/set_pass` does today: 4 words of 3-7 letters, first letter of each capitalised, no separator (`xkcdpass -n 4 --min 3 --max 7 -d '' -C first`, about 48 bits). Embed a word list of at least 4000 such words as `os/updater/auth/words.txt` taken from a list whose licence allows it (record the source and licence in the file header), and pick with `crypto/rand`. Store its hash, set `default_in_use=true`, and apply it to the host and container. The display (step 09) shows it while `default_in_use`.[^display-common]
* Hash format: SHA-512 crypt (`$6$rounds=N$salt$hash`), so the same string works in the host's and the container's `/etc/shadow`. Implement it in Go in `auth/sha512crypt.go` from Ulrich Drepper's published specification ("Unix crypt using SHA-256 and SHA-512"), with every test vector from that document as unit tests. 16-character salt from `crypto/rand`; `rounds` tuned so one hash takes about 250 ms on a CM3+ (**verify** by timing; record N). Compare hashes in constant time. `default_in_use` is recomputed by checking the default password against the current hash whenever the hash changes.
* **Sync** (every 60 s, reads only unless something changed): read the host's `pi` hash from `/etc/shadow` and the container's from `<rootfs>/etc/shadow` of the running instance, directly from the host, with no exec. If one differs from the stored hash, it was changed with `passwd` on that side: store it (both files, atomically), apply it to the other side (`chpasswd -e` on the host with `pi:<hash>` on stdin; `usermod -p` in the container) and recompute `default_in_use`. If both differ from the stored hash, the container's wins and the event is logged. A hash that is not `$6$` (for example `yescrypt` if the container's PAM change was undone) is not adopted: log it, re-apply the stored hash to that side, and report it in `/api/status`.
* **Request signatures** follow [the ground rule's profile](../architecture/network-security.md#signature-profile), using `github.com/yaronf/httpsign`:
  * one `Verifier` per enrolled key, picked by `keyid` (unknown key: 401);
  * an algorithm allow-list of the key's own algorithm, and tag `amplipi`;
  * `created` no older than 5 min and no more than 30 s ahead;
  * a nonce validator backed by a bounded in-memory cache (10 000 entries, 5 min; full means 401);
  * `ValidateContentDigestHeader` with `sha-512` on every request, since `VerifyRequest` alone does not check the body.

  Key id `container` (the per-start ML-DSA-87 key) is accepted only from the running instance's IP and only for `POST /api/host/reboot`, `POST /api/host/poweroff` and `POST /api/container/restart`. Every response carries `Date`, from which clients correct their clock.
* **Enrollment** (maintainer decision: all three):
  * `amplipi-updater keys add <name> <alg> <pem file>`, `keys list` and `keys remove <id>` as subcommands, run over SSH on the host. They edit `clients.json` and signal the service to reload it.
  * Pairing: `POST /api/pair/start` (open, at most once a minute) shows a one-time 8-digit code on the display for 5 min. `POST /api/pair` (open, body `{"name", "alg", "public_key", "code"}`, 5 attempts per code) enrolls the key, and the display then shows its SHA-256 fingerprint (first 16 hex digits) for comparison. Until step 09 the `Display` seam is a no-op, so pairing returns 409 and SSH is the path.
  * Password (browser only, exception): `POST /login` (body `{"password", "name", "public_key"}`, `alg` fixed to `ecdsa-p384-sha384`) checks the password against the stored hash and enrolls the key with `via: password`.
  * Rate limit: 5 failed password or code attempts per minute per client IP, then 429.
* **Browser page.** `GET /` serves the page, which loads a vendored, pinned build of `@noble/curves` (P-384; record version and SHA-256 in `os/updater/web/VENDOR.md`; `crypto.subtle` is missing on plain HTTP). If its IndexedDB holds no key, the page generates one with `crypto.getRandomValues` and shows the login (password or pairing code). It then signs every API call with a small RFC 9421 signer for exactly the profile's components. **Verify** first whether an off-the-shelf JavaScript RFC 9421 library runs in a browser without a bundler, and prefer it. Either way, a Go test verifies the page's signatures through the same `Verifier`. Keys are per origin, so the IP address and `amplipi.local` each enroll once. No cookies, no sessions.
* `POST /api/password` (signed; body `{"current", "new"}`; minimum 8 characters; exception: passwords in clear) computes the new hash, stores it, applies it to both sides, and recomputes `default_in_use`. Changing it with `passwd` over SSH, which the sync picks up, is the path that follows the rule.
* No cookies, bearer tokens or API keys anywhere: there is nothing to steal from the wire except the two listed exceptions. CSRF does not apply, since a cross-site page cannot produce a signature.

# HTTP API (port 5001, all interfaces)

"Signed" means an RFC 9421 signature from an enrolled key (above). Every endpoint not marked "none" or "open" is signed. The assessment the ground rule asks for: everything here that changes state or shows settings has serious impact (updates, power, keys, passwords, the update source), so it is signed. Only health, the display owner and the enrollment entry points are open.

| Method and path | Auth | Purpose |
|---|---|---|
| `GET /healthcheck` | none | 200 when the host is healthy, else 503. JSON: `{"status": "ok"|"failing", "version", "slot", "checks": {"data": ..., "network": ..., "container": ...}}`. Critical: `data` (`/run/amplipi/boot-status` is `OK` and the data mount is writable per `access(2)`, no write) and `network` (`br0` has an IPv4 address). With no container daemon there is no manager to check. `container` is reported (state, version, last health) but **not** critical here; step 08 decides how it affects a trial boot. Must not write anything. |
| `GET /`, `GET /static/...` | none | The page and its vendored scripts (embedded with `embed`), no JavaScript framework: status, settings form, password change, check/apply/rollback buttons, SSH keys, enrolled keys. Holds no data until signed calls fetch it. |
| `POST /login` | open (password) | Browser key enrollment with the system password (exception, above). |
| `POST /api/pair/start`, `POST /api/pair` | open (code) | Pairing-code enrollment (above). |
| `GET /api/status` | signed | Versions (OS, container running/known-good/available/blacklisted), slot, last check, errors, settings. |
| `PUT /api/settings` | signed | Validate then save `auto_update`, `source`, `check_interval_hours`. |
| `POST /api/container/check` | signed | Check now. |
| `POST /api/container/apply` | signed | Body `{"version": "x.y.z"}` (optional: newest). |
| `POST /api/container/restart` | signed, or key `container` | Restart the container (stop, then the start function). |
| `POST /api/container/rollback` | signed | Body `{"restore_config": true|false}` (required: the page asks). Switch to the previous instance, restoring the config backup if asked, and blacklist the current version. |
| `GET /api/unverified`, `POST /api/unverified/apply` | signed | The manual fallback for downloads no trusted key verifies (above). |
| `POST /api/host/reboot`, `POST /api/host/poweroff` | signed, or key `container` | Stop the container (60 s, then force) and reboot or power off the host. |
| `POST /api/container/unblacklist` | signed | Body `{"version"}`. |
| `POST /api/password` | signed (exception: body holds passwords) | Body `{"current", "new"}`. |
| `GET /api/keys`, `POST /api/keys`, `DELETE /api/keys/<id>` | signed | List, add (body `{"name", "alg", "public_key"}`: public data only) or revoke enrolled keys. A client cannot revoke the key that signed the request unless another key remains. |
| `GET`/`PUT /api/ssh-keys` | signed | The host `pi` user's `authorized_keys`, persisted at `/data/host/ssh/pi_authorized_keys` (validate each line starts with a known key type). Container SSH keys are managed inside the container as usual. |
| `GET /api/display` | none | Read-only display owner for the container's display service (step 09 fills it in; until then always `{"owner": "container"}`). |

Seams for later steps: an `OSManager` interface (`Status()`, `Check()`, `Install(version)`, `Commit()`) with a no-op implementation now (step 08), and a `Display` interface (`Show(screen)`, `Release()`, `Acquire()`) with a no-op implementation (step 09).

# Web app side (Python, in this repo)

`amplipi/app.py` keeps `POST /api/reboot` and `POST /api/shutdown` at their paths, because Home Assistant and other clients use them. When `AMPLIPI_HOST_KEY` is set and `/etc/amplipi/host.json` names an `updater_url`, they save state and call the updater's `/api/host/reboot` or `/api/host/poweroff`. Otherwise they behave as today.

The call to the updater is signed with ML-DSA-87:

* the key is `cryptography`'s `MLDSA87PrivateKey.from_seed_bytes` on the seed (checked to work with the Go verifier on 2026-12-13);
* the signer is `http-message-signatures`' `HTTPMessageSigner` with `algorithms.ML_DSA_87`, key id `container`, tag `amplipi`, a fresh nonce, `body=` so it adds `Content-Digest`, and a `ContentDigest` subclass with `algorithm = "sha-512"`.

Add both libraries to the pinned requirements. They need Python 3.10+, and the container's Debian 12 has 3.11.

A new `POST /api/restart` restarts only the container through the updater's `/api/container/restart` (same signing). Without the updater it runs `sudo systemctl reboot` inside the container. The web app's settings gain a "Restart AmpliPi" button for it next to Reboot and Shutdown. These app endpoints keep the app's existing authentication, a listed exception to the ground rule until the app migrates.

Tests in `tests/test_rest.py` against a fake updater that verifies with the same library:

* a valid signature over method, target URI and a SHA-512 digest;
* fallback without the key;
* the seed never appears in a response or a log.

# Tests

* Unit (`go test ./...`, no network, no LXC):
  * Releases: release filtering and asset selection; signature and checksum failure paths (each deletes files and never reaches import: test through the `VerifiedFile` type); `min_os_version` filtering; endorsement chains (valid, broken link, unendorsed); unverified holding, wrong and right hash prefix, and that auto-update never applies it.
  * Image unpack: layers applied in order with whiteouts and opaque directories, a layer whose SHA-256 does not match its digest refused; `..`, absolute paths and symlink-escape entries refused; device nodes skipped; owners and xattrs kept.
  * LXC config: the generated config for both arches (golden files: idmap, veth with the stored MAC, mount entries, device allow lines from fake nodes, environment).
  * Storage, settings and password: atomic writes; settings validation; SHA-512 crypt test vectors; password sync cases (host changed, container changed, both changed, non-`$6$` hash), reading the container's shadow from the rootfs.
  * Failback and install: the state machine driven by a fake clock and a fake LXC runner (3 failures restart; 3 restarts in 15 min roll back and blacklist; known-good-only keeps retrying); the install flow with a fake LXC runner (order of commands, password copy, two versions kept).
  * Start function and environment: a fresh ML-DSA-87 key on every start, the seed only in the tmpfs config; the stored hash applied before the sync may read the instance (a rollback to an instance with an older hash does not change the stored hash); explicit `MOCK_CTRL`/`AMPLIPI_EXPECT_HW` for both host cases; rollback sets and later clears `AMPLIPI_RESTORE_BACKUP`.
  * Signatures: accepted for ML-DSA-87 and P-384 keys; rejected for an unknown key id, an algorithm other than the key's own (including `ed25519` and `hmac-sha256`), a missing or wrong tag, a `created` time out of the window, a replayed nonce, a full nonce cache, a body that does not match `Content-Digest`, a missing `Content-Digest`, and key `container` from another IP or on another endpoint.
  * Enrollment: password login (right and wrong password, rate limit); pairing code (expiry, 5 attempts, single use); the `keys` subcommands; no endpoint sets a cookie or returns a secret.
  * Fixtures: signatures made by the Python library (fixtures generated by a script in `os/updater/testdata/`) and by the page's JavaScript signer verify.
* Integration, `os/tests/updater-qemu` (x86_64): build an OS image with `--extra-keys` holding a throwaway key; serve an `index.json` with two container images signed by that key from a local HTTP server reachable from the guest; set `source` to it via the API. Pass when: first boot installs the newest image and `GET /healthcheck` on 5001 returns 200 with a running container; a third "broken" image (its web unit disabled) is applied, rolled back within 15 min, and blacklisted; the container's DHCP address is the same before and after. Also: a release whose `min_os_version` is above the test OS is skipped with `needs_os`; a release signed by a new key endorsed by the test key is accepted; one signed by an unendorsed key lands in `unverified` and installs only through `POST /api/unverified/apply` with the right hash prefix; `POST /api/reboot` on the container reboots the VM; a USB device node created on the host after start (`mknod` under `/dev/snd` in the test) is visible in the container; `ssh` to the host's port 22 reaches the container; an unsigned `POST /api/container/apply` gets 401.
* Hardware (in `os/HARDWARE_TEST.md`; state whether run): every stream and the preamp firmware flash work with the passed-through devices; a USB DAC plugged in after start appears in the container; **24 h flash-write test**: record `/sys/block/mmcblk0/stat` write counters over 24 h idle and over 24 h playing, and list (or fix) every writer found (`fatrace` or `inotifywait` on the data mount help) (review G7).
* `go vet`, `gofmt -l` clean.

# Deliverables

`os/updater/...` (packages `release`, `container`, `auth`, `api`, `state`, `cmd/amplipi-updater`; `web/` with the vendored scripts and `VENDOR.md`), `os/rootfs/etc/init.d/amplipi-updater`, `os/rootfs/etc/udev/rules.d/90-amplipi-container.rules`, `os/build` compiling and installing the binary, `os/tests/updater-qemu`, the `amplipi/app.py` and web app changes with their tests, `os/HARDWARE_TEST.md` additions. `CHANGELOG.md` (`Updates`: new host updater with automatic container updates, rollback with config restore and key rotation; `Web App`: Restart AmpliPi button, Reboot and Shutdown act on the host; `Security`: signed requests for the host API). OKF: a page `okf/operations/host-updater.md` (API, files, failback, settings, enrollment), the host OS page, the plan, and the ground rule's exceptions table updated.

# Acceptance criteria

- [ ] All unit tests pass; the QEMU integration test passes (or what blocked it is stated).
- [ ] An unsigned, wrongly signed or checksum-mismatched image is never imported (tests prove it).
- [ ] Auto-update settings `off`/`download`/`apply` behave as specified for the container.
- [ ] `/healthcheck` needs no login, writes nothing, answers within 5 s.
- [ ] The container keeps its MAC/IP, config and state volumes, and SSH host keys across updates.
- [ ] Automatic rollback restores the pre-upgrade config backup; manual rollback asks.
- [ ] Images needing a newer OS are never installed; key rotation through an endorsement works without an OS update; unverified downloads install only after the typed hash prefix.
- [ ] The web app's Reboot and Shutdown act on the host through the per-start ML-DSA-87 key; Restart AmpliPi restarts only the container.
- [ ] Every updater endpoint except health, the page, the display owner and enrollment rejects unsigned, replayed, tampered, out-of-window and non-CNSA-signed requests; no endpoint uses cookies or bearer tokens; the only secrets sent are the two listed exceptions.
- [ ] The binary is static (`file` says statically linked) and its module list is in the PR.
- [ ] On hardware, the app never silently runs mock: `AMPLIPI_EXPECT_HW` is set and `/healthcheck` fails when the preamp bus is mocked.
- [ ] One system password: changing it through the API, or with `passwd` on the host or in the container, changes it on both sides within 60 s and survives reboots and container updates (unit tests with fakes; QEMU test changes it in the container and logs in to the host on port 2222 with it).

# Out of scope

OS slot updates and trial commit (08), display (09), Wi-Fi, USB storage sharing into the container (record as a follow-up if not trivially solved by a host mount plus an `lxc.mount.entry` with `rslave` propagation). Migrating the app's own endpoints to signatures (a follow-up listed in the ground rule).

[^display-common]: amplipi/display/common.py (DefaultPass)
[^set-pass]: scripts/set_pass
[^lxc-conf]: lxc.container.conf(5)
[^decision]: Maintainer decisions on LXC and request signing
