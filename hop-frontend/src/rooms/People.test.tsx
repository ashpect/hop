// People: everyone at the start, one Filter button with its panel, and no
// tabs (design: People). Which rows a filter keeps is in lib/people.test.ts.
import { describe, expect, it } from "vitest";
import { makeWorld } from "../api/fixtures";
import { renderPage } from "../lib/testPage";
import { FilterPanel, People } from "./People";

const world = makeWorld().api;
const page = async (connections = undefined as [] | undefined) =>
  renderPage(<People />, { kind: "fixtures" }, [[["connections"], connections ? { connections } : await world.connections()], [["grants", {}], await world.grants()], [["requests"], await world.waiting()]]);

describe("People", () => {
  it("opens on everyone, with the search, Filter and Connect a person beside the heading, and no filter on", async () => {
    const { html, words } = await page();
    expect(words).toMatch(/^People\. 5 connections\. Filter Connect a person /);
    expect(html).toMatch(/<button[^>]*aria-expanded="false"[^>]*>.{0,300}Filter<\/button>/);
    expect(html).not.toContain('role="tab"');
    expect(html).not.toContain("filter-chip");
    for (const who of ["Dev Mehta", "Priya Nair", "Sana Kapoor", "Ashish Gupta", "Aditya Rao"]) expect(words).toContain(who);
  });
  it("has nothing to filter while nobody is connected", async () => {
    const { words } = await page([]);
    expect(words).toContain("No connections yet.");
    expect(words).not.toContain("Filter");
  });
  it("the panel: each filter with its count, the one that is on pressed; a click on it takes it off", () => {
    const counts = { has: 3, no: 2, all: 5 };
    const picked: string[] = [];
    const panel = FilterPanel({ view: "has", counts, onView: (v) => picked.push(v) });
    for (const b of panel.props.children as { props: { onClick: () => void } }[]) b.props.onClick();
    expect(picked).toEqual(["all", "no"]);
    const { html, words } = renderPage(<FilterPanel view="has" counts={counts} onView={() => {}} />, { kind: "fixtures" });
    expect(words).toBe("Has access 3 No access 2");
    expect(html.match(/aria-pressed="(true|false)"/g)).toEqual(['aria-pressed="true"', 'aria-pressed="false"']);
  });
});
