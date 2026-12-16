// "Server" on a device's page: through the client, on the device the app runs
// on, which server it is on and Change server, in each state of a change; on
// its own, only the page's own address.
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { Device, LocalStatus, ServerChange } from "../api/types";
import { ModeContext, type Mode } from "../lib/mode";
import { DevicePage } from "./Devices";

const device = (id: string, name: string): Device => ({
  id, ident: `hop@maya-${id}`, name, online: true, last_seen: new Date().toISOString(), answer_requests: true,
  agents: [], resources: 0, resources_on: 0, last_request_at: null, created_at: "2026-12-01T10:00:00Z",
});
const status = (server: string): LocalStatus => ({
  server, username: "maya", device: { id: "macbook", ident: "hop@maya-macbook", name: "MacBook" },
  hop_folder: "/Users/maya/Desktop/hop", agents: [],
});
const HOME = "http://192.168.1.20:3931";

/** the device page's Server part as words (null when there is none), and its HTML */
function serverPart(mode: Mode, change: ServerChange, local: LocalStatus | null = status("https://hop.example.com"), id = "macbook") {
  const qc = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity, retry: false } } });
  qc.setQueryData(["devices"], { devices: [device("macbook", "MacBook"), device("home", "Home server")] });
  qc.setQueryData(["resources"], { resources: [] });
  if (local) qc.setQueryData(["local"], local); // only the door answers it
  qc.setQueryData(["server-change"], change);
  const html = renderToStaticMarkup(
    <ModeContext.Provider value={mode}>
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={[`/devices/${id}`]}>
          <Routes>
            <Route path="/devices/:id" element={<DevicePage />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>
    </ModeContext.Provider>,
  );
  const part = html.match(/<section aria-label="Server"[\s\S]*?<\/section>/)?.[0] ?? null;
  return { html: part, words: part && part.replace(/<[^>]+>/g, " ").replace(/\s+/g, " ").trim() };
}

const client = (local = status("https://hop.example.com")): Mode => ({ kind: "client", status: local });

describe("Server, through the client", () => {
  it("says which server this device is on, with Change server", () => {
    const { words } = serverPart(client(), { state: "none" });
    expect(words).toBe("Server This device is on https://hop.example.com . Change server");
  });
  it("waits for the owner's yes at the other server, with a way to stop", () => {
    const verify = `${HOME}/device?code=HOP-7F3KQZ`;
    const { words, html } = serverPart(client(), { state: "waiting", server: HOME, verify_url: verify });
    expect(words).toContain(`Waiting for you to approve this device on ${HOME} .`);
    expect(words).toContain("Stop waiting");
    expect(html).toContain(`href="${verify}" target="_blank" rel="noreferrer"`);
    expect(words).not.toContain("Change server");
  });
  it("says plainly when a change failed, and that nothing has changed", () => {
    const said = `The sign in was denied on ${HOME}. Nothing has changed.`;
    const { words, html } = serverPart(client(), { state: "failed", server: HOME, message: said });
    expect(words).toContain("This device is on https://hop.example.com .");
    expect(words).toContain(said);
    expect(html).toContain(`value="${HOME}"`);
    expect(words).toContain("Sign in there");
    expect(words).toContain("Keep this server");
    expect(words).not.toContain("not encrypted");
  });
  it("cautions about plain http beyond a home network, and goes on", () => {
    const { words } = serverPart(client(), { state: "failed", server: "http://hop.example.com", message: "x" });
    expect(words).toContain("This address is not encrypted. Use it only on a network you trust.");
    expect(words).toContain("Sign in there");
  });
  it("says once, after the change, that the old server still lists the device", () => {
    const done: ServerChange = { state: "done", server: HOME, old_server: "https://hop.example.com", device_id: "macbook" };
    const { words } = serverPart(client(status(HOME)), done, status(HOME));
    expect(words).toContain(`This device is on ${HOME} .`);
    expect(words).toContain("This device is still listed on https://hop.example.com. Remove it there if you no longer use that server.");
    // a page loaded before the change goes to the new server's page instead
    expect(serverPart(client(), done).words).not.toContain("still listed");
  });
  it("is only on the page of the device the app runs on", () => {
    expect(serverPart(client(), { state: "none" }, undefined, "home").html).toBeNull();
  });
});

describe("Server, on its own", () => {
  afterEach(() => vi.unstubAllGlobals());
  it("says only which server the page is on", () => {
    vi.stubGlobal("window", { location: { origin: HOME } });
    const { words } = serverPart({ kind: "standalone" }, { state: "none" }, null);
    expect(words).toBe(`Server You are on ${HOME} .`);
    expect(serverPart({ kind: "standalone" }, { state: "none" }, null, "home").words).toBe(`Server You are on ${HOME} .`);
  });
});
