// The pop-up on Resources (design: CustomAdd): /resources?add=custom opens a
// real dialog. Custom resources come later, so nothing in it can be sent.
import { describe, expect, it } from "vitest";
import { makeWorld } from "../api/fixtures";
import { renderPage } from "../lib/testPage";
import { Resources } from "./Resources";

const { resources } = await makeWorld().api.resources();
const page = (at: string) => renderPage(<Resources />, { kind: "fixtures" }, [[["resources"], { resources }], [["devices"], { devices: [] }]], at);

describe("Add a custom resource", () => {
  it("is a second button next to Add resource", () => {
    expect(page("/resources").words).toContain("Add resource Add a custom resource");
    expect(page("/resources").html).not.toContain("<dialog");
  });
  it("opens from its address, with its words, Coming later and nothing to send", () => {
    const { html } = page("/resources?add=custom");
    const pop = html.match(/<dialog[\s\S]*?<\/dialog>/)![0];
    expect(pop).toContain('class="pop" aria-labelledby="pop-h"');
    expect(pop.replace(/<[^>]+>/g, " ").replace(/\s+/g, " ").trim()).toBe(
      "Add a custom resource. A resource can be anything, go wild. Claude Code sets it up, and you approve it. " +
      "Not in this version yet. Files and folders work today. Coming later Cancel How it works");
    expect(pop).toMatch(/<button type="button" class="btn btn-main [^"]*" disabled="">Coming later<\/button>/);
    expect(pop).not.toContain("<textarea");
    expect(pop).toContain('href="/learn/custom"');
  });
});
