// The pop-up on Resources (design: CustomAdd): /resources?add=custom opens a
// real dialog, a pointer (custom resources contract 7.7): it says what to tell
// Claude Code, and starts no run and sends nothing. And what Resources says
// when the owner has nothing in it yet.
import { describe, expect, it } from "vitest";
import { makeWorld } from "../api/fixtures";
import type { LocalStatus, Resource } from "../api/types";
import type { Mode } from "../lib/mode";
import { renderPage } from "../lib/testPage";
import { setUpSentence } from "../lib/words";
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
  const dialog = (html: string) => html.match(/<dialog[\s\S]*?<\/dialog>/)![0];
  it("opens from its address, with its words, the sentence to say, Copy, and nothing to send", () => {
    const pop = dialog(page("/resources?add=custom", { kind: "fixtures" }, resources, local).html);
    expect(pop).toContain('class="pop" aria-labelledby="pop-h"');
    expect(pop.replace(/<[^>]+>/g, " ").replace(/\s+/g, " ").trim()).toBe(
      "Add a custom resource. A resource can be anything, go wild. Claude Code sets it up, and you approve it. " +
      "What do you want to share? Calendar Reminders Cab status " +
      "Say this in Claude Code “Set up a custom resource in hop: My calendar, so people can find a free slot.” " +
      "When it is ready, it waits in Requests for you to approve. Copy Close How it works");
    expect(pop).toMatch(/<button type="button" class="btn btn-main [^"]*">Copy<\/button>/);
    expect(pop).not.toMatch(/Coming later|Not in this version|disabled/);
    expect(pop).toContain('<textarea id="pop-what" class="input" rows="2" placeholder="My calendar, so people can find a free slot"></textarea>');
    expect(pop).not.toMatch(/<form|name=/);
    expect(pop).toContain('href="/learn/custom"');
  });
  it("copies the owner's words, trimmed, with one full stop, or the first idea's", () => {
    const idea = "My calendar, so people can find a free slot";
    expect(setUpSentence("", idea)).toBe("Set up a custom resource in hop: My calendar, so people can find a free slot.");
    expect(setUpSentence("  My calendar, so people can find a free slot.  ", idea)).toBe("Set up a custom resource in hop: My calendar, so people can find a free slot.");
    expect(setUpSentence("my notes", idea)).toBe("Set up a custom resource in hop: my notes.");
  });
  it("says when Claude Code is not connected on this Mac, and only then", () => {
    const off = { ...local, agents: local.agents.map((a) => ({ ...a, connected: false })) };
    const line = "Claude Code is not connected to hop on this Mac. Connect it first, on this Mac’s page in Devices.";
    expect(dialog(page("/resources?add=custom", { kind: "fixtures" }, resources, off).html)).toContain(line);
    expect(dialog(page("/resources?add=custom", { kind: "fixtures" }, resources, local).html)).not.toContain(line);
    expect(dialog(page("/resources?add=custom", { kind: "standalone" }).html)).not.toContain(line);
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
