# AmpliPi WebApp Version 2

## Architecture
index.html is the entry point. It first checks if the nullish operator works then loads /src/main.tsx.

main.tsx handles page routing, MUI themeing, and wraps the whole app in the "Poller" component which launches an interval that polls status from amplipi and displays the LoadingPage while state is still null or when we are unable to poll state from amplipi.

App.tsx holds onto state via useStatusStore, which contains the status dict from amplipi, and usePersistentStore, which keeps track of which player is selected so that the app will resume to the previously selected player on page reload. App.tsx also displays the selected page along with the MenuBar for changing the selected page.

In the current version, the MenuBar can naviate to three pages: Home, Player, Settings.

The Player page is only accessable when a player is selected on the home page.



## Regression tests (Cypress)

`pnpm run cy:run` builds the app and runs the Cypress specs in `cypress/e2e` against it. Everything is local: the API is stubbed from `cypress/fixtures/status.json`, so no AmpliPi, backend or external service is needed.

* `integration.cy.ts` checks what the app renders and which API requests it sends.
* `cypress/backend/backend.cy.ts` runs against the real backend with a mock controller (no stubbing): start it with `MOCK_CTRL=True MOCK_STREAMS=True WEB_PORT=5000 python -m uvicorn --port 5000 amplipi.asgi:application`, build the app with `VITE_BACKEND_VERSION` set to its version, then `pnpm run cy:backend`.
* `visual.cy.ts` compares screenshots (desktop and mobile) against the baselines committed in `cypress/snapshots`.

After an intentional UI change run `pnpm run cy:update` and commit the new images. When a CI run fails, the `cypress-diffs` artifact holds the expected | diff | actual images. Baselines depend on font rasterization, so record them on the same OS as CI (Ubuntu 26.04) when possible.
