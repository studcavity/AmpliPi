// End to end: the built web app served by the real AmpliPi backend running with a mock controller
// (MOCK_CTRL, no hardware). Nothing is stubbed; state is seeded and verified through the real API.
import type { Status } from "../../src/types";

const status = () => cy.request<Status>("/api").its("body");

describe("web app against the mock-controller backend", () => {
    beforeEach(() => {
        cy.viewport(1280, 800);
        cy.request("POST", "/api/factory_reset");
        // give source 0 an input (stream 996 is the "Input 1" RCA stream of the default config)
        cy.request("PATCH", "/api/sources/0", { input: "stream=996" });
    });

    it("renders the backend's state", () => {
        cy.visit("/");
        cy.contains("Input 1");
        cy.contains(/^Presets$/);
    });

    it("removing a source updates the backend", () => {
        cy.visit("/");
        cy.get(".card").first().find("button").first().click({ force: true });
        status().its("sources.0.input").should("be.oneOf", ["", "None", "none"]);
        cy.contains("Input 1").should("not.exist");
    });

    it("loading a preset updates the backend", () => {
        cy.visit("/");
        cy.contains(/^Presets$/).click();
        cy.contains("Mute All").click();
        status().its("zones").should("satisfy", (zones: Status["zones"]) => zones.every((z) => z.mute));
    });

    it("lists the backend's zones in settings", () => {
        // the backend serves only "/" (no SPA fallback), so navigate in the app
        cy.visit("/");
        cy.get("nav, .MuiBottomNavigation-root").find("button").last().click();
        cy.contains(/zones/i).click();
        status().its("zones").then((zones) => {
            cy.contains(zones[0].name);
        });
    });
});
