import { addMatchImageSnapshotCommand } from "@simonsmith/cypress-image-snapshot/command";
import type { Status } from "../../src/types";

addMatchImageSnapshotCommand({
    // fonts rasterize slightly differently between machines: tolerate a little noise
    failureThreshold: 0.01,
    failureThresholdType: "percent",
    customDiffConfig: { threshold: 0.1 },
    capture: "viewport",
});

declare global {
  // eslint-disable-next-line @typescript-eslint/no-namespace
  namespace Cypress {
    interface Chainable {
      /** Stub the AmpliPi API with the status fixture (optionally modified) and open a page */
      visitApp(path?: string, tweak?: (s: Status) => void): Chainable<void>
      /** Freeze animations, wait for fonts and compare against the committed baseline */
      snap(name: string): Chainable<void>
    }
  }
}

Cypress.Commands.add("visitApp", (path = "/", tweak) => {
    cy.fixture("status.json").then((status: Status) => {
        tweak?.(status);
        // every API request is answered from the fixture: no backend or hardware needed.
        // Mutations answer with the status like the real API does; specs alias them to assert on the request.
        cy.intercept("/api/**", { body: status }).as("apiAny");
        cy.intercept({ method: "GET", pathname: "/api" }, { body: status }).as("status");
        // relative dates ("2 months ago") must not drift between runs; only Date is faked so timers still tick
        cy.clock(Date.UTC(2024, 0, 1), ["Date"]);
        cy.visit(path);
        cy.wait("@status");
    });
});

Cypress.Commands.add("snap", (name) => {
    cy.document().then((doc) => {
        const style = doc.createElement("style");
        style.textContent = "*,*::before,*::after{animation:none!important;transition:none!important;caret-color:transparent!important}";
        doc.head.appendChild(style);
    });
    cy.document().its("fonts.status").should("eq", "loaded");
    cy.matchImageSnapshot(name);
});
