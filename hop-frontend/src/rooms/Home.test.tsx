// The first Home (design: OnbHome) and when Home is it: nothing waits,
// nothing is open, nothing happened lately, and nobody is connected or
// nothing is on. Both end with the three info rows. While setting up is not
// done, Home is /welcome.
import { describe, expect, it } from "vitest";
import { makeWorld } from "../api/fixtures";
import type { ActivityItem, ConnectionRow, Device, Grant, LocalStatus, Resource, WaitingRequest } from "../api/types";
import type { Mode } from "../lib/mode";
import { renderPage } from "../lib/testPage";
import { Home } from "./Home";

const me = { id: "u-maya", username: "maya", name: "Maya Iyer", email: "maya@example.com", timezone: "UTC" };
const mac = (agents: Device["agents"]): Device => ({
  id: "d1", ident: "hop@maya-macbook", name: "MacBook", online: true, last_seen: new Date().toISOString(), answer_requests: true,
  agents, resources: 0, resources_on: 0, last_request_at: null, created_at: "2026-12-01T10:00:00Z",
});
const local: LocalStatus = {
  server: "https://hop.ashpect.me", username: "maya", device: { id: "d1", ident: "hop@maya-macbook", name: "MacBook" },
  hop_folder: "/Users/maya/Desktop/hop-shared", agents: [], app: true,
};
const world = makeWorld().api;
const notes = (await world.resources()).resources.find((r) => r.id === "res-notes")!; // ask is on
const offNotes: Resource = { ...notes, actions: notes.actions.map((a) => ({ ...a, on: false })) };
const dev: ConnectionRow = { username: "dev", name: "Dev Mehta", state: "connected", created_at: "2026-12-01T10:00:00Z", accepted_at: "2026-12-01T10:00:00Z", last_asked_at: null };
const LATELY = { side: "all", state: "allowed,denied,lapsed,ran,failed", limit: 4 };

function home(o: { mode?: Mode; local?: LocalStatus; waiting?: WaitingRequest[]; grants?: Grant[]; lately?: ActivityItem[];
  people?: ConnectionRow[]; resources?: Resource[]; devices?: Device[] } = {}) {
  const mode = o.mode ?? { kind: "client", status: o.local ?? local };
  return renderPage(<Home />, mode, [
    [["me"], me], ...(mode.kind === "standalone" ? [] : [[["local"], o.local ?? local] as [unknown[], unknown]]), [["requests"], { requests: o.waiting ?? [], connections: [] }],
    [["grants", {}], { grants: o.grants ?? [] }], [["activity", LATELY], { items: o.lately ?? [] }],
    [["connections"], { connections: o.people ?? [] }], [["resources"], { resources: o.resources ?? [] }],
    [["devices"], { devices: o.devices ?? [mac([{ name: "Claude Code", state: "connected" }])] }],
  ]);
}

const ROWS = "Concept of resource sharing you share, others request, you decide See how a hop works request an action, get an answer back Learn about custom resources such as your calendar";

describe("the first Home", () => {
  it("shows the folder by its name, a person to connect, the info rows, and the device with its agent", () => {
    const { words } = home();
    expect(words).toContain("Nothing is shared yet, and nothing waits on you. Share something. Put a file or a folder in hop-shared. The people you connect to can request it, and nothing is given until you allow it. Open hop-shared " +
      "Connect a person. By their username. They see what is on in Resources and can request it. Connect a person " + ROWS);
    expect(words).toContain("Your devices Devices MacBook online · Claude Code");
  });
  it("says when no agent is connected", () => {
    expect(home({ devices: [mac([])] }).words).toContain("MacBook online · no agent connected");
  });
  it("has no folder button with no door", () => {
    const { words } = home({ mode: { kind: "standalone" } });
    expect(words).toContain("Put a file or a folder in the hop folder on your Mac. The people you connect to can request it, and nothing is given until you allow it. Connect a person.");
    expect(words).not.toContain("Open hop");
  });
  it("stays while nobody is connected, or nothing is on, and says when something is on", () => {
    expect(home({ resources: [notes] }).words).toContain("Nothing waits on you. Share something.");
    expect(home({ people: [dev], resources: [offNotes] }).words).toContain("Nothing is shared yet, and nothing waits on you. Share something.");
  });
  it("leaves once someone is connected and something is on, something waits, is open, or happened", async () => {
    const w = makeWorld().api;
    const [req] = (await w.waiting()).requests;
    const grant = (await w.grants()).grants.find((g) => !g.ends_at || Date.parse(g.ends_at) > Date.now())!;
    const [item] = (await w.activity({ side: "all", state: "ran" })).items;
    for (const o of [{ people: [dev], resources: [notes] }, { waiting: [req] }, { grants: [grant] }, { lately: [item] }]) {
      const { words } = home(o);
      expect(words, JSON.stringify(Object.keys(o))).not.toContain("Share something.");
      expect(words).toContain("Waiting on you");
      expect(words).toContain(ROWS); // Home ends its main column with the same rows
    }
  });
  it("is /welcome while setting up is not done", () => {
    expect(home({ local: { ...local, welcome: true } }).html).toBe("");
  });
});
