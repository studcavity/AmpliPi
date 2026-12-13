---
type: Playbook
title: Updates and releases (end-user updater and maintainer release process)
description: How a release is cut, tested and tagged, how shipped units discover and install it, and the upgrade pitfalls and in-flight redesign (A/B image updates) that code alone does not explain.
tags: [release, updater, versioning, process]
sources:
  - id: new-release
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/NEW_RELEASE.md
    title: NEW_RELEASE.md
  - id: gh-559
    resource: https://github.com/micro-nova/AmpliPi/pull/559
    title: "PR #559: Switch to trunk based development & explicit semantic versioning"
  - id: updater
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/amplipi/updater/asgi.py
    title: amplipi/updater/asgi.py
  - id: releases
    resource: https://github.com/micro-nova/AmpliPi/releases
    title: AmpliPi GitHub releases
  - id: gh-1106
    resource: https://github.com/micro-nova/AmpliPi/pull/1106
    title: "PR #1106 (open): Raspbian trixie / A:B tryboot updates"
  - id: forum-301
    resource: https://amplipi.discourse.group/t/301
    title: "Forum: CM4/CM5 and 64-bit plans"
  - id: forum-324
    resource: https://amplipi.discourse.group/t/324
    title: "Forum: Upgrading to 0.4 went horribly"
  - id: forum-287
    resource: https://amplipi.discourse.group/t/287
    title: "Forum: Problems with upgrades to 0.3.x"
  - id: changelog
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/CHANGELOG.md
    title: CHANGELOG.md
  - id: bootstrap
    resource: https://github.com/micro-nova/AmpliPi/blob/main/scripts/bootstrap_pi
    title: scripts/bootstrap_pi
  - id: configure
    resource: https://github.com/micro-nova/AmpliPi/blob/main/scripts/configure.py
    title: scripts/configure.py
generated: { by: "claude-code/claude-sonnet-5-5", at: "2026-12-12T00:00:00Z" }
---

# Trigger

You are shipping a new version, or helping a user whose update failed.

# Model

* **Trunk-based development.** One trunk (`main`); version branches are never merged back. This was adopted in PR #559 (Dec 2023, after oddities stamping 0.3.0-rc0) specifically so *compiled JavaScript is never merged into `main`*.[^gh-559]
* **Semantic versioning with pre-releases**: `0.4.12-beta.0` precedes `0.4.12`; `alpha.N` used for 0.3.x. Betas are GitHub pre-releases used to get field feedback (e.g. 0.4.11-beta.0 existed mainly to test the LMS→Lyrion bump).[^releases]
* **Built web app only exists on release commits.** At release time a *detached HEAD* commit force-adds `web/dist` built with `VITE_BACKEND_VERSION` set to the version, and that commit is what gets tagged. Source branches never contain `dist`.[^new-release]
* **Binaries and preamp firmware are built, never committed.** The release commit also force-adds `bin/<arch>/` (built by [`bin/Dockerfile`](../../bin/Dockerfile) on Debian 12; sources pinned by commit) and `fw/bin/preamp_<fw tag>.bin` (built by [`fw/preamp/build.bash`](../../fw/preamp/build.bash), named after the latest `fw/*` git tag; reproducible with the sha256-pinned Arm 13.2.rel1 toolchain from a clean, full-history checkout, because the version embeds `git describe` of the build dir). The same files are attached to the GitHub release as assets (`amplipi-bins-<arch>.tar.gz`, the firmware, `SHA256SUMS`) with build-provenance attestations (`gh attestation verify`); the release is created as a draft and published after the upload so it is immutable when the repo's "Immutable releases" setting is on (a setting, not something the workflow can enable; it warns if it is off). `bins.yml` builds `x64` and `arm64` on PRs that touch `bin/` and on every release (CI never builds 32-bit `arm`; `bin/build.bash arm` likely works but the user is responsible for generating those binaries) and `cmake.yml` builds the firmware. Dev checkouts need `bin/build.bash <arch>`; `scripts/deploy` runs it for `arm64` (and `fw/preamp/build.bash` with `--fw`). `x64` and `arm64` (the target: 64-bit Pi OS) get the full set (a user-built `arm`, armv7, would too), and `configure.py` installs from the one matching the machine; `bin/arm/rtl8761b_*` are vendor blobs still in git-lfs. This replaced git-lfs binaries of unknown provenance.
* **Signed container images (step 04).** Each release also carries `amplipi-<version>-amd64.oci.tar` and `-arm64.oci.tar` (OCI image archives) (production images from [`container/build`](../../container/build), built natively by [`container.yml`](../../.github/workflows/container.yml) from the release tarball; arm64 on `ubuntu-24.04-arm`), `amplipi-<version>-container.json` (`version`, `min_os_version`, `base_image` (the base image digest), read from the image config labels in the archives; the two images must agree) and a `SHA256SUMS` over every asset with `SHA256SUMS.sig`, an ML-DSA-87 signature made by the `publish` job (the only job in the protected environment `release-signing`, secret `RELEASE_SIGNING_KEY` = base64 32-byte seed). The job signs and verifies against [`os/keys`](../../os/keys/README.md) before it pushes the tag or creates the release, and fails if the secret is empty or the keys directory is empty. [`os/updater`](../../os/updater) is the Go module (`go 1.27`, standard library only) with `sig` (Verify, Sign, LoadTrustedKeys, PublicKeyPEM, EndorseKey, VerifyEndorsement) and `cmd/amplipi-sign` (`keygen`, `sign`, `verify`, `endorse`; the seed comes from a file or stdin, never an argument); [`go.yml`](../../.github/workflows/go.yml) tests it on PRs, including an OpenSSL 3.5 interop test. Operators check a release with `openssl pkeyutl -verify -pubin -inkey os/keys/release-mldsa87-<keyid>.pem -rawin -in SHA256SUMS -sigfile SHA256SUMS.sig`. **Key rotation:** the new key is endorsed by the old one (`amplipi-sign endorse`; signed message `amplipi-key-endorsement-v1\n` + raw new key, so it cannot pass as a release signature), files in `os/keys/endorsements/` are attached to every release, and both keys overlap for at least 12 months of releases (details in `os/keys/README.md`). PRs touching the app, `container/`, `web/` or `bin/` build, smoke-test and start (`tests/test_container_image.py`) the amd64 image (arm64 only in releases, where the start test must run, not skip). No key is committed yet: the maintainer must create it and the environment before the first release that includes this step.

