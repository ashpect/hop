// Settings (design: Settings, SettingsFolder) in each mode: the hop folder
// and This Mac only with a door, Change and the login switch only in the Hop
// app's window, Sign out by the rules of the account menu, and Server, which
// through the client says which server this device is on and changes it, in
// each state of a change.
import { afterEach, describe, expect, it, vi } from "vitest";
import { makeWorld } from "../api/fixtures";
import type { LocalStatus, ServerChange } from "../api/types";
import type { Mode } from "../lib/mode";
import { renderPage } from "../lib/testPage";
import { DevicePage } from "./Devices";
import { Settings } from "./Settings";

const me = { id: "u-maya", username: "maya", name: "Maya Iyer", email: "maya@example.com", timezone: "UTC" };
const status = (server = "https://hop.example.com", app = true): LocalStatus => ({
  server, username: "maya", device: { id: "dev-macbook", ident: "hop@maya-macbook", name: "MacBook" },
  hop_folder: "/Users/maya/Desktop/hop-shared", agents: [], ...(app && { app: true as const }),
});
const HOME = "http://192.168.1.20:3931";
const { resources } = await makeWorld().api.resources(); // MacBook holds 16 files and folders, 5 of them on

function settings(mode: Mode, o: { local?: LocalStatus | Error | null; change?: ServerChange; login?: object; max_open?: number } = {}) {
  const local = o.local === undefined ? status() : o.local;
  return renderPage(<Settings />, mode, [
    [["me"], { ...me, max_open: o.max_open }], [["resources"], { resources }], [["server-change"], o.change ?? { state: "none" }],
    ...(local ? [[["local"], local] as [unknown[], unknown]] : []), ...(o.login ? [[["login"], o.login] as [unknown[], unknown]] : []),
  ]);
}
const part = (html: string, label: string) => {
  const p = html.match(new RegExp(`<section aria-label="${label}"[\\s\\S]*?</section>`))?.[0] ?? null;
  return p && p.replace(/<[^>]+>/g, " ").replace(/\s+/g, " ").trim();
};
const client = (local = status()): Mode => ({ kind: "client", status: local });

describe("Settings in the Hop app", () => {
  afterEach(() => vi.unstubAllGlobals());
  it("in a browser tab: the folder with Open, This Mac with its page, the account with Sign out", () => {
    const { html, words } = settings(client());
    expect(part(html, "Hop folder")).toBe("Hop folder hop-shared ~/Desktop/hop-shared Open 16 things in it, 5 on");
    expect(part(html, "This Mac")).toBe("This Mac MacBook its name, agents and requests");
    expect(html).toContain('href="/devices/dev-macbook"');
    expect(part(html, "Account")).toBe("Account Name Maya Iyer Username maya Email maya@example.com Sign out");
    expect(words).not.toContain("hop 1.0");
  });
  it("in its window: Change, the login switch and the version", () => {
    vi.stubGlobal("webkit", { messageHandlers: { hopAsk: { postMessage: async () => ({}) } } });
    const { html, words } = settings(client(), { login: { on: true, can: true, version: "1.0.107" } });
    expect(part(html, "Hop folder")).toBe("Hop folder hop-shared ~/Desktop/hop-shared Open Change 16 things in it, 5 on");
    expect(part(html, "This Mac")).toBe("This Mac Open Hop when you log in On. So your things can be reached. MacBook its name, agents and requests");
    expect(words.endsWith("hop 1.0.107")).toBe(true);
    const off = settings(client(), { login: { on: false, can: true, version: "1.0.107" } });
    expect(part(off.html, "This Mac")).toContain("Off. Nobody can reach your things until you open it.");
  });
});

describe("Settings in the other modes", () => {
  it("with hop run: no Sign out", () => {
    const { html } = settings(client(status(undefined, false)), { local: status(undefined, false) });
    expect(part(html, "Account")).toBe("Account Name Maya Iyer Username maya Email maya@example.com");
    expect(part(html, "Hop folder")).toContain("Open");
  });
  it("on its own: no folder, no This Mac, Sign out, and the page's own server", () => {
    vi.stubGlobal("window", { location: { origin: HOME } });
    const { html } = settings({ kind: "standalone" }, { local: null });
    vi.unstubAllGlobals();
    expect(part(html, "Hop folder")).toBeNull();
    expect(part(html, "This Mac")).toBeNull();
    expect(part(html, "Account")).toContain("Sign out");
    expect(part(html, "Server")).toBe(`Server You are on ${HOME} .`);
  });
  it("says why, when the door's status cannot be read", () => {
    const { words } = settings(client(), { local: new Error("hop cannot reach the client on this Mac.") });
    expect(words).toBe("hop cannot reach the client on this Mac.");
  });
  it("in the sample world: as in the Hop app", () => {
    const local = { ...status("http://127.0.0.1:3931"), app: true as const };
    const { html } = settings({ kind: "fixtures" }, { local });
    expect(part(html, "Account")).toContain("Sign out");
    expect(part(html, "Server")).toBe("Server http://127.0.0.1:3931 Change server");
  });
});

