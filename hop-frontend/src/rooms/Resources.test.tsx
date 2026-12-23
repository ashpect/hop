// The pop-up on Resources (design: CustomAdd): /resources?add=custom opens a
// real dialog, a pointer (custom resources contract 7.7): it says what to tell
// Claude Code, and starts no run and sends nothing. And what Resources says
// when the owner has nothing in it yet. And, in the Hop app, Add resource's two
// ways, copy or link, and a linked folder's row (linked folders contract 4).
import { afterEach, describe, expect, it, vi } from "vitest";
import { makeWorld } from "../api/fixtures";
import type { LocalStatus, Resource } from "../api/types";
import type { Mode } from "../lib/mode";
import { addFolder } from "../lib/queries";
import { renderPage } from "../lib/testPage";
import { setUpSentence } from "../lib/words";
import { AddWays, Resources } from "./Resources";

afterEach(() => vi.unstubAllGlobals());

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

// the Hop app's shell, answering the folder panel with path (null: cancelled)
const shell = (path: string | null) => {
  const postMessage = vi.fn(async (_: unknown) => ({ path }));
  vi.stubGlobal("webkit", { messageHandlers: { hopAsk: { postMessage } } });
  return postMessage;
};
const addButton = (html: string) => html.match(/<button type="button" class="btn btn-main [^>]*>/)![0];

describe("Add resource in the Hop app", () => {
  it("opens a card over the page, closed at first", () => {
    shell(null);
    const { html, words } = page("/resources", { kind: "fixtures" }, resources, local);
    expect(addButton(html)).toContain('aria-haspopup="dialog"');
    expect(words).toContain("Add resource Add a custom resource");
    expect(html).not.toMatch(/ways-pop|Copy it into|Link a folder/); // nothing of it on the page until the button is pressed
  });
  it("is unchanged outside the Hop app: it opens the hop folder", () => {
    const { html } = page("/resources", { kind: "fixtures" }, resources, local);
    expect(addButton(html)).toBe('<button type="button" class="btn btn-main " style="padding:0 20px 0 16px;gap:8px">');
  });
  const ways = (o: { err?: string; busy?: boolean } = {}) =>
    renderPage(<AddWays hop="hop-shared" busy={!!o.busy} err={o.err ?? ""} choose={() => {}} onClose={() => {}} />, { kind: "client", status: local });
  it("has two ways, each a real button, with their words", () => {
    const { html, words } = ways();
    expect(words).toBe("Add a resource. Copy it into hop-shared hop clones the folder. Read, ask and write Link a folder where it is It stays where it is. Read and ask. Never write Close");
    expect(html.match(/<button type="button" class="way">/g)).toHaveLength(2);
    expect(html).toMatch(/^<dialog class="pop ways-pop" aria-labelledby="ways-h"><h2 id="ways-h">Add a resource.<\/h2><div role="group" aria-labelledby="ways-h" class="ways">/);
    expect(html).toContain('<button type="button" class="btn-quiet big">Close</button>');
    expect(html).not.toContain("say-red");
    expect(ways({ busy: true }).html.match(/<button type="button" class="way" disabled="">/g)).toHaveLength(2);
  });
  it("says the door's refusal under the two ways, in red", () => {
    const { html } = ways({ err: "That folder is linked already." });
    expect(html).toMatch(/<\/div><div class="say-red" role="alert">That folder is linked already.<\/div><div class="step-acts">/);
  });
  it("names the hop folder by its own name", () => {
    const words = renderPage(<AddWays hop="shared-with-hop" busy={false} err="" choose={() => {}} onClose={() => {}} />, { kind: "fixtures" }).words;
    expect(words).toContain("Copy it into shared-with-hop hop clones the folder.");
  });

  // the real door calls, with fetch answering as the door does
  const door = (status: number, body: string) => {
    const calls: { url: string; body: unknown }[] = [];
    vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
      calls.push({ url, body: JSON.parse(init.body as string) });
      return new Response(body, { status });
    });
    return calls;
  };
  it("Copy: the folder panel, then the door's copy, and the toast's words", async () => {
    const ask = shell("/Users/maya/code/project-atlas");
    const calls = door(200, '{"status":"copied","name":"project-atlas"}');
    expect(await addFolder("copy", "hop-shared")).toBe("Copied project-atlas into hop-shared.");
    expect(ask).toHaveBeenCalledWith({ ask: "folder" });
    expect(calls).toEqual([{ url: "/local/v1/copy", body: { folder: "/Users/maya/code/project-atlas" } }]);
  });
  it("Link: the folder panel, then the door's link, and the toast's words", async () => {
    shell("/Users/maya/code/project-atlas");
    const calls = door(200, '{"status":"linked","name":"project-atlas"}');
    expect(await addFolder("link", "hop-shared")).toBe("Linked project-atlas.");
    expect(calls).toEqual([{ url: "/local/v1/links", body: { folder: "/Users/maya/code/project-atlas" } }]);
  });
  it("calls nothing when the panel is cancelled, and throws the door's sentence when it refuses", async () => {
    shell(null);
    const calls = door(200, "{}");
    expect(await addFolder("link", "hop-shared")).toBe("");
    expect(calls).toEqual([]);
    shell("/Users/maya/Desktop");
    door(400, "That folder holds your hop folder. Link a folder beside it.");
    await expect(addFolder("link", "hop-shared")).rejects.toThrow("That folder holds your hop folder. Link a folder beside it.");
  });
});

describe("a linked folder's row", () => {
  const site = resources.find((r) => r.id === "res-atlas-site")!;
  const drafts = resources.find((r) => r.id === "res-drafts")!;
  const two = [site, drafts];
  it("has the pill Linked after its name, and where it is on this Mac", () => {
    const { words, html } = page("/resources", { kind: "fixtures" }, two, local);
    expect(words).toContain("project-atlas-site Linked in ~/code ");
    expect(html).toContain('<span class="pill down tag">Linked</span>');
  });
  it("keeps the rows of the hop folder as they are", () => {
    const { words } = page("/resources", { kind: "fixtures" }, two, local);
    expect(words).toContain("design-drafts Folder · 128 files Read");
    expect(words.match(/Linked/g)).toHaveLength(1);
  });
  it("on the website and on another Mac: the pill, and no place", () => {
    const web = page("/resources", { kind: "standalone" }, two).words;
    expect(web).toContain("project-atlas-site Linked Folder · 64 files Read");
    expect(web).not.toMatch(/in ~|Shared from/);
    const other = { ...local, device: { id: "dev-home", ident: "hop@maya-home-server", name: "Home server" }, links: [] };
    const there = page("/resources", { kind: "fixtures" }, two, other);
    expect(there.words).toContain("project-atlas-site Linked Folder · 64 files Read"); // its about line, as no place is known
    expect(there.words + there.html).not.toMatch(/in ~|Shared from|\/code/);
  });
});
