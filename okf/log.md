# Bundle history

## 2026-12-12

* **Creation**: Initial bundle written by an AI agent from the repository at commit b2609cd7 (source URLs pinned to it), upstream GitHub issues/PRs/releases (fetched via the public API; the most-discussed ~300 items and 44 releases) and selected forum threads. All concepts are unverified; `operations/known-issues-and-field-lore.md` is marked `draft`.
* **Update**: `operations/web-app.md` now names `main.tsx`/`App.tsx`; the web app is TypeScript and CI runs `npm run typecheck` (tsgo, the native TypeScript compiler; `web/tsconfig.json`, API types in `web/src/types.ts`).
* **Update**: `operations/web-app.md` notes the self-hosted Cypress visual/integration tests (`web/cypress`, `.github/workflows/cypress.yml`).
* **Update**: `operations/web-app.md` notes the Cypress job against the mock-controller backend.
* **Update**: `operations/development-and-testing.md` notes the per-PR CHANGELOG rule and the split of `CHANGELOG.md` at the fork's branch commit.
