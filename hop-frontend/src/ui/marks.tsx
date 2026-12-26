// Marks (hop-design.md 4.4): a person is a round serif initial with a fixed
// tint, an agent a square, a resource a tile with its icon or initial, time
// left a 12px pie. Icons are inline stroke SVG, hidden from assistive tech.
import type { Person, Resource } from "../api/types";
import { initial, tint } from "../lib/tint";
import { nameOf } from "../lib/words";

export function Avatar({ p, size }: { p: Person; size?: 28 | 30 | 32 | 36 | 56 }) {
  const [bg, ink] = tint(p.username);
  return (
    <span aria-hidden="true" className={"av" + (size ? ` s${size}` : "")} style={{ background: bg, color: ink }}>
      {initial(nameOf(p))}
    </span>
  );
}

export function Pie({ background }: { background: string | null }) {
  return background ? <span aria-hidden="true" className="pie" style={{ background }} /> : null;
}

/** an agent's mark: a square with a bold initial (hop-design.md 4.4) */
export const AgentMark = ({ name, size }: { name: string; size?: 30 | 36 }) => (
  <span aria-hidden="true" className={"agent-mark" + (size ? ` s${size}` : "")}>{initial(name)}</span>
);

/** a rule's round mark: a tick for allow, a minus for deny (hop-design.md 5.10) */
export function RuleMark({ allow, dim, small }: { allow: boolean; dim?: boolean; small?: boolean }) {
  return (
    <span role="img" aria-label={allow ? "Allow rule" : "Deny rule"} className={"rule-mark " + (dim ? "dim" : allow ? "allow" : "deny") + (small ? " small" : "")}>
      <svg {...svg} width={small ? 13 : 18} height={small ? 13 : 18} viewBox="0 0 24 24" strokeWidth={small ? 2.6 : 2.4}>
        <path d={allow ? "M6.5 12.5l3.5 3.5 7.5-8" : "M7 12h10"} />
      </svg>
    </span>
  );
}

/** a device's tile: a phone, a server, or a computer, by its name */
export function DeviceIcon({ name, size = 22 }: { name: string; size?: number }) {
  const n = name.toLowerCase();
  const d = /phone|pixel|android|ipad|tablet/.test(n)
    ? "M8.5 3h7A1.5 1.5 0 0 1 17 4.5v15a1.5 1.5 0 0 1-1.5 1.5h-7A1.5 1.5 0 0 1 7 19.5v-15A1.5 1.5 0 0 1 8.5 3zM11 18h2"
    : /server|nas|\bpi\b|raspberry/.test(n)
      ? "M5.5 4h13A1.5 1.5 0 0 1 20 5.5v4a1.5 1.5 0 0 1-1.5 1.5h-13A1.5 1.5 0 0 1 4 9.5v-4A1.5 1.5 0 0 1 5.5 4zM5.5 13h13a1.5 1.5 0 0 1 1.5 1.5v4a1.5 1.5 0 0 1-1.5 1.5h-13A1.5 1.5 0 0 1 4 18.5v-4A1.5 1.5 0 0 1 5.5 13zM7.5 7.5h.01M7.5 16.5h.01"
      : "M5.5 5h13A1.5 1.5 0 0 1 20 6.5V16H4V6.5A1.5 1.5 0 0 1 5.5 5zM2.5 19h19";
  return <svg {...svg} width={size} height={size} viewBox="0 0 24 24" strokeWidth="1.7" color="#55493A"><path d={d} /></svg>;
}

/** a status dot: green for online or reachable, a hollow ring otherwise */
export const Dot = ({ up, small }: { up: boolean; small?: boolean }) => (
  <span aria-hidden="true" className={"dot" + (up ? "" : " ring") + (small ? " s7" : "")} />
);

const svg = { "aria-hidden": true, fill: "none", stroke: "currentColor", strokeLinecap: "round", strokeLinejoin: "round" } as const;

