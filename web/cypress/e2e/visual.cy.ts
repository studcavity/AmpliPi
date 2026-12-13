// Visual regression: compare full viewport screenshots against cypress/snapshots.
// Intentional UI change? Re-record with `pnpm run cy:update` and commit the new images.
const viewports = { desktop: [1280, 800], mobile: [390, 844] } as const;

describe("visual regression", () => {
    for (const [vp, [w, h]] of Object.entries(viewports)) {
        context(vp, () => {
            beforeEach(() => cy.viewport(w, h));

            for (const [name, path] of [
                ["home", "/home"],
                ["player", "/player"],
                ["settings-zones", "/settings/zones"],
                ["settings-groups", "/settings/groups"],
            ]) {
                it(name, () => {
                    cy.visitApp(path);
                    cy.get("#root").should("not.be.empty");
                    cy.snap(`${name}-${vp}`);
                });
            }

            it("presets modal", () => {
                cy.visitApp("/home");
                cy.contains("button, div", /^Presets$/).click();
                cy.contains("Party Mode").should("be.visible");
                cy.snap(`presets-modal-${vp}`);
            });
        });
    }
});
