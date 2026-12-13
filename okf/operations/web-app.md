---
type: Architecture
title: Web app (React) and mobile apps
description: Structure and conventions of the React single-page app served by the unit, its polling model, build/versioning constraints, and relation to the iOS/Android apps and legacy pages.
tags: [web, frontend, ui]
sources:
  - id: web-readme
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/web/readme.md
    title: web/readme.md
  - id: package
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/web/package.json
    title: web/package.json
  - id: changelog
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/CHANGELOG.md
    title: CHANGELOG.md
  - id: new-release
    resource: https://github.com/micro-nova/AmpliPi/blob/b2609cd7c5125b4714960400a702f226e3f41857/NEW_RELEASE.md
    title: NEW_RELEASE.md
  - id: forum-271
    resource: https://amplipi.discourse.group/t/271
    title: "Forum: Feedback on new UI in 0.3.0"
generated: { by: "claude-code/claude-sonnet-5-5", at: "2026-12-12T00:00:00Z" }
---

The UI is a Vite-built **React** app (MUI components, zustand stores, SCSS) under [`web/src/`](../../web/src/). It is "WebApp version 2": 0.3.0 replaced the earlier UI wholesale with this rewrite, and a user feedback thread on it exists.[^changelog][^forum-271]

# Structure

* `main.tsx` wraps everything in a **Poller** that fetches `GET /api` on an interval and shows a loading page when the backend is unreachable; `App.tsx` holds `useStatusStore` (latest status) and a persistent store remembering the selected player. Pages: Home, Player, Settings (sub-sections: About, Config, Groups, Presets, Sessions, Streams, Zones) and Browse for browsable streams. Player-per-source mirrors the 4-source model ([domain](../domain/sources-zones-groups-presets.md)).[^web-readme]
* Because there is no push channel, latency and "volume slider fights" come from polling vs. user input; several releases added volume-slider safeguards and mobile layout changes (0.4.6; PRs #1011 "One-handed mobile control", #1062 "Volume Delta Expansion").
* Settings hosts system config, stream and preset management, About (versions, serials, firmware), and links to the updater (renamed Admin Panel in 0.4.5).

# Constraints

* The built bundle is **not in git**; it is produced on release commits with the backend version baked in (`VITE_BACKEND_VERSION`), enabling the stale-frontend warning ([alerts](alerts-and-error-surfacing.md), [releases](updates-and-releases.md)).[^new-release]
* The updater UI is separate plain HTML/JS in [`amplipi/updater/static`](../../amplipi/updater/static/) so it keeps working when the main app is broken.
* iOS/Android apps are distributed separately (store links are on the manual's Links page); "support for mobile app only functionality" was added to the web app in 0.3.4. Docs describing the UI: [`docs/manual/WEB_APP.md`](../../docs/manual/WEB_APP.md).
* The `web/` code style is Prettier `--no-semi` ([`package.json`](../../web/package.json) `pretty` script); ESLint runs in CI.[^package]
* The web app uses pnpm (pinned by `packageManager` in `web/package.json`; lockfile `web/pnpm-lock.yaml`; dependency build scripts are allowlisted in `web/pnpm-workspace.yaml`). The [`eslint.yml`](../../.github/workflows/eslint.yml) PR workflow also runs `pnpm audit --prod --audit-level high`; one react-router ReDoS advisory is ignored there because the fix is the v7 major upgrade.
* Cypress regression tests (`pnpm run cy:run`, [`web/cypress`](../../web/cypress/)) run in CI ([`cypress.yml`](../../.github/workflows/cypress.yml)) against the built app with the API stubbed from a fixture: integration specs assert rendered data and outgoing API requests, visual specs compare screenshots with committed baselines. The visual and integration specs run as two parallel matrix jobs (`--spec cypress/e2e/<name>.cy.ts`). A further CI job runs `web/cypress/backend` against the real backend with a mock controller (`MOCK_CTRL`). No Cypress Cloud or hardware is involved.[^web-readme]

[^changelog]: CHANGELOG.md
[^forum-271]: Forum: Feedback on new UI in 0.3.0
[^web-readme]: web/readme.md
[^new-release]: NEW_RELEASE.md
[^package]: web/package.json
