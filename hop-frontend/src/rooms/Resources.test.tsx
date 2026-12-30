// The two buttons of Resources, Add resources and Add a file or folder. And what
// Resources says when the owner has nothing in it yet. And, in the Hop app, the
// two ways of Add a file or folder, copy or link, and a linked folder's row
// (linked folders contract 4).
import { afterEach, describe, expect, it, vi } from "vitest";
import { makeWorld } from "../api/fixtures";
import type { LocalStatus, Resource } from "../api/types";
import type { Mode } from "../lib/mode";
import { addFolder } from "../lib/queries";
import { renderPage } from "../lib/testPage";
import css from "../ui/hop.css?raw";
import { AddWays, Resources } from "./Resources";

// A page rendered to markup does not follow a redirect: write it out instead.
vi.mock("react-router-dom", async (orig) => ({ ...(await orig<typeof import("react-router-dom")>()), Navigate: ({ to }: { to: string }) => `to ${to}` }));

afterEach(() => vi.unstubAllGlobals());

const { resources } = await makeWorld().api.resources();
const local = await makeWorld().api.localStatus();
const page = (at: string, mode: Mode = { kind: "fixtures" }, list: Resource[] = resources, l?: LocalStatus) =>
  renderPage(<Resources />, mode, [[["resources"], { resources: list }], [["devices"], { devices: [] }], ...(l ? [[["local"], l] as [unknown[], unknown]] : [])], at);

describe("the two ways to add", () => {
  it("Add resources is the main one, a screen of its own, then Add a file or folder", () => {
    const { words, html } = page("/resources");
    expect(words).toContain("Add resources Add a file or folder");
    expect(html).toContain('<a class="btn btn-main plus-btn" href="/resources/add"');
    expect(html).not.toContain("<dialog");
  });
  it("the address of the old pop-up leads to Add resources", () => {
    expect(page("/resources?add=custom").words).toBe("to /resources/add");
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
const addButton = (html: string) => html.match(/<button type="button" class="btn btn-second [^>]*>/)![0];

describe("Add a file or folder in the Hop app", () => {
  it("opens a card over the page, closed at first", () => {
    shell(null);
    const { html } = page("/resources", { kind: "fixtures" }, resources, local);
    expect(addButton(html)).toContain('aria-haspopup="dialog"');
    expect(html).not.toMatch(/ways-pop|Copy it into|Link a folder/); // nothing of it on the page until the button is pressed
  });
  it("is unchanged outside the Hop app: it opens the hop folder", () => {
    const { html } = page("/resources", { kind: "fixtures" }, resources, local);
    expect(addButton(html)).toBe('<button type="button" class="btn btn-second ">');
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

it("a long name ends in an ellipsis, after the grey text gave way, and is whole in its title", () => {
  expect(css).toMatch(/\.row-name \{ flex: 0 1 auto; min-width: 0; display: block;.* overflow: hidden; text-overflow: ellipsis;/);
  expect(css).toMatch(/\.row-meta \{ flex: 1 1 0; min-width: 0;/); // it takes what the name leaves
  expect(page("/resources").html).toContain('class="row-name" title="Calendar"');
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
  it("has the whole of a line that the narrow column cuts, on hover", () => {
    const about = "Folder · 128 files · may hold secrets";
    expect(page("/resources", { kind: "fixtures" }, [{ ...drafts, about }], local).html).toContain(`<span class="row-meta" title="${about}">${about}</span>`);
  });
  it("warns of secrets before its place, since the column cuts the end", () => {
    const { words, html } = page("/resources", { kind: "fixtures" }, [{ ...site, about: site.about + " · may hold secrets" }], local);
    expect(words).toContain("project-atlas-site Linked may hold secrets · in ~/code ");
    expect(html).toContain('title="Shared from ~/code/project-atlas-site · Folder · 64 files · may hold secrets"');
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
