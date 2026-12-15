// Marks (hop-design.md 4.4): a person is a round serif initial with a fixed
// tint, an agent a square, a resource a tile with its icon or initial, time
// left a 12px pie. Icons are inline stroke SVG, hidden from assistive tech.
import type { Person, Resource } from "../api/types";
import { initial, tint } from "../lib/tint";
import { nameOf } from "../lib/words";

export function Avatar({ p, size }: { p: Person; size?: 28 | 32 }) {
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
  back: () => <svg {...svg} width="16" height="16" viewBox="0 0 20 20" strokeWidth="1.8"><path d="M12 5l-5 5 5 5" /></svg>,
  search: () => <svg {...svg} width="15" height="15" viewBox="0 0 24 24" strokeWidth="2" color="#756A5C"><circle cx="11" cy="11" r="6.5" /><path d="M16 16l4.5 4.5" /></svg>,
  people: () => <svg {...svg} width="15" height="15" viewBox="0 0 24 24" strokeWidth="1.7" color="#756A5C"><circle cx="9" cy="8.5" r="3.2" /><path d="M3 19c.6-3.2 3-5 6-5s5.4 1.8 6 5" /><circle cx="17" cy="9.5" r="2.4" /><path d="M17.5 14.2c2 .3 3.3 1.8 3.7 4" /></svg>,
  plus: () => <svg {...svg} width="16" height="16" viewBox="0 0 16 16" strokeWidth="1.8"><path d="M8 3v10M3 8h10" /></svg>,
  terminal: (color = "#55493A") => <svg {...svg} width="22" height="22" viewBox="0 0 24 24" strokeWidth="1.6" color={color}><rect x="3" y="4.5" width="18" height="15" rx="2.5" /><path d="M7.5 9.5l3 2.5-3 2.5M13 14.5h4" /></svg>,
  loop: () => <svg {...svg} width="22" height="22" viewBox="0 0 24 24" strokeWidth="1.6" color="#55493A"><path d="M4.5 12a7.5 7.5 0 0 1 12.8-5.3L19.5 9M19.5 12a7.5 7.5 0 0 1-12.8 5.3L4.5 15" /><path d="M19.5 4.5V9H15M4.5 19.5V15H9" /></svg>,
};

/** a resource's tile: the folder or file icon, or a custom resource's initial on its tint */
export function Thing({ r, big }: { r: Pick<Resource, "kind" | "name">; big?: boolean }) {
  if (r.kind === "custom") {
    const [bg, ink] = tint(r.name.toLowerCase());
    return (
      <span aria-hidden="true" className={"thing" + (big ? " big" : "")} style={{ background: bg }}>
        <span className="thing-ini" style={{ color: ink }}>{initial(r.name)}</span>
      </span>
    );
  }
  return (
    <span aria-hidden="true" className={"thing" + (big ? " big" : "")}>
      {r.kind === "folder" ? Icon.folder(big ? 26 : 17) : Icon.file(big ? 26 : 17)}
    </span>
  );
}