describe("Requests at once", () => {
  it("shows the owner's number in the Hop app and on the website alike, and not with an older server, which has none", () => {
    vi.stubGlobal("window", { location: { origin: HOME } });
    for (const [mode, local] of [[client(), undefined], [{ kind: "standalone" }, null]] as [Mode, null | undefined][]) {
      const { html } = settings(mode, { local, max_open: 12 });
      expect(part(html, "Requests at once")).toBe("Requests at once How many requests one person can have waiting for you at once, and how many running. Save");
      expect(html).toMatch(/<input[^>]*type="number"[^>]*min="1"[^>]*max="300"[^>]*value="12"/);
      expect(part(settings(mode, { local }).html, "Requests at once")).toBeNull();
    }
    vi.unstubAllGlobals();
  });
});

describe("Server, through the client", () => {
  const server = (change: ServerChange, local = status()) => {
    const { html } = settings(client(local), { local, change });
    return { words: part(html, "Server")!, html: html.match(/<section aria-label="Server"[\s\S]*?<\/section>/)![0] };
  };
  it("says which server this device is on, with Change server", () => {
    expect(server({ state: "none" }).words).toBe("Server hop.example.com Change server");
  });
  it("waits for the owner's yes at the other server, with a way to stop", () => {
    const verify = `${HOME}/device?code=HOP-7F3KQZ`;
    const { words, html } = server({ state: "waiting", server: HOME, verify_url: verify });
    expect(words).toContain(`Waiting for you to approve this device on ${HOME} .`);
    expect(words).toContain("Stop waiting");
    expect(html).toContain(`href="${verify}" target="_blank" rel="noreferrer"`);
    expect(words).not.toContain("Change server");
  });
  it("says plainly when a change failed, and that nothing has changed", () => {
    const said = `The sign in was denied on ${HOME}. Nothing has changed.`;
    const { words, html } = server({ state: "failed", server: HOME, message: said });
    expect(words).toContain("Server hop.example.com");
    expect(words).toContain(said);
    expect(html).toContain(`value="${HOME}"`);
    expect(words).toContain("Sign in there");
    expect(words).toContain("Keep this server");
    expect(words).not.toContain("not encrypted");
  });
  it("cautions about plain http beyond a home network, and goes on", () => {
    const { words } = server({ state: "failed", server: "http://hop.example.com", message: "x" });
    expect(words).toContain("This address is not encrypted. Use it only on a network you trust.");
    expect(words).toContain("Sign in there");
  });
  it("says once, after the change, that the old server still lists the device", () => {
    const done: ServerChange = { state: "done", server: HOME, old_server: "https://hop.example.com", device_id: "dev-macbook" };
    const { words } = server(done, status(HOME));
    expect(words).toContain(`Server ${HOME} Change server`);
    expect(words).toContain("This device is still listed on https://hop.example.com. Remove it there if you no longer use that server.");
    // a page loaded before the change loads /settings at the new server instead
    expect(server(done).words).not.toContain("still listed");
  });
});

describe("the device's page", () => {
  it("has no Server part any more: it is in Settings", async () => {
    const { devices } = await makeWorld().api.devices();
    const { html, words } = renderPage(<DevicePage />, client(), [[["devices"], { devices }], [["resources"], { resources }], [["local"], status()]],
      "/devices/dev-macbook", "/devices/:id");
    expect(words).toContain("Agents on this device");
    expect(html).not.toContain('aria-label="Server"');
  });
  it("a resource named with an emoji first has the whole emoji in its tile", async () => {
    const { devices } = await makeWorld().api.devices();
    const list = [{ ...resources.find((r) => r.id === "res-calendar")!, name: "📅 Calendar" }];
    const { html } = renderPage(<DevicePage />, client(), [[["devices"], { devices }], [["resources"], { resources: list }], [["local"], status()]],
      "/devices/dev-macbook", "/devices/:id");
    expect(html).toContain('<span aria-hidden="true" class="tile-sm">📅</span>');
  });
});
