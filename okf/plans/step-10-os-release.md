---
type: Playbook
title: "Step 10: OS image release and end-to-end CI"
description: Specification for publishing signed OS images on os/* tags and a CI job that boots the x86_64 image in QEMU to test A/B commit and rollback.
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

# Read first

* `.github/workflows/release.yml` (draft-then-publish, attestations, immutable-release warning) and `.github/workflows/cmake.yml` (how `fw/*` tags drive a version).[^release-yml][^cmake-yml]
* `os/build`, `os/tests/*`, step 04's signing commands.

# Workflows

1. **`.github/workflows/os.yml`**:
   * Triggers: `push` of tags `os/*`; `pull_request` on `os/**`, `.github/workflows/os.yml`; `workflow_dispatch` with `dry_run` (default true).
   * Job `build` (matrix `x86_64` on `ubuntu-latest`, `arm64` on `ubuntu-24.04-arm`): `os/build --arch <arch> --version <tag without os/>` (on PRs `0.0.0-pr<number>`), `os/tests/check-image`, upload `amplipi-os-*` artifacts.
   * Job `qemu` (x86_64 only; needs `build`): install `qemu-system-x86`, `ovmf`; enable KVM on the runner if available (GitHub's Linux runners expose `/dev/kvm` to the runner user after a udev rule: **verify** and fall back to TCG with longer timeouts). Run `os/tests/qemu-boot`, `os/tests/test-partition.sh`, `os/tests/updater-qemu`, `os/tests/ab-qemu`. These need container images: build the amd64 image with `container.yml` (step 04) in the same run and sign the test index with a throwaway key generated in the job (never the release key). Upload the serial console logs as artifacts on failure.
   * Job `publish` (tags only; needs `build` and `qemu`; `contents: write`, `id-token: write`, `attestations: write`): download artifacts; write `SHA256SUMS`; sign with `RELEASE_SIGNING_KEY` (fail if missing) and verify against `os/keys`; attest; `gh release create "$TAG" --draft --verify-tag --title "AmpliPi OS <version>" --notes "<generated>" --latest=false <assets>`, then `gh release edit "$TAG" --draft=false --latest=false`, and the same immutable-release check as `release.yml`.
2. **`release.yml`**: add a guard so app releases ignore `os/*` tags when computing versions (**verify** how `scripts/release.py` lists tags; add a test in `tests/test_release.py` that `os/1.0.0` and `fw/*` tags do not affect the app version).

Assets per OS release: `amplipi-os-<v>-arm64.img.zst`, `amplipi-os-<v>-x86_64.img.zst` (flashable, partitions 1-2), `amplipi-os-<v>-<arch>-slot.tar` (for updates), `SHA256SUMS`, `SHA256SUMS.sig`. The arm64 slot archive name must match what step 08's updater looks for: **verify** both sides use the same names and the same `x86_64` vs `amd64` spelling (the container uses Go's `amd64`, the OS uses `x86_64`; keep that split and document it).

# Docs

* `docs/os_imaging.md` (new): download, verify (OpenSSL commands from step 04), flash (`scripts/image_pi` for the CM3+; `dd`/balenaEtcher for x86_64; QEMU command line for trying it), first boot, where the updater page is, default password on the display. A section **"Coming from upstream AmpliPi or Raspberry Pi OS"**: flashing is the only supported path onto this fork; there is no in-place upgrade; do not use the old updater (port 5001) to install a release of this fork, the result is undefined; save the config with Settings → Config → Download Config, flash, then restore it with Upload Config.
* `NEW_RELEASE.md`: how to cut an OS release (tag `os/<semver>` on `main`, push the tag), and that app releases need nothing new.
* `okf/operations/updates-and-releases.md`: the two release streams and their assets; the plan's step table fully ticked, and the plan's status changed from `draft` to describing what exists (or the page set to `status: deprecated` with `superseded_by` pointing at the host OS and updater pages if nothing remains to plan).

# Tests

`actionlint` on the workflows if available; `tests/test_release.py` passes. The workflows run only in CI: after merge, the maintainer runs `os.yml` with `workflow_dispatch` `dry_run: true`, then pushes the first `os/0.1.0` tag. Report what ran.

# Acceptance criteria

- [ ] PRs touching `os/` run image checks and all QEMU tests on x86_64.
- [ ] An `os/*` tag publishes both images and slot archives with a verified signature, not marked latest.
- [ ] App release versioning is unaffected by `os/*` tags (test).
- [ ] User docs explain download, verification, flashing and first boot.

# Out of scope

Automatic OS tagging from conventional commits (can follow later, like the app's), arm64 boot tests in CI (needs hardware).

[^release-yml]: .github/workflows/release.yml
[^cmake-yml]: .github/workflows/cmake.yml