export const Icon = {
  folder: (s = 17) => <svg {...svg} width={s} height={s} viewBox="0 0 24 24" strokeWidth="1.6" color="#55493A"><path d="M3 6.5h6l2 2.5h10v9.5a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1z" /></svg>,
  file: (s = 17) => <svg {...svg} width={s} height={s} viewBox="0 0 24 24" strokeWidth="1.6" color="#55493A"><path d="M6 3h8l4 4v14H6z" /><path d="M14 3v4h4" /></svg>,
  files: () => <svg {...svg} width="17" height="17" viewBox="0 0 24 24" strokeWidth="1.6" color="#55493A"><path d="M3 8.5h5.8l2 2.5H20a1 1 0 0 1 1 1V19a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1z" /><path d="M6 8.5V6a1 1 0 0 1 1-1h3.2l1.7 2H17a1 1 0 0 1 1 1v3" /></svg>,
  right: (color = "#756A5C") => <svg {...svg} width="20" height="20" viewBox="0 0 20 20" strokeWidth="1.8" color={color} style={{ flex: "0 0 20px" }}><path d="M8 5l5 5-5 5" /></svg>,
  down: (color = "#756A5C", s = 20) => <svg {...svg} width={s} height={s} viewBox="0 0 20 20" strokeWidth={s < 20 ? 2 : 1.8} color={color}><path d="M5 8l5 5 5-5" /></svg>,
  up: (color = "#756A5C", s = 16) => <svg {...svg} width={s} height={s} viewBox="0 0 20 20" strokeWidth="2" color={color}><path d="M5 12l5-5 5 5" /></svg>,
  back: () => <svg {...svg} width="16" height="16" viewBox="0 0 20 20" strokeWidth="1.8"><path d="M12 5l-5 5 5 5" /></svg>,
  search: () => <svg {...svg} width="15" height="15" viewBox="0 0 24 24" strokeWidth="2" color="#756A5C"><circle cx="11" cy="11" r="6.5" /><path d="M16 16l4.5 4.5" /></svg>,
  people: () => <svg {...svg} width="15" height="15" viewBox="0 0 24 24" strokeWidth="1.7" color="#756A5C"><circle cx="9" cy="8.5" r="3.2" /><path d="M3 19c.6-3.2 3-5 6-5s5.4 1.8 6 5" /><circle cx="17" cy="9.5" r="2.4" /><path d="M17.5 14.2c2 .3 3.3 1.8 3.7 4" /></svg>,
  filter: () => <svg {...svg} width="16" height="16" viewBox="0 0 16 16" strokeWidth="1.7"><path d="M2.5 4.5h11M4.5 8h7M6.5 11.5h3" /></svg>,
  tick: () => <svg {...svg} width="14" height="14" viewBox="0 0 12 12" strokeWidth="2" color="#B04E26"><path d="M2 6.4l2.7 2.7L10 3.4" /></svg>,
  x: (color = "#55493A", s = 11) => <svg {...svg} width={s} height={s} viewBox="0 0 12 12" strokeWidth={s > 11 ? 1.3 : 1.8} color={color}><path d="M2.5 2.5l7 7M9.5 2.5l-7 7" /></svg>,
  arrow: (w = 34) => <svg {...svg} width={w} height="10" viewBox={`0 0 ${w} 10`} strokeWidth="1.5" style={{ flex: "none" }}><path d={`M1 5h${w - 2}M${w - 5} 1.5L${w - 1.5} 5l-3.5 3.5`} /></svg>,
  plus: (color?: string, s = 16) => <svg {...svg} width={s} height={s} viewBox="0 0 16 16" strokeWidth="1.8" color={color}><path d="M8 3v10M3 8h10" /></svg>,
  terminal: () => <svg {...svg} width="19" height="19" viewBox="0 0 24 24" strokeWidth="1.6" color="#55493A"><rect x="3" y="4.5" width="18" height="15" rx="2.5" /><path d="M7.5 9.5l3 2.5-3 2.5M13 14.5h4" /></svg>,
  loop: () => <svg {...svg} width="19" height="19" viewBox="0 0 24 24" strokeWidth="1.6" color="#55493A"><path d="M4.5 12a7.5 7.5 0 0 1 12.8-5.3L19.5 9M19.5 12a7.5 7.5 0 0 1-12.8 5.3L4.5 15" /><path d="M19.5 4.5V9H15M4.5 19.5V15H9" /></svg>,
  calendar: () => <svg {...svg} width="19" height="19" viewBox="0 0 24 24" strokeWidth="1.6" color="#55493A"><rect x="4" y="5.5" width="16" height="14" rx="2.5" /><path d="M4 10h16M8.5 3.5v4M15.5 3.5v4" /></svg>,
  check: () => <svg {...svg} width="18" height="18" viewBox="0 0 24 24" strokeWidth="2.2" color="#3E7A52" style={{ flex: "none" }}><path d="M5 12.5l4.5 4.5L19 7.5" /></svg>,
  info: (s = 20) => <svg {...svg} width={s} height={s} viewBox="0 0 24 24" strokeWidth="1.7" color="#8F3E1D" style={{ flex: "none" }}><circle cx="12" cy="12" r="9" /><path d="M12 11v5.5M12 7.6v.1" /></svg>,
  hopIn: () => <svg {...svg} width="18" height="18" viewBox="0 0 24 24" strokeWidth="2" color="#3E7A52"><path d="M6 6l12 12M18 9v9H9" /></svg>,
  hopOut: () => <svg {...svg} width="18" height="18" viewBox="0 0 24 24" strokeWidth="2" color="#B04E26"><path d="M6 18L18 6M9 6h9v9" /></svg>,
  copy: () => <svg {...svg} width="18" height="18" viewBox="0 0 24 24" strokeWidth="1.7" color="#27211A" style={{ flex: "none" }}><rect x="8" y="8" width="13" height="13" rx="2" /><path d="M4 16a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h11a1 1 0 0 1 1 1" /></svg>,
  link: () => <svg {...svg} width="18" height="18" viewBox="0 0 24 24" strokeWidth="1.7" color="#27211A" style={{ flex: "none" }}><path d="M10 13a5 5 0 0 0 7.5.5l3-3a5 5 0 0 0-7-7l-1.7 1.7" /><path d="M14 11a5 5 0 0 0-7.5-.5l-3 3a5 5 0 0 0 7 7l1.7-1.7" /></svg>,
};

