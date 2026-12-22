// The Resources list: the On, Off and All tabs, search, grouping by device,
// and four files then "Show all" (hop-design.md 6.3, 02 "Files and folders").
// The list is the fixtures world's: 28 resources, 9 on and 19 off.
import { describe, expect, it } from "vitest";
import { makeWorld } from "../api/fixtures";
import type { Resource } from "../api/types";
import { CAP, filesRow, groupByDevice, hasMore, inView, isLinked, isOn, matches, placeOf, shownFiles, tabCounts } from "./resources";

const NOW = Date.parse("2026-12-10T11:43:00Z");
const list = async (): Promise<Resource[]> => (await makeWorld({ now: () => NOW }).api.resources()).resources;

describe("the tabs", () => {
  it("count what is on, what is off, and all", async () => {
    expect(tabCounts(await list(), "")).toEqual({ on: 9, off: 19, all: 28 });
  });
  it("count what the search finds", async () => {
    expect(tabCounts(await list(), "NOTES")).toEqual({ on: 2, off: 1, all: 3 }); // client-notes.md, book-notes.md, notes-private.md
    expect(tabCounts(await list(), "nothing like this")).toEqual({ on: 0, off: 0, all: 0 });
  });
  it("put what is on first in All", async () => {
    const all = inView(await list(), "all");
    const firstOff = all.findIndex((r) => !isOn(r));
    expect(all.slice(0, firstOff).every(isOn)).toBe(true);
    expect(all.slice(firstOff).some(isOn)).toBe(false);
    expect(inView(all, "off").every((r) => !isOn(r))).toBe(true);
  });
  it("match a name, case ignored, and match everything on an empty search", async () => {
    const r = (await list()).find((x) => x.name === "project-atlas")!;
    expect(matches(r, "Atlas")).toBe(true);
    expect(matches(r, "  ")).toBe(true);
    expect(matches(r, "atlas-2")).toBe(false);
  });
});

describe("grouping by device", () => {
  it("puts the current device first, custom resources apart from files", async () => {
    const rs = await list();
    const groups = groupByDevice(rs, "on", "", "dev-macbook");
    expect(groups.map((g) => g.name)).toEqual(["MacBook", "Home server"]);
    expect(groupByDevice(rs, "on", "", "dev-home").map((g) => g.name)).toEqual(["Home server", "MacBook"]);
    const mac = groups[0];
    expect(mac.custom.map((r) => r.name)).toEqual(["Calendar", "Uber"]); // Reminders is off
    expect(mac.files.length).toBe(6);
    expect(mac.files[0].name).toBe("client-notes.md"); // the file someone accessed comes first
    expect(mac.fileTotal).toBe(17);
    expect(mac.fileOn).toBe(6);
  });
  it("shows four files, then Show all, and every match while searching", async () => {
    const mac = groupByDevice(await list(), "on", "", "dev-macbook")[0];
    expect(shownFiles(mac, false, "").length).toBe(CAP);
    expect(hasMore(mac, "")).toBe(true);
    expect(shownFiles(mac, true, "").length).toBe(6);
    const found = groupByDevice(await list(), "all", "e", "dev-macbook")[0];
    expect(found.files.length).toBeGreaterThan(CAP);
    expect(shownFiles(found, false, "e").length).toBe(found.files.length);
    expect(hasMore(found, "e")).toBe(false);
  });
  it("words the Files row", async () => {
    const rs = await list();
    const on = groupByDevice(rs, "on", "", "dev-macbook")[0];
    expect(filesRow(on, "on", "")).toMatchObject({ items: "6 items", text: "", peek: "client-notes.md, book-notes.md and 4 more", people: 1 });
    const all = groupByDevice(rs, "all", "", "dev-macbook")[0];
    expect(filesRow(all, "all", "").text).toBe("6/17 accessible");
    expect(filesRow(all, "off", "").items).toBe("11 items");
    const one = groupByDevice(rs, "all", "resume", "dev-macbook")[0];
    expect(filesRow(one, "all", "resume").text).toBe("1 match");
  });
  it("leaves a device with nothing in view empty", async () => {
    const home = groupByDevice(await list(), "on", "notes", "dev-macbook")[1];
    expect(home.name).toBe("Home server");
    expect(home.custom.length + home.files.length).toBe(0);
  });
});

describe("a linked folder (linked folders contract 4)", () => {
  it("is a file or folder with no write action, never a custom resource", async () => {
    const rs = await list();
    expect(rs.filter(isLinked).map((r) => r.name)).toEqual(["project-atlas-site"]);
    const site = rs.find((r) => r.name === "project-atlas-site")!;
    expect(isLinked({ ...site, kind: "file" })).toBe(true);
    expect(isLinked({ ...site, kind: "custom" })).toBe(false);
  });
  it("has a place only where the door lists its id, in the owner's words", async () => {
    const rs = await list();
    const site = rs.find((r) => r.name === "project-atlas-site")!;
    const links = [{ folder: "/Users/maya/code/project-atlas-site", name: "project-atlas-site", resource_id: site.id }];
    expect(placeOf(site, links)).toBe("~/code/project-atlas-site");
    expect(placeOf(site)).toBe("");
    expect(placeOf(site, [{ ...links[0], resource_id: "" }])).toBe("");
    expect(placeOf(rs.find((r) => r.name === "design-drafts")!, [{ ...links[0], resource_id: "res-drafts" }])).toBe("");
  });
});
