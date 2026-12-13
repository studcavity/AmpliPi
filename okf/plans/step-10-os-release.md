---
type: Playbook
title: "Step 10: OS image release, end-to-end CI and removal of the old install path"
description: Specification for publishing signed OS images on os/* tags, a CI job that boots the x86_64 image in QEMU to test A/B commit and rollback, and deleting the Raspberry Pi OS install path and the old updater with the first OS release.
tags: [plan, release, ci, os]
status: draft
sources:
  - id: release-yml
    resource: https://github.com/studcavity/AmpliPi/blob/main/.github/workflows/release.yml
    title: .github/workflows/release.yml
  - id: cmake-yml
    resource: https://github.com/studcavity/AmpliPi/blob/main/.github/workflows/cmake.yml
    title: .github/workflows/cmake.yml
generated: { by: "claude-code/claude-opus-5-5", at: "2026-12-13T00:00:00Z" }
---

OS images get their own release stream, separate from app releases: pushing a tag `os/<semver>` builds both architectures, signs them with the same ML-DSA-87 key as [step 04](step-04-container-release.md), and publishes a GitHub release that never becomes "latest". A PR workflow runs the QEMU tests from steps 05-08 so the boot, partitioning, updater and A/B paths stay working. Part of [the OS and container plan](../operations/os-and-container-plan.md).

# Context

* Depends on: steps 04-09. Branch slug: `10-os-release`. Commit type: `ci:` (plus `feat:` if `os/build` changes).
* **Touches `.github/`**: held for the maintainer's confirmation. Pushing an `os/*` tag is the maintainer's action, never the executor's.
* Also deletes the Raspberry Pi OS install path and the old updater (moved here from step 03, [plan review](review-2026-12-13.md) G14), in its own `feat:` commit, so the release that removes them is the one that first ships OS images.

# Read first

* `.github/workflows/release.yml` (draft-then-publish, attestations, immutable-release warning) and `.github/workflows/cmake.yml` (how `fw/*` tags drive a version).[^release-yml][^cmake-yml]
* `os/build`, `os/tests/*`, step 04's signing commands.

# Workflows

1. **`.github/workflows/os.yml`**:
   * Triggers: `push` of tags `os/*`; `pull_request` on `os/**`, `.github/workflows/os.yml`; `workflow_dispatch` with `dry_run` (default true).
   * Job `build` (matrix `x86_64` on `ubuntu-latest`, `arm64` on `ubuntu-24.04-arm`; installs LXC and sets up the subordinate ID range the way `container.yml` does, since `os/build` builds inside an LXC container): `os/build --arch <arch> --version <tag without os/>` (on PRs `0.0.0-pr<number>`), `os/tests/check-image`, upload `amplipi-os-*` artifacts.
   * Job `qemu` (x86_64 only; needs `build`): install `qemu-system-x86`, `ovmf`; enable KVM on the runner if available (GitHub's x86_64 Linux runners expose `/dev/kvm` after a udev rule giving it mode 0666, documented in GitHub's changelog of 2024-04-02; fall back to TCG with longer timeouts if it is missing). Run `os/tests/qemu-boot`, `os/tests/test-partition.sh`, `os/tests/updater-qemu`, `os/tests/ab-qemu`. These need container images: build the amd64 image with `container.yml` (step 04) in the same run and sign the test index with a throwaway key generated in the job (never the release key). Upload the serial console logs as artifacts on failure.
   * Job `publish` (tags only; needs `build` and `qemu`; `contents: write`, `id-token: write`, `attestations: write`): `environment: release-signing`; download artifacts; copy any endorsed key files (step 04) into the assets; write `SHA256SUMS`; sign with `RELEASE_SIGNING_KEY` (fail if missing) and verify against `os/keys`; attest; `gh release create "$TAG" --draft --verify-tag --title "AmpliPi OS <version>" --notes "<generated>" --latest=false <assets>`, then `gh release edit "$TAG" --draft=false --latest=false`, and the same immutable-release check as `release.yml`.
2. **App versioning**: `scripts/release.py`'s `parse_version` already ignores `os/*` and `fw/*` tags (checked 2026-12-13: it returns `None` for `os/1.0.0`); no guard is needed. Add a test in `tests/test_release.py` that pins this.
3. **Signing environment**: add an `os/*` tag deployment policy to the `release-signing` environment (maintainer command in the PR description, as in step 04).

Assets per OS release: `amplipi-os-<v>-arm64.img.zst`, `amplipi-os-<v>-x86_64.img.zst` (flashable, partitions 1-2), `amplipi-os-<v>-<arch>-slot.tar` (for updates), `SHA256SUMS`, `SHA256SUMS.sig`. The arm64 slot archive name must match what step 08's updater looks for: **verify** both sides use the same names and the same `x86_64` vs `amd64` spelling (the container uses Go's `amd64`, the OS uses `x86_64`; keep that split and document it).

# Deleting the old install path

1. **Delete the Raspberry Pi OS install path and the old updater** (maintainer decision: delete outright, here rather than in step 03 so that no release is ever without a supported install path; the only supported way onto this fork is flashing the OS image). Delete each file below after `rg -n <name>` shows no remaining user outside the deleted set; anything step 03's inventory assigns elsewhere moves to its new owner first (for example `config/asound.conf` stays, read by `container/setup`).

   | Delete | Why it goes |
   |---|---|
   | `scripts/configure.py`, `tests/test_configure.py`, `scripts/install_python_deps.bash` | Raspberry Pi OS installer and its helper; replaced by `container/setup` |
   | `scripts/deploy` | Pushes a tree to a Raspberry Pi OS unit over SSH and runs `configure.py` |
   | `scripts/bootstrap_pi` | Builds a Raspberry Pi OS unit from the upstream image |
   | `scripts/first_boot_partitioning` | Raspberry Pi OS partitioning; replaced by step 06 |
   | `scripts/cleanup`, `scripts/show-delivery-message` | Pre-ship cleanup of a Raspberry Pi OS unit (`systemctl --user`, `~/amplipi-dev`); a freshly flashed image has nothing to clean. If manufacturing still wants the e-ink delivery message, record it as a follow-up for step 09, do not port it here |
   | `scripts/run_debug_updater`, `amplipi/updater/` | The old updater, whose settings step 03 moved into the app |

   Keep `scripts/image_pi` and `scripts/mount_pi.bash`: they flash and mount a CM3+ over the service port and are how the new OS image is written (steps 05 and 10). Keep `scripts/set_pass` only if step 03's inventory gives it a user; otherwise delete it too. **Verify** the classification of every other file in `scripts/` and `config/` against the inventory and list any change in the PR.
2. Remove the old-updater fallbacks step 03 kept: the web app's link to port 5001 when no `updater_url` is known, the `/update` proxy in `web/vite.config.ts`, the old updater's routes and service, and the `host.json`-less display path's mention of Raspberry Pi OS (step 09; the development fallback stays).
3. Fix every reference: `scripts/test` and `.github/workflows/python-app.yml` (drop `tests/test_configure.py`; the `.github/` change holds the PR for review), `pyproject.toml` (`exclude` list and the dead `amplipi_install_deps` entry point, which names a module that does not exist), the `cmake.yml` comment naming `configure.py`, `docs/DEVELOPING.md` (the `deploy`, `bootstrap-pi` and `configure.py` instructions: replace with "run locally with `scripts/run_debug_webserver`" and "on a unit, build and install a debug container image (step 07's updater page) or SSH into the container on port 22 and edit `/home/pi/amplipi` there"), `okf/operations/development-and-testing.md` and `okf/operations/updates-and-releases.md` (Raspberry Pi OS sections become history pointing at the plan). In `NEW_RELEASE.md` and the `CHANGELOG.md` entry, state in bold that units on Raspberry Pi OS must not update through the old updater to this release and must be flashed instead (`docs/os_imaging.md`).

# Docs

* `docs/os_imaging.md` (new): download, verify (OpenSSL commands from step 04), flash (`scripts/image_pi` for the CM3+; `dd`/balenaEtcher for x86_64; QEMU command line for trying it), first boot, where the updater page is, default password on the display. A section **"Coming from upstream AmpliPi or Raspberry Pi OS"**: flashing is the only supported path onto this fork; there is no in-place upgrade; do not use the old updater (port 5001) to install a release of this fork, the result is undefined; save the config with Settings → Config → Download Config, flash, then restore it with Upload Config. A section **"Addresses after flashing"**: the host keeps the unit's previous address (same MAC), AmpliPi itself gets a new one; use `amplipi.local`, or the `amplipi` DHCP name (for example `amplipi.lan`), or a static IP (step 11). A section **"Recovery"**: reflashing is the only recovery (forgotten system password, `H1`-`H3` disk errors, factory reset); download the config first if the web app still runs.
* `NEW_RELEASE.md`: how to cut an OS release (tag `os/<semver>` on `main`, push the tag), and that app releases need nothing new.
* `okf/operations/updates-and-releases.md`: the two release streams and their assets; the plan's step table ticked through step 10 (steps 11 and 12 follow).

# Tests

`actionlint` on the workflows if available; `tests/test_release.py` passes. The workflows run only in CI: after merge, the maintainer runs `os.yml` with `workflow_dispatch` `dry_run: true`, then pushes the first `os/0.1.0` tag. Report what ran.

# Acceptance criteria

- [ ] PRs touching `os/` run image checks and all QEMU tests on x86_64.
- [ ] An `os/*` tag publishes both images and slot archives with a verified signature, not marked latest.
- [ ] App release versioning is unaffected by `os/*` tags (test).
- [ ] User docs explain download, verification, flashing, first boot, addresses after flashing and recovery by reflashing.
- [ ] No file references port 5001 or `amplipi.updater` except CHANGELOG history and the OKF's history pages.
- [ ] `scripts/configure.py`, `scripts/deploy`, `scripts/bootstrap_pi`, `scripts/first_boot_partitioning` and the rest of the deletion table are gone, and `rg -n 'configure\.py|bootstrap_pi|scripts/deploy|first_boot_partitioning'` finds them only in `CHANGELOG.md` history, the OKF's history and plan pages.
- [ ] `NEW_RELEASE.md` and the changelog entry warn in bold that Raspberry Pi OS units must be flashed, not updated.

# Out of scope

Automatic OS tagging from conventional commits (can follow later, like the app's), arm64 boot tests in CI (needs hardware).

[^release-yml]: .github/workflows/release.yml
[^cmake-yml]: .github/workflows/cmake.yml