# Maintainer steps

Releases are automated (this repo, after the upstream manual process in `NEW_RELEASE.md`). Every push to `main` runs [`release.yml`](../../.github/workflows/release.yml):

1. [`scripts/release.py`](../../scripts/release.py) reads the **conventional commits** since the newest stable tag. Breaking change → major, `feat` → minor, `fix`/`perf`/`refactor` → patch; `docs`/`test`/`ci`/`chore`/`style` alone do not release; `wip` is not a valid type, and architectural changes (package manager switch, major runtime or dependency upgrade) use `feat`. The rules and tests live in the script and `tests/test_release.py`.
2. It fills the version into `CHANGELOG.md` (merging everything above the newest version heading, including the "Future Release" entries) and `pyproject.toml`, builds the web app into a detached release commit with `VITE_BACKEND_VERSION` set, tags it and packages the tarball.
3. The changelog commit is pushed straight to `main`, the tag is pushed and a full (not pre-) release is created with the changelog section as notes.

CI also keeps older configs loading (`tests/test_config_migration.py`, fixtures in `tests/configs`, upgraded by [`migrations.py`](../architecture/state-and-api.md)), the API spec current (`scripts/check_api_spec`) and the web app working in Chrome, Firefox and WebKit ([Cypress](web-app.md)). What it cannot replace is the hardware checklist (browsers on devices, Android/iOS apps, touchscreen, expanders, the end-of-line tester, audio): run it on a real unit **after** the release and fix forward. Production still has to be told so backstock units are updated.[^new-release]

# How a unit updates

* Cron checks the GitHub "latest release" daily (jittered) and stores the tag; the main app reports update availability (badge on Settings/menu bar, 0.3.6).
* The user opens the **updater** (separate service, port 5001, see [runtime architecture](../architecture/runtime-architecture.md)), which downloads the release tarball (or accepts an uploaded one), extracts it to the home directory and then imports and runs the **new release's own** `configure.py` (so the installer logic always matches the incoming version), streaming progress over SSE; everything but the updater is reconfigured and restarted, and the updater is restarted last via `/update/restart`.[^updater]
* The updater's non-update settings also exist in the main app, with the same bodies, behind the app's own login (step 03; the updater copies stay until step 10 deletes the updater): `GET`/`POST /api/settings/persist_logs`, `POST /api/admin/password`, `POST /api/support`, plus `GET`/`POST /api/settings/support_endpoint`. The web app's Settings > Admin page edits them. A support tunnel can only be requested once an `https://` `support_api_endpoint` is saved (`~/.config/amplipi/settings.json`; `POST /api/support` returns 409 while it is empty); the endpoint reaches the tunnel tool as the `SUPPORT_TUNNEL_API` environment variable, which `micro-nova/support_tunnel`'s `device/cli.py` reads before its `/etc/support_tunnel/config.ini` `[device] api` key and its built-in default (checked 2026-12-13). `/api/info` has an optional `updater_url` (from `/etc/amplipi/host.json`) which the Settings "Update" item prefers over the legacy `:5001/update` page. Turning on LMS mode returns 409 when the `lyrionmusicserver` unit is not installed.
* Logs are persisted automatically during and shortly after an update (0.4.6) so failed upgrades can be diagnosed despite RAM-only logs ([logging](logging-and-storage.md)).

