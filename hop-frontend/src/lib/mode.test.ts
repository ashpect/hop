// Client mode or sign in (contract 4.9, GET /local/v1/status).
import { afterEach, describe, expect, it, vi } from "vitest";
import { askShell, detectMode, hasShell, inApp, openPage, postHeight } from "./mode";

const answer = (status: number, body: string) => (async () => new Response(body, { status })) as unknown as typeof fetch;
const STATUS = JSON.stringify({
  server: "http://127.0.0.1:3931", username: "maya", hop_folder: "/Users/maya/Desktop/hop",
  device: { id: "d1", ident: "hop@maya-macbook", name: "MacBook" }, agents: [],
});

describe("how the app was opened", () => {
  afterEach(() => vi.unstubAllGlobals());
  it("runs through the client when the door answers with its status", async () => {
    const m = await detectMode(false, answer(200, STATUS));
    expect(m.kind).toBe("client");
    expect(m.kind === "client" && m.status.device.name).toBe("MacBook");
  });
  it("shows the door its key when hop open left one", async () => {
    let sent: Record<string, string> = {};
    const door = (async (_url: string, init: RequestInit) => {
      sent = init.headers as Record<string, string>;
      return new Response(STATUS, { status: 200 });
    }) as unknown as typeof fetch;
    vi.stubGlobal("localStorage", { getItem: (k: string) => (k === "hop_door" ? "0a8b6c4d" : null) });
    expect((await detectMode(false, door)).kind).toBe("client");
    expect(sent["X-Hop-Door"]).toBe("0a8b6c4d");
  });
  it("says only Run hop open when the door has no key", async () => {
    expect(await detectMode(false, answer(401, "run hop open to open hop\n"))).toEqual({ kind: "locked" });
  });
  it("signs in on its own for anything else", async () => {
    expect(await detectMode(false, answer(404, "404 page not found\n"))).toEqual({ kind: "standalone" });
    expect(await detectMode(false, answer(200, "<!doctype html><html></html>"))).toEqual({ kind: "standalone" });
    expect(await detectMode(false, answer(200, "{}"))).toEqual({ kind: "standalone" });
    const down = (async () => { throw new TypeError("Failed to fetch"); }) as unknown as typeof fetch;
    expect(await detectMode(false, down)).toEqual({ kind: "standalone" });
  });
  it("needs no server in fixtures", async () => {
    expect(await detectMode(true, answer(500, ""))).toEqual({ kind: "fixtures" });
  });
  it("knows the Hop app before this Mac is set up, with what the sign in needs", async () => {
    const body = { app: true, setup: true, server: "https://hop.ashpect.me", username: "maya", message: "" };
    const m = await detectMode(false, answer(200, JSON.stringify(body)));
    expect(m).toEqual({ kind: "setup", status: body });
    expect(inApp(m)).toBe(true);
    // step 2: signed in, no hop folder yet
    const folder = { ...body, step: "folder", hop_folder: "/Users/maya/Desktop/hop-shared" };
    expect(await detectMode(false, answer(200, JSON.stringify(folder)))).toEqual({ kind: "setup", status: folder });
  });
  it("knows the Hop app waits while another hop runs on this Mac", async () => {
    const m = await detectMode(false, answer(200, JSON.stringify({ app: true, busy: true })));
    expect(m).toEqual({ kind: "busy" });
    expect(inApp(m)).toBe(true);
  });
  it("knows a running door that belongs to the Hop app from one of hop run", async () => {
    const app = await detectMode(false, answer(200, STATUS.replace("{", '{"app":true,')));
    expect(app.kind).toBe("client");
    expect(inApp(app)).toBe(true);
    expect(inApp(await detectMode(false, answer(200, STATUS)))).toBe(false);
  });
});

describe("the Hop app's shell", () => {
  afterEach(() => vi.unstubAllGlobals());
  const bridge = () => {
    const sent: unknown[] = [];
    vi.stubGlobal("webkit", { messageHandlers: { hop: { postMessage: (m: unknown) => sent.push(m) } } });
    return sent;
  };
  it("shows its window at a page when it is there, and the page goes there itself when not", () => {
    const went: string[] = [];
    openPage("/?waiting=agents", (p) => went.push(p));
    expect(went).toEqual(["/?waiting=agents"]);
    const sent = bridge();
    openPage("/?waiting=agents", (p) => went.push(p));
    expect(sent).toEqual([{ open: "/?waiting=agents" }]);
    expect(went).toEqual(["/?waiting=agents"]);
    expect(inApp({ kind: "standalone" })).toBe(true);
  });
  it("asks the shell with a reply, and nothing without it", async () => {
    expect(hasShell()).toBe(false);
    expect(askShell({ ask: "login" })).toBeNull();
    const asked: unknown[] = [];
    vi.stubGlobal("webkit", { messageHandlers: { hopAsk: { postMessage: async (m: unknown) => (asked.push(m), { on: true, can: true, version: "1.0.107" }) } } });
    expect(hasShell()).toBe(true);
    expect(await askShell({ ask: "login" })).toEqual({ on: true, can: true, version: "1.0.107" });
    expect(asked).toEqual([{ ask: "login" }]);
  });
  it("hears the popover's height when it changes, and nothing without the shell", () => {
    let h = 180.4;
    let fire = () => {};
    let made = 0;
    vi.stubGlobal("ResizeObserver", class { constructor(cb: () => void) { made++; fire = cb; } observe() {} disconnect() {} });
    const el = { getBoundingClientRect: () => ({ height: h }) } as unknown as Element;
    postHeight(el);
    expect(made).toBe(0); // no shell: nothing to tell
    const sent = bridge();
    postHeight(el);
    fire();
    fire();
    h = 240;
    fire();
    expect(sent).toEqual([{ height: 181 }, { height: 240 }]);
  });
});
