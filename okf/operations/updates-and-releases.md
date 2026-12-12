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
generated: { by: "claude-code/claude-sonnet-5-5", at: "2026-12-12T00:00:00Z" }
---

# Trigger

You are shipping a new version, or helping a user whose update failed.

# Model

* **Trunk-based development.** One trunk (`main`); version branches are never merged back. This was adopted in PR #559 (Dec 2023, after oddities stamping 0.3.0-rc0) specifically so *compiled JavaScript is never merged into `main`*.[^gh-559]
* **Semantic versioning with pre-releases**: `0.4.12-beta.0` precedes `0.4.12`; `alpha.N` used for 0.3.x. Betas are GitHub pre-releases used to get field feedback (e.g. 0.4.11-beta.0 existed mainly to test the LMS→Lyrion bump).[^releases]
* **Built web app only exists on release commits.** At release time a *detached HEAD* commit force-adds `web/dist` built with `VITE_BACKEND_VERSION` set to the version, and that commit is what gets tagged. Source branches never contain `dist`.[^new-release]

# Maintainer steps (summary; the checklist file is authoritative)

1. Merge feature/fix PRs to `main`; run `scripts/create_spec` to refresh the OpenAPI doc.
2. PR a version bump (CHANGELOG + `poetry version`).
3. Detached HEAD → build web app → commit `dist` → signed tag → push tag → GitHub release.
4. Use the in-product updater on a real unit to install it and **test again**; fix forward with new PRs.
5. Tell Production so backstock units are updated before shipping. Release testing covers browsers, Android/iOS apps, touchscreen display, expanders and the end-of-line tester.[^new-release]

# How a unit updates

* Cron checks the GitHub "latest release" daily (jittered) and stores the tag; the main app reports update availability (badge on Settings/menu bar, 0.3.6).
* The user opens the **updater** (separate service, port 5001, see [runtime architecture](../architecture/runtime-architecture.md)), which downloads the release tarball (or accepts an uploaded one), extracts it to the home directory and then imports and runs the **new release's own** `configure.py` (so the installer logic always matches the incoming version), streaming progress over SSE; everything but the updater is reconfigured and restarted, and the updater is restarted last via `/update/restart`.[^updater]
* Logs are persisted automatically during and shortly after an update (0.4.6) so failed upgrades can be diagnosed despite RAM-only logs ([logging](logging-and-storage.md)).

# Pitfalls seen in the field

* Forum threads document upgrades from 0.2.x/0.3.x that errored or left the unit without audio ("Problems with upgrades to 0.3.x", "Upgrading to 0.4 went horribly"); some users say they held back from later minors because of such reports. Ask for the persisted logs first.[^forum-287][^forum-324]
* Since 0.3.2 the installer **overwrites `/boot/config.txt`** with its own version (release notes carried a special note for a year).[^changelog]
* After an update, browsers/apps may run a *stale* web build against a new backend; caching rules were changed in 0.4.11 and a version-mismatch warning added in 0.4.12 ([alerts](alerts-and-error-surfacing.md)).
* 0.4.10 changed the apt source from `raspbian.raspberrypi.org` to `archive.raspberrypi.org` (the release note gives no reason); older base images may still reference the old host.

# In flight upstream (not in this checkout)

PR #1106 (open July 2026) reworks the system for **64-bit Raspberry Pi OS trixie with A/B `tryboot` slots** and full-image updates, documented upstream in `docs/a_b_update_design.md`; the PR text does not mention AirPlay. Separately, maintainers said in 2024 that a 64-bit release was the prerequisite for multiple AirPlay 2 streams, so this is the likely route, but no source says this PR delivers it.[^gh-1106][^forum-301] Treat everything above as describing the current tarball-based flow.

[^gh-559]: PR #559: Switch to trunk based development & explicit semantic versioning
[^releases]: AmpliPi GitHub releases
[^new-release]: NEW_RELEASE.md
[^updater]: amplipi/updater/asgi.py
[^forum-287]: Forum: Problems with upgrades to 0.3.x
[^forum-324]: Forum: Upgrading to 0.4 went horribly
[^changelog]: CHANGELOG.md
[^gh-1106]: PR #1106 (open): Raspbian trixie / A:B tryboot updates
[^forum-301]: Forum: CM4/CM5 and 64-bit plans
