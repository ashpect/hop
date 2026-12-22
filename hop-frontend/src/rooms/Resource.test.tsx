// A linked folder's page (linked folders contract 4, screen 3): the pill, where
// it is, Read and Ask with their own lines, a Write row with no switch, and
// Unlink, only on the Mac that holds it. The pages of ordinary files and
// folders keep their lines. A page rendered to markup has no clicks, so
// Unlink keeps its onClick by its words, and the test calls it.
import type { ReactElement, ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { api } from "../api";
import { makeWorld } from "../api/fixtures";
import type { LocalStatus, Resource } from "../api/types";
import type { Mode } from "../lib/mode";
import { renderPage } from "../lib/testPage";
import { ResourcePage } from "./Resource";

const pressed = vi.hoisted(() => ({ on: new Map<string, () => unknown>(), went: [] as string[], said: [] as string[] }));
vi.mock("../ui/parts", async (orig) => {
  const parts = await orig<typeof import("../ui/parts")>();
  const keep = <P extends { children?: ReactNode; onClick?: (e: never) => unknown }>(Button: (p: P) => ReactElement) => (p: P) => {
    pressed.on.set(String(p.children), () => p.onClick?.(undefined as never));
    return Button(p);
  };
  return { ...parts, SecondButton: keep(parts.SecondButton) };
});
vi.mock("react-router-dom", async (orig) => ({ ...(await orig<typeof import("react-router-dom")>()), useNavigate: () => (to: string) => pressed.went.push(to) }));
vi.mock("../components/Toast", () => ({ toast: (msg: string) => pressed.said.push(msg) }));

afterEach(() => {
  pressed.on.clear();
  pressed.went.length = 0;
  pressed.said.length = 0;
  vi.restoreAllMocks();
});

const world = makeWorld().api;
const { resources } = await world.resources();
const { devices } = await world.devices();
const local = await world.localStatus();
const site = resources.find((r) => r.id === "res-atlas-site")!;
const drafts = resources.find((r) => r.id === "res-drafts")!;

const page = (r: Resource, mode: Mode = { kind: "fixtures" }, l: LocalStatus | null = local) =>
  renderPage(<ResourcePage />, mode, [[["resources"], { resources: [r] }], [["devices"], { devices }],
    [["grants", { resource: r.id }], { grants: [] }], [["activity", { resource: r.id, state: "allowed,denied,lapsed,ran,failed", limit: 5 }], { items: [] }],
    ...(l ? [[["local"], l] as [unknown[], unknown]] : [])], `/resources/${r.id}`, "/resources/:id");

describe("a linked folder's page", () => {
  it("on the Mac that holds it: the pill, where it is, Read and Ask, Write with no switch, and Unlink", () => {
    const { words, html } = page(site);
    expect(words).toContain(
      "project-atlas-site Linked folder Folder · 64 files Shared from ~/code/project-atlas-site. MacBook · online " +
      "What others may do Read on A connection’s agent gets a copy of the folder’s contents. " +
      "Ask on Your agent answers another agent’s question. No file is sent, only the answer. " +
      "Write Not for a linked folder. To allow write, copy it into hop-shared. " +
      "A folder is one thing. Whatever is inside comes with it. Its path stays on this device. " +
      "Unlink hop stops sharing it and its grants end. Shared with");
    expect(html.match(/role="switch"/g)).toHaveLength(2);
    expect(html).toContain('<span class="pill down">Linked folder</span>');
    expect(html).toContain('<span class="act-name" style="color:var(--meta)">Write</span>');
    expect(html).toMatch(/<button type="button" class="btn btn-second ">Unlink<\/button>/);
  });
  it("on the website: no place and no Unlink, the rest as on the Mac", () => {
    const { words } = page(site, { kind: "standalone" }, null);
    expect(words).toContain("project-atlas-site Linked folder Folder · 64 files MacBook · online");
    expect(words).toContain("Write Not for a linked folder. To allow write, copy it into hop-shared.");
    expect(words).not.toContain("Shared from");
    expect(words).not.toContain("Unlink");
  });
  it("on another of the owner's Macs: no place and no Unlink", () => {
    const other: LocalStatus = { ...local, device: { id: "dev-home", ident: "hop@maya-home-server", name: "Home server" }, hop_folder: "/Users/maya/hop-files", links: [] };
    const { words } = page(site, { kind: "fixtures" }, other);
    expect(words).not.toContain("Shared from");
    expect(words).not.toContain("Unlink");
    expect(words).toContain("copy it into hop-shared"); // the hop folder of the Mac that holds it, by its usual name
  });
  it("names the hop folder of its own Mac", () => {
    expect(page(site, { kind: "fixtures" }, { ...local, hop_folder: "/Users/maya/shared-with-hop" }).words).toContain("copy it into shared-with-hop.");
  });
  it("Unlink asks the door, then goes back to Resources with a toast", async () => {
    const unlink = vi.spyOn(api, "unlinkFolder").mockResolvedValue({ status: "unlinked" });
    page(site);
    pressed.on.get("Unlink")!();
    await vi.waitFor(() => expect(pressed.went).toEqual(["/resources"]));
    expect(unlink).toHaveBeenCalledWith("res-atlas-site");
    expect(pressed.said).toEqual(["Unlinked project-atlas-site."]);
  });
});

describe("the page of an ordinary folder", () => {
  it("keeps its lines: three switches, no pill, no Write row, no Unlink", () => {
    const { words, html } = page(drafts);
    expect(words).toContain(
      "design-drafts Folder · 128 files MacBook · online What others may do " +
      "Read on Hands over the file itself, to keep. Ask off Sends back only an answer. Each person has a weekly budget of questions. " +
      "Write off Saves a new version. Yours is never touched. A folder is one thing. Whatever is inside comes with it. Its path stays on this device. Shared with");
    expect(html.match(/role="switch"/g)).toHaveLength(3);
    expect(words).not.toMatch(/Linked|Unlink|Shared from|Not for a linked folder/);
  });
});
