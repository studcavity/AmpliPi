---
type: Playbook
title: "Step 12: user-controlled rollback in the host admin page"
description: Specification for rolling back the AmpliPi container and the host OS by hand from the updater's page, reusing the trial-boot machinery for the OS, with the checks that keep an older OS able to run the container.
tags: [plan, updater, rollback, a-b]
status: draft
sources:
  - id: review
    resource: review-2026-12-13.md
    title: Review of the OS and container plan (decisions B3, B7, G3)
generated: { by: "claude-code/claude-opus-5-5", at: "2026-12-13T00:00:00Z" }
---

Automatic rollback (steps 07 and 08) covers failures the updater can see. This step lets the user roll back when they decide something is wrong: the container to its previous version, and the OS to the version in the other slot (maintainer decision with B7 in [the review](review-2026-12-13.md)).[^review] Part of [the OS and container plan](../operations/os-and-container-plan.md).

# Context

* Depends on: steps 07, 08, 10. Branch slug: `12-rollback-ui`. Commit type: `feat:`.
* Testable: x86_64 in QEMU; the Pi `tryboot` path needs a CM3+.
* Container rollback already exists in step 07's API (`POST /api/container/rollback` with `restore_config`); this step adds the page and the OS side.

# Design

**Page.** A Rollback section on the host page shows, for the container, the running version, the previous one kept stopped, known-good and blacklisted versions; for the OS, each slot's version (`slots` in state, step 08), which slot is booted and committed, and the last failed trial. Buttons: "Roll back AmpliPi to <previous>" (asks whether to restore the configuration from before the upgrade, G3), "Roll back the OS to <other slot's version>", and "Unblacklist" per version. Each asks for confirmation and states what is lost.

**OS rollback is a trial of the other slot.** `POST /api/os/rollback` (signed): refuse if a trial is in progress, if the other slot's version is unknown or blacklisted, or if its boot files or squashfs fail a check against the manifest recorded when it was installed (step 08 records it; for the slot from the flashed image, check `slot_a/` against the image's `MANIFEST.sha256` if present, otherwise refuse with a clear message). Then it runs step 08's trial path without writing a slot: `os_trial` state, `tryboot`/`BootNext`, the same commit rules. A healthy rollback commits; a failed one returns to the current OS.

**An older OS must still run the container.** Plain LXC keeps no state of its own (the updater regenerates the configuration at each start), so nothing needs restoring across an OS rollback (review B3 no longer applies). Two checks remain, both made before the trial:

* *Container compatibility:* if the running container's `min_os_version` is newer than the target slot's OS, the rollback also switches to the previous container, if it is compatible and not blacklisted. Otherwise it is refused with the versions named, and the page says which container will run after the rollback.
* *State compatibility:* state and settings files only ever gain keys, and the meaning of a key never changes, so an older updater can read newer files (unknown keys are kept). Each OS release file gains `STATE_SCHEMA=<n>`, raised only if that rule ever has to be broken. The rollback is refused when `state.json`'s schema is newer than the target slot's (read from its squashfs).

**API.** `POST /api/os/rollback` (signed, step 07's profile), plus the page. The container calls are step 07's.

# Tests

* Go unit: refusal cases (trial in progress, unknown or blacklisted version, manifest mismatch, no container compatible with the target OS, a state schema newer than the target's updater reads); the trial path reused without a slot write; the container chosen for the target OS.
* QEMU (x86_64, extends `os/tests/ab-qemu`): v1 then v2 committed; roll back the OS to v1 from the API: trial into v1 commits, the container runs, its config and volumes are intact; with a container whose `min_os_version` is v2, the rollback switches to the previous container or is refused; roll back the container with and without config restore.
* Hardware (in `os/HARDWARE_TEST.md`; state whether run): OS rollback on a CM3+.

# Deliverables

Page section, `POST /api/os/rollback`, `STATE_SCHEMA` in `os/build`'s release file, tests above. `CHANGELOG.md` (`Updates`: roll back AmpliPi or the OS from the host page). OKF: host updater page, the plan's step table fully ticked, and the plan's status changed from `draft` to describing what exists (or `status: deprecated` with `superseded_by` pointing at the host OS and updater pages if nothing remains to plan).

# Acceptance criteria

- [ ] The user can roll back the container (choosing whether to restore config) and the OS from the host page.
- [ ] An OS rollback is a trial: a broken target slot cannot replace a working OS.
- [ ] An OS rollback never leaves a container the target OS cannot run, and keeps the container's config and persistent directories.

# Out of scope

Rolling back further than the two kept container versions or the two OS slots; downloading an old OS release to roll back to (apply it as an update instead, which version checks refuse today: record as a follow-up if wanted).

[^review]: Review of the OS and container plan (decisions B3, B7, G3)
