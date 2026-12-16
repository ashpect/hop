// The pop-up on Resources (design: CustomAdd): /resources?add=custom opens a
// real dialog. Custom resources come later, so nothing in it can be sent.
// And what Resources says when the owner has nothing in it yet.
import { describe, expect, it } from "vitest";
import { makeWorld } from "../api/fixtures";
import type { LocalStatus, Resource } from "../api/types";
import type { Mode } from "../lib/mode";
import { renderPage } from "../lib/testPage";
import { Resources } from "./Resources";

const { resources } = await makeWorld().api.resources();
const local = await makeWorld().api.localStatus();
const page = (at: string, mode: Mode = { kind: "fixtures" }, list: Resource[] = resources, l?: LocalStatus) =>
  renderPage(<Resources />, mode, [[["resources"], { resources: list }], [["devices"], { devices: [] }], ...(l ? [[["local"], l] as [unknown[], unknown]] : [])], at);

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
      "What do you want to share? Calendar Reminders Cab status " +
      "Not in this version yet. Files and folders work today. Coming later Cancel How it works");
    expect(pop).toMatch(/<button type="button" class="btn btn-main [^"]*" disabled="">Coming later<\/button>/);
    expect(pop).toContain('<textarea id="pop-what" class="input" rows="2" placeholder="My calendar, so people can find a free slot"></textarea>');
    expect(pop).not.toMatch(/<form|name=/);
    expect(pop).toContain('href="/learn/custom"');
  });
});

describe("Resources with nothing in it", () => {
  it("says where to put a file, by the folder's name, with a way to open it", () => {
    expect(page("/resources", { kind: "fixtures" }, [], local).words).toContain(
      "Nothing here yet. Put a file or a folder in hop-shared, and it shows here. Open hop-shared");
  });
  it("on its own: the hop folder on your Mac, and nothing to open", () => {
    const { words } = page("/resources", { kind: "standalone" }, []);
    expect(words).toContain("Nothing here yet. Put a file or a folder in the hop folder on your Mac, and it shows here.");
    expect(words).not.toContain("Open ");
  });
  it("keeps the other empty lines", () => {
    const off = resources.map((r) => ({ ...r, actions: r.actions.map((a) => ({ ...a, on: false })) }));
    expect(page("/resources", { kind: "fixtures" }, off, local).words).toContain("Nothing is shared yet.");
  });
});