# Pitfalls seen in the field

* Forum threads document upgrades from 0.2.x/0.3.x that errored or left the unit without audio ("Problems with upgrades to 0.3.x", "Upgrading to 0.4 went horribly"); some users say they held back from later minors because of such reports. Ask for the persisted logs first.[^forum-287][^forum-324]
* Since 0.3.2 the installer **overwrites the Pi's `config.txt`** with its own version (release notes carried a special note for a year).[^changelog] On Bookworm images the boot partition is mounted at `/boot/firmware`, so `configure.py` now writes `/boot/firmware/config.txt`.[^configure]
* After an update, browsers/apps may run a *stale* web build against a new backend; caching rules were changed in 0.4.11 and a version-mismatch warning added in 0.4.12 ([alerts](alerts-and-error-surfacing.md)).
* 0.4.10 changed the apt source from `raspbian.raspberrypi.org` to `archive.raspberrypi.org` (the release note gives no reason); older base images may still reference the old host. `configure.py` used to comment out the dead Buster `raspbian.raspberrypi.org` source and pass `--allow-releaseinfo-change` to `apt-get update`; both were removed with the move to Bookworm.[^configure]

# Base OS

This checkout targets **64-bit Raspberry Pi OS Bookworm** (Python 3.11; 32-bit is supported opportunistically and is not what the author tests against), no longer Buster (Python 3.7). Differences that matter for the install scripts:[^bootstrap][^configure]

* [`scripts/bootstrap_pi`](../../scripts/bootstrap_pi) downloads the 2024-11-19 Bookworm arm64 image, which ships as `.img.xz` (Buster's was `.zip`).
* Bookworm images have **no default `pi` user**, so `bootstrap_pi` writes `userconf.txt` into the boot partition to create `pi` (password `raspberry`, the old Buster default). Its `dialout` edit of `/etc/group` still works: the group lists `pi` before the user exists.
* The boot partition mounts at `/boot/firmware` (`config.txt`, `cmdline.txt`; also [`first_boot_partitioning`](../../scripts/first_boot_partitioning)).
* Bookworm's polkit reads JavaScript rules, so the udisks permission for removable-drive mounting is [`config/10-udisks.rules`](../../config/10-udisks.rules) in `/etc/polkit-1/rules.d/`, replacing the `.pkla` file.
* The desktop audio server is PipeWire rather than PulseAudio; `configure.py` masks `pipewire`, `pipewire-pulse` and `wireplumber` user units (AmpliPi uses ALSA directly, see [audio signal path](../architecture/audio-signal-path.md)). Inference: the original mask existed because Pulse muted some inputs; whether PipeWire does the same was not observed.
* The **updater was not adapted** in this change and has not been run against Bookworm; neither has `configure.py` on a real Bookworm unit.

# In flight upstream (not in this checkout)

PR #1106 (open July 2026) reworks the system for **64-bit Raspberry Pi OS trixie with A/B `tryboot` slots** and full-image updates, documented upstream in `docs/a_b_update_design.md`; the PR text does not mention AirPlay. Separately, maintainers said in 2024 that a 64-bit release was the prerequisite for multiple AirPlay 2 streams, so this is the likely route, but no source says this PR delivers it.[^gh-1106][^forum-301] Treat everything above as describing the current tarball-based flow. This fork has its own agreed plan (not yet implemented) for an Alpine host with A/B slots, a Go out-of-band updater replacing the tarball updater, and AmpliPi as an LXC container: see [the OS and container plan](os-and-container-plan.md).

[^gh-559]: PR #559: Switch to trunk based development & explicit semantic versioning
[^releases]: AmpliPi GitHub releases
[^new-release]: NEW_RELEASE.md
[^updater]: amplipi/updater/asgi.py
[^forum-287]: Forum: Problems with upgrades to 0.3.x
[^forum-324]: Forum: Upgrading to 0.4 went horribly
[^changelog]: CHANGELOG.md
[^gh-1106]: PR #1106 (open): Raspbian trixie / A:B tryboot updates
[^forum-301]: Forum: CM4/CM5 and 64-bit plans
[^bootstrap]: scripts/bootstrap_pi
[^configure]: scripts/configure.py
