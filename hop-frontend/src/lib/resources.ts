// The Resources list as pure logic (hop-design.md 6.3, 02-resources.md
// "Files and folders"): the On, Off and All tabs, one search, grouped by
// device with the current device first, custom resources first, then the
// files of each device, four at a time.
import type { LocalStatus, Resource } from "../api/types";
import { homeWords } from "./server";

export type View = "on" | "off" | "all";

/** files shown per device before "Show all" */
export const CAP = 4;

/** "On" means at least one action is on (02, "On and off") */
export const isOn = (r: Resource): boolean => r.actions.some((a) => a.on);

export const isFile = (r: Resource): boolean => r.kind !== "custom";

/** a linked folder: shared where it is on its Mac, so a file or folder with no
    write action. Derived, never stored. */
export const isLinked = (r: { kind: string; actions: { name: string }[] }): boolean =>
  (r.kind === "file" || r.kind === "folder") && !r.actions.some((a) => a.name === "write");

/** where a linked folder is (~/code/project-atlas), known only when this
    Mac's door lists it; "" on the website and on its other devices */
export const placeOf = (r: Resource, links: LocalStatus["links"] = []): string => {
  const l = isLinked(r) ? links.find((x) => x.resource_id === r.id) : undefined;
  return l ? homeWords(l.folder) : "";
};

/** search looks at the name, case ignored */
export const matches = (r: Resource, q: string): boolean =>
  !q.trim() || r.name.toLowerCase().includes(q.trim().toLowerCase());

/** the counts beside the tabs, of what the search finds */
export function tabCounts(rs: Resource[], q: string): Record<View, number> {
  const hits = rs.filter((r) => matches(r, q));
  const on = hits.filter(isOn).length;
  return { on, off: hits.length - on, all: hits.length };
}

/** On: what is on. Off: what is off. All: what is on first, then the rest. */
export function inView(rs: Resource[], view: View): Resource[] {
  const on = rs.filter(isOn);
  const off = rs.filter((r) => !isOn(r));
  return view === "on" ? on : view === "off" ? off : [...on, ...off];
}

export interface Group {
  id: string;
  name: string;
  custom: Resource[]; // in view and found
  files: Resource[];  // in view and found, accessed ones first
  fileTotal: number;  // every file of the device
  fileOn: number;     // its files with an action on
  liveFiles: Resource[];
}

/** one group per device that holds resources, the current device first. A
    group's custom and files are what the tab and the search let through. */
export function groupByDevice(rs: Resource[], view: View, q: string, currentId?: string): Group[] {
  const ids: string[] = [];
  for (const r of rs) if (!ids.includes(r.device.id)) ids.push(r.device.id);
  if (currentId && ids.includes(currentId)) ids.sort((a, b) => (a === currentId ? -1 : b === currentId ? 1 : 0));
  const found = (xs: Resource[]) => inView(xs, view).filter((r) => matches(r, q));
  return ids.map((id) => {
    const mine = rs.filter((r) => r.device.id === id);
    const files = mine.filter(isFile);
    // accessed files first, the server's order kept otherwise
    const usedFirst = [...files.filter((r) => r.last_accessed_at), ...files.filter((r) => !r.last_accessed_at)];
    const liveFiles = usedFirst.filter(isOn);
    return {
      id, name: mine[0].device.name,
      custom: found(mine.filter((r) => !isFile(r))), files: found(usedFirst),
      fileTotal: files.length, fileOn: liveFiles.length, liveFiles,
    };
  });
}

/** the files a group shows: all while searching or after "Show all", else four */
export const shownFiles = (g: Group, showAll: boolean, q: string): Resource[] =>
  showAll || q.trim() ? g.files : g.files.slice(0, CAP);

/** "Show all" is offered only when more than four wait and no search runs */
export const hasMore = (g: Group, q: string): boolean => g.files.length > CAP && !q.trim();

const plural = (n: number, w: string) => `${n} ${w}${n === 1 ? "" : w.endsWith("ch") ? "es" : "s"}`;

/** the words of a device's Files row */
export function filesRow(g: Group, view: View, q: string) {
  const searching = !!q.trim();
  const items = searching ? g.files.length : view === "on" ? g.fileOn : view === "off" ? g.fileTotal - g.fileOn : g.fileTotal;
  const peekNames = g.liveFiles.slice(0, 2).map((r) => r.name).join(", ");
  const lastUsed = g.liveFiles.map((r) => r.last_accessed_at ?? "").sort().pop() || null;
  return {
    items: plural(items, "item"),
    text: searching ? plural(g.files.length, "match") : view === "all" ? `${g.fileOn}/${g.fileTotal} accessible` : "",
    peek: peekNames + (g.fileOn > 2 ? ` and ${g.fileOn - 2} more` : ""),
    people: view === "off" ? 0 : g.liveFiles.reduce((n, r) => n + r.shared, 0),
    lastUsed: view === "off" ? null : lastUsed,
  };
}
