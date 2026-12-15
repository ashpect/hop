// The People list as pure logic (hop-design.md 6.4): one row per connection
// with what they hold now, what waits on the owner from them and when they
// last sent a request; the tabs Has access, No access and All; one search.
import type { ConnectionRow, Grant, Person, WaitingRequest } from "../api/types";
import { isLive } from "./time";
import { upperFirst } from "./words";

export type PeopleView = "has" | "no" | "all";

/** rows shown before "Show all" */
export const PEOPLE_CAP = 8;

export interface PersonRow {
  person: Person;
  holds: Grant[];            // live grants they hold on the owner, soonest to end first
  waiting: WaitingRequest[]; // what waits on the owner from them, newest first
  lastAsked: string | null;
}

const soonest = (a: Grant, b: Grant) => (a.ends_at ?? "9999").localeCompare(b.ends_at ?? "9999");

/** one row per connection, the one who sent a request last first */
export function peopleRows(conns: ConnectionRow[], grants: Grant[], waiting: WaitingRequest[], now: number): PersonRow[] {
  return conns
    .filter((c) => c.state === "connected")
    .map((c) => ({
      person: { username: c.username, name: c.name },
      holds: grants.filter((g) => g.person.username === c.username && isLive(g.ends_at, now)).sort(soonest),
      waiting: waiting.filter((w) => w.person.username === c.username),
      lastAsked: c.last_asked_at,
    }))
    .sort((a, b) => (b.lastAsked ?? "").localeCompare(a.lastAsked ?? "") || a.person.username.localeCompare(b.person.username));
}

export const hasAccess = (r: PersonRow): boolean => r.holds.length > 0;

/** "Read event titles on Calendar" */
export const holdText = (g: Grant): string => `${upperFirst(g.act_phrase)} ${g.resource.name}`;

/** "Wants to read project-atlas for 1 hour" */
export const waitText = (w: WaitingRequest): string => `Wants to ${w.act_phrase} ${w.resource.name} ${w.time_words}`;

/** search looks at the name, the username, and what they hold and want */
export function personMatches(r: PersonRow, q: string): boolean {
  const needle = q.trim().toLowerCase();
  if (!needle) return true;
  return [r.person.name, r.person.username, ...r.holds.map(holdText), ...r.waiting.map(waitText)]
    .join(" ").toLowerCase().includes(needle);
}

/** the counts beside the tabs, of what the search finds */
export function peopleCounts(rows: PersonRow[], q: string): Record<PeopleView, number> {
  const hits = rows.filter((r) => personMatches(r, q));
  const has = hits.filter(hasAccess).length;
  return { has, no: hits.length - has, all: hits.length };
}

export const peopleInView = (rows: PersonRow[], view: PeopleView, q: string): PersonRow[] =>
  rows.filter((r) => personMatches(r, q) && (view === "all" || (view === "has") === hasAccess(r)));

/** "5 connections. 3 can reach something now." */
export function peopleSummary(rows: PersonRow[]): string {
  if (!rows.length) return "No connections yet.";
  const n = rows.length;
  const reach = rows.filter(hasAccess).length;
  return `${n} ${n === 1 ? "connection" : "connections"}. ${reach ? `${reach} can reach something now.` : "Nobody can reach anything now."}`;
}
