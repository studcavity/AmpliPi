import { defineConfig } from "cypress";
import { addMatchImageSnapshotPlugin } from "@simonsmith/cypress-image-snapshot/plugin";

// Baselines live in cypress/snapshots and are committed: this is the whole
// "visual regression service", there is no Cypress Cloud or third party.
export default defineConfig({
    e2e: {
        baseUrl: "http://127.0.0.1:4173",
        video: false,
        screenshotOnRunFailure: false,
        setupNodeEvents(on, config) {
            addMatchImageSnapshotPlugin(on);
            return config;
        },
    },
});