/** a resource's tile: the folder or file icon, or a custom resource's initial
    on its tint. Google Calendar is C and Google Drive D: both would be G */
export function Thing({ r, big, mid }: { r: Pick<Resource, "kind" | "name">; big?: boolean; mid?: boolean }) {
  const size = big ? " big" : mid ? " mid" : "";
  if (r.kind === "custom") {
    const [bg, ink] = tint(r.name.toLowerCase());
    return (
      <span aria-hidden="true" className={"thing" + size} style={{ background: bg }}>
        <span className="thing-ini" style={{ color: ink }}>{initial(r.name.replace(/^google /i, ""))}</span>
      </span>
    );
  }
  return (
    <span aria-hidden="true" className={"thing" + size}>
      {r.kind === "folder" ? Icon.folder(big ? 26 : 17) : Icon.file(big ? 26 : 17)}
    </span>
  );
}

/** Google's four-colour G, drawn here: nothing of the page loads from Google */
export function GoogleMark() {
  return (
    <svg width="17" height="17" viewBox="0 0 48 48" aria-hidden="true" focusable="false">
      <path
        fill="#4285F4"
        d="M45.12 24.5c0-1.56-.14-3.06-.4-4.5H24v8.51h11.84c-.51 2.75-2.06 5.08-4.39 6.64v5.52h7.11c4.16-3.83 6.56-9.47 6.56-16.17z"
      />
      <path
        fill="#34A853"
        d="M24 46c5.94 0 10.92-1.97 14.56-5.33l-7.11-5.52c-1.97 1.32-4.49 2.1-7.45 2.1-5.73 0-10.58-3.87-12.31-9.07H4.34v5.7C7.96 41.07 15.4 46 24 46z"
      />
      <path
        fill="#FBBC05"
        d="M11.69 28.18C11.25 26.86 11 25.45 11 24s.25-2.86.69-4.18v-5.7H4.34A21.99 21.99 0 0 0 2 24c0 3.55.85 6.91 2.34 9.88l7.35-5.7z"
      />
      <path
        fill="#EA4335"
        d="M24 10.75c3.23 0 6.13 1.11 8.41 3.29l6.31-6.31C34.91 4.18 29.93 2 24 2 15.4 2 7.96 6.93 4.34 14.12l7.35 5.7c1.73-5.2 6.58-9.07 12.31-9.07z"
      />
    </svg>
  );
}
