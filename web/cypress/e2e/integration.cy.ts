// Integration: the real built web app against a stubbed AmpliPi API. Asserts on what the app asks the API to do.
describe("home", () => {
    beforeEach(() => cy.viewport(1280, 800));

    it("shows a card for each active source and offers to add another", () => {
        cy.visitApp("/home");
        cy.contains("Living Room Airplay");
        cy.contains("Test Track");
        cy.contains("Other Track");
        cy.contains(/^\+$/);
    });

    it("removes a source from its card", () => {
        cy.visitApp("/home");
        cy.intercept("PATCH", "/api/sources/0", { body: {} }).as("removeSource");
        cy.get(".card").first().find("button").first().click({ force: true });
        cy.wait("@removeSource").its("request.body").should("deep.equal", { input: "None" });
    });

    it("loads a preset", () => {
        cy.visitApp("/home");
        cy.intercept("POST", "/api/presets/10000/load", { body: {} }).as("loadPreset");
        cy.contains(/^Presets$/).click();
        cy.contains("Party Mode").click();
        cy.wait("@loadPreset");
    });
});

describe("api failures", () => {
    it("shows the disconnected state when the API is down", () => {
        cy.intercept({ method: "GET", pathname: "/api" }, { statusCode: 500, body: {} });
        cy.visit("/home");
        cy.get(".loading-container").should("be.visible");
        cy.contains("Living Room Airplay").should("not.exist");
    });
});

describe("navigation", () => {
    beforeEach(() => cy.viewport(1280, 800));
    for (const [path, text] of [
        ["/settings/zones", "Living Room"],
        ["/settings/groups", "Downstairs"],
    ]) {
        it(`${path} lists the API's data`, () => {
            cy.visitApp(path);
            cy.contains(text);
        });
    }
});
