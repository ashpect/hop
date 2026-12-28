// Who sees the landing page: only a visitor of the website, signed out, at
// "/". Any other page signed out goes to sign in and keeps where it was going;
// the Hop app before this Mac is set up goes to sign in; signed in, "/" is
// Home; the Hop app and the sample world never show it.
import { afterEach, describe, expect, it, vi } from "vitest";
import type { LocalStatus } from "./api/types";
import { clearSession, setSession } from "./lib/auth";
import type { Mode } from "./lib/mode";
import { renderPage } from "./lib/testPage";
import { AppRoutes } from "./router";

// A page rendered to markup does not follow a redirect: write it out instead.
vi.mock("react-router-dom", async (orig) => ({
  ...(await orig<typeof import("react-router-dom")>()),
  Navigate: ({ to }: { to: string }) => `to ${to}`,
}));

const HEADLINE = "Hop lets other people’s agents use what you share, only as far as you allow.";
const standalone: Mode = { kind: "standalone" };

// what the route guard kept for after sign in
function kept(): Map<string, string> {
  const m = new Map<string, string>();
  vi.stubGlobal("sessionStorage", { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => m.set(k, v), removeItem: (k: string) => m.delete(k) });
  return m;
}

afterEach(() => vi.unstubAllGlobals());

describe("the landing page", () => {
  it("is the website's front page, signed out, and keeps nothing for after sign in", () => {
    const m = kept();
    const { words } = renderPage(<AppRoutes />, standalone, [], "/");
    expect(words).toContain(HEADLINE);
    expect(words).not.toContain("to /signin");
    expect(m.size).toBe(0);
  });
  it("is not another page signed out: that goes to sign in, and is kept for after", () => {
    const m = kept();
    const { words } = renderPage(<AppRoutes />, standalone, [], "/people");
    expect(words).toBe("to /signin");
    expect([...m.values()]).toEqual(["/people"]);
  });
  it("is not the Hop app before this Mac is set up: that is sign in", () => {
    const setup: Mode = { kind: "setup", status: { app: true, setup: true, server: "https://hop.ashpect.me", username: "", message: "" } };
    expect(renderPage(<AppRoutes />, setup, [], "/").words).toBe("to /signin");
  });
  it("is not shown signed in: that is Home", () => {
    vi.stubGlobal("localStorage", { getItem: () => null, setItem() {}, removeItem() {} });
    setSession({ id: "u-maya", username: "maya", name: "Maya Iyer", email: "maya@example.com", token: "t" });
    const { words, html } = renderPage(<AppRoutes />, standalone, [], "/");
    clearSession();
    expect(words).not.toContain(HEADLINE);
    expect(words).not.toContain("to /signin");
    expect(html).toContain('class="rooms"'); // the Shell's rooms menu
  });
  it("is never shown in the Hop app or the sample world", () => {
    const local: LocalStatus = {
      server: "https://hop.ashpect.me", username: "maya", device: { id: "d1", ident: "hop@maya-macbook", name: "MacBook" },
      hop_folder: "/Users/maya/Desktop/hop-shared", agents: [], app: true,
    };
    for (const mode of [{ kind: "client", status: local }, { kind: "fixtures" }, { kind: "busy" }] as Mode[])
      expect(renderPage(<AppRoutes />, mode, [], "/").words).not.toContain(HEADLINE);
  });
});

describe("the old address of Requests", () => {
  it("goes to Home, where what waits is now", () => {
    expect(renderPage(<AppRoutes />, { kind: "fixtures" }, [], "/requests").words).toBe("to /");
  });
});

describe("the page of an agent's request", () => {
  it("is /proposals/:id, inside the rooms", async () => {
    const { makeWorld } = await import("./api/fixtures");
    const p = await makeWorld().api.proposal("p-claude-notion");
    const { words, html } = renderPage(<AppRoutes />, { kind: "fixtures" }, [[["proposal", p.id], p]], `/proposals/${p.id}`);
    expect(html).toContain('class="rooms"');
    expect(html).toContain('<a class="room" aria-current="page" href="/"'); // it is on Home
    expect(words).toContain("Claude Code is requesting to add Notion");
  });
});

describe("Add resources", () => {
  it("is /resources/add, inside the rooms, and not a resource's page", () => {
    const { words, html } = renderPage(<AppRoutes />, { kind: "fixtures" }, [], "/resources/add");
    expect(html).toContain('<a class="room" aria-current="page" href="/resources"');
    expect(words).toContain("Add resources. A resource is something you share");
  });
});

describe("the pages of a web agent and of a new device", () => {
  it("/download is open to anyone, signed in or not", () => {
    for (const mode of [standalone, { kind: "fixtures" }] as Mode[])
      expect(renderPage(<AppRoutes />, mode, [], "/download").words).toContain("Install Hop. Download for Mac");
  });
  it("/allow asks to sign in first, and is kept for after", () => {
    const m = kept();
    expect(renderPage(<AppRoutes />, standalone, [], "/allow?request=r1").words).toBe("to /signin");
    expect([...m.values()]).toEqual(["/allow?request=r1"]);
  });
  it("/allow has no rooms menu", async () => {
    const { api } = (await import("./api/fixtures")).makeWorld();
    const { words, html } = renderPage(<AppRoutes />, { kind: "fixtures" }, [[["me"], await api.me()], [["oauth-request", "r1"], await api.oauthRequest("r1")]], "/allow?request=r1");
    expect(words).toContain("Let Claude ask as you?");
    expect(html).not.toContain('class="rooms"');
  });
});
