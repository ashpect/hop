// A mark's colours (hop-design.md 4.4 and 9).
// The sample world's people and the canvas's apps keep their tints
// (hop-design.md 9); anyone and anything else gets one of the same five, fixed
// by the name.
const TINTS: [string, string][] = [
  ["#E4D3B8", "#6B5636"], ["#D9E2D2", "#47603F"], ["#DCD9E4", "#55506B"], ["#E9E0CE", "#6B5636"], ["#E7D6D2", "#7A4B40"],
];
const KNOWN: Record<string, number> = { aditya: 0, maya: 0, ashish: 1, dev: 2, priya: 3, sana: 4,
  "google calendar": 4, "google drive": 1, notion: 3, slack: 2 };

export function tint(key: string): [string, string] {
  if (key in KNOWN) return TINTS[KNOWN[key]];
  let h = 0;
  for (const c of key) h = (h * 31 + c.charCodeAt(0)) >>> 0;
  return TINTS[h % TINTS.length];
}

export const initial = (s: string): string => ([...s.trim()][0] ?? "?").toUpperCase();
