// The People list (hop-design.md 6.4): rows from the sample world, the tabs
// Has access, No access and All, and the search.
import { describe, expect, it } from "vitest";
import { makeWorld } from "../api/fixtures";
import { holdText, peopleCounts, peopleInView, peopleRows, peopleSummary, waitText } from "./people";

const NOW = Date.parse("2026-12-10T11:43:00Z");

async function rows() {
  const api = makeWorld({ now: () => NOW }).api;
  const [{ connections }, { grants }, { requests }] = await Promise.all([api.connections(), api.grants(), api.waiting()]);
  return peopleRows(connections, grants, requests, NOW);
}

describe("the People list", () => {
  it("has one row per connection, the one who sent a request last first", async () => {
    const r = await rows();
    // Zara only wishes to connect: she is not a row
    expect(r.map((x) => x.person.username)).toEqual(["dev", "priya", "sana", "ashish", "aditya"]);
    expect(peopleSummary(r)).toBe("5 connections. 3 can reach something now.");
  });
  it("says what each holds, soonest to end first, and what waits from them", async () => {
    const aditya = (await rows()).find((x) => x.person.username === "aditya")!;
    expect(aditya.holds.map(holdText)).toEqual(["Read event titles on Calendar", "Find a free slot on Calendar"]);
    expect(aditya.waiting.map(waitText)).toEqual(["Wants to ask about client-notes.md once"]);
    const dev = (await rows()).find((x) => x.person.username === "dev")!;
    expect(dev.holds).toEqual([]);
    expect(dev.waiting.map(waitText)).toEqual(["Wants to read project-atlas for 1 hour"]);
  });
  it("splits Has access from No access, with counts of what the search finds", async () => {
    const r = await rows();
    expect(peopleCounts(r, "")).toEqual({ has: 3, no: 2, all: 5 });
    expect(peopleInView(r, "has", "").map((x) => x.person.username)).toEqual(["priya", "ashish", "aditya"]);
    expect(peopleInView(r, "no", "").map((x) => x.person.username)).toEqual(["dev", "sana"]);
  });
  it("searches names, usernames, and what they hold or want", async () => {
    const r = await rows();
    expect(peopleInView(r, "all", "SANA").map((x) => x.person.username)).toEqual(["sana"]);
    expect(peopleInView(r, "all", "calendar").map((x) => x.person.username)).toEqual(["priya", "aditya"]);
    expect(peopleCounts(r, "project-atlas")).toEqual({ has: 0, no: 1, all: 1 });
    expect(peopleInView(r, "has", "project-atlas")).toEqual([]); // the room then offers "Look in All"
    expect(peopleInView(r, "all", "nobody")).toEqual([]);
  });
  it("counts a grant that ran out as no access", async () => {
    const r = await rows();
    const later = peopleRows(
      [{ username: "aditya", name: "Aditya Rao", state: "connected", created_at: "", accepted_at: "", last_asked_at: null }],
      r.find((x) => x.person.username === "aditya")!.holds, [], NOW + 48 * 3_600_000,
    );
    // read event titles ran out at 6 PM; find a free slot has no end
    expect(later[0].holds.map((g) => g.action)).toEqual(["find a free slot"]);
    expect(peopleSummary([])).toBe("No connections yet.");
  });
});
