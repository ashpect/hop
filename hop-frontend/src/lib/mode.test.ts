// Client mode or sign in (contract 4.9, GET /local/v1/status).
import { afterEach, describe, expect, it, vi } from "vitest";
import { detectMode } from "./mode";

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
});
