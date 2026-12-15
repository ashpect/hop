// format.ts — time language. The design's rule for expiry (the "drain"):
// three channels that always agree — the ring (shape), the number, and the
// word (steady / waning / fading) — never color alone.
import type { Grant, Rule } from "../types";

export function ago(iso?: string | null): string {
  if (!iso) return "";
  const s = Math.max(0, Math.floor((Date.now() - Date.parse(iso)) / 1000));
  if (s < 5) return "just now";
  if (s < 60) return s + "s ago";
  const m = Math.floor(s / 60);
  if (m < 60) return m + "m ago";
  const h = Math.floor(m / 60);
  if (h < 48) return h + "h ago";
  const d = Math.floor(h / 24);
  if (d < 14) return d + "d ago";
  return new Date(iso).toLocaleDateString(undefined, { month: "long", day: "numeric" });
}

/** short clock time for feed columns: 12m, 1h, 2d */
export function agoShort(iso?: string | null): string {
  if (!iso) return "";
  const s = Math.max(0, Math.floor((Date.now() - Date.parse(iso)) / 1000));
  if (s < 60) return "now";
  const m = Math.floor(s / 60);
  if (m < 60) return m + "m";
  const h = Math.floor(m / 60);
  if (h < 24) return h + "h";
  return Math.floor(h / 24) + "d";
}

export const localTime = (iso?: string | null): string =>
  iso ? new Date(iso).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" }) : "";

/** natural word for a resource type inside a sentence ("reminder" → "reminders") */
export function rtPhrase(rt?: string | null): string {
  if (!rt) return "";
  return rt === "reminder" ? "reminders" : rt;
}

/** an answered request's verb in the past: "sara wrote to your notes", "sara read your calendar" */
export const actionPast = (a: string): string => (a === "write" ? "wrote to" : a);

/** "ended …" once a rule's end has passed, else "": the card's sentence
    already says the rule's span, so only the end passing is news */
export function ruleEnded(r: Rule): string {
  return r.ends_at && Date.parse(r.ends_at) <= Date.now() ? `ended ${localTime(r.ends_at)}` : "";
}

/** after this grant is revoked, an allow rule answers their next ask and the
    grant comes back (03-grants.md): it was a rule's grant, or an allow rule about
    the same person, resource and action has not ended. It errs toward yes: a
    newer deny rule would answer first */
export function ruleLetsBackIn(g: Grant, rules: Rule[]): boolean {
  return (
    g.made_by === "rule" ||
    rules.some(
      (r) =>
        r.status === "active" &&
        r.access === "allow" &&
        !ruleEnded(r) &&
        r.username === g.grantee_username &&
        r.resource_type === g.resource_type &&
        r.permission === g.permission,
    )
  );
}

/* ============ moments in the server's sentences ============ */

// The server writes each moment in a sentence as a token in UTC,
// [[2026-11-24T12:30:00Z]], and the app says it in the viewer's own time.
// Anything not in exactly that form stays plain text.
const MOMENT = /\[\[(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ)\]\]/;

/** a sentence cut at its tokens: even indexes are text, odd ones a token's moment */
export const sentenceParts = (s: string): string[] => s.split(MOMENT);

/** one moment in friendly local words: "6 PM today", "6:30 PM tomorrow",
    "Fri, Nov 27 at 10 AM", the year only when it is not this year. Never its
    own "on": the server already writes "from [[T]] on". null when the token
    names no real moment (say Feb 30) */
export function momentWords(iso: string, now = new Date()): string | null {
  const d = new Date(iso);
  if (isNaN(d.getTime()) || d.toISOString() !== iso.replace("Z", ".000Z")) return null;
  // a 12-hour clock drops ":00" ("6 PM"); a 24-hour one keeps it ("18:00", not a bare "18")
  const h12 = new Intl.DateTimeFormat(undefined, { hour: "numeric" }).resolvedOptions().hour12;
  const time = d.toLocaleTimeString(undefined, { hour: "numeric", minute: h12 && !d.getMinutes() ? undefined : "2-digit" });
  const tomorrow = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1);
  if (d.toDateString() === now.toDateString()) return `${time} today`;
  if (d.toDateString() === tomorrow.toDateString()) return `${time} tomorrow`;
  const year = d.getFullYear() === now.getFullYear() ? undefined : "numeric";
  return `${d.toLocaleDateString(undefined, { weekday: "short", day: "numeric", month: "short", year })} at ${time}`;
}

/** the app's current time for the rule conversation (overview decision 6): RFC 3339
    with the browser's own UTC offset, as 2026-11-24T18:00:00+05:30. Never
    toISOString(): its "Z" loses the offset Claude needs to read "6pm" */
export function appTime(d = new Date()): string {
  const off = -d.getTimezoneOffset(); // minutes east of UTC
  const local = new Date(d.getTime() + off * 60_000).toISOString().slice(0, 19);
  const a = Math.abs(off);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${local}${off < 0 ? "-" : "+"}${pad(Math.floor(a / 60))}:${pad(a % 60)}`;
}

/** a server sentence as plain text with each moment in local words (a toast) */
export const sentenceText = (s: string, now = new Date()): string =>
  sentenceParts(s)
    .map((p, i) => (i % 2 ? (momentWords(p, now) ?? `[[${p}]]`) : p))
    .join("");

/* ============ the drain ============ */

export type DrainState = "steady" | "waning" | "fading" | "expired" | "forever";

export interface Drain {
  state: DrainState;
  /** the word channel: steady / waning / fading (empty for forever/expired) */
  word: string;
  /** compact: "47m · waning", "6d · steady", "5 min · fading", "forever", "expired" */
  label: string;
  /** long: "6 days left", "2 hours left", "expires in 59m" */
  longLabel: string;
  /** 0..1 remaining (1 for forever, 0 for expired) */
  fraction: number;
  /** ring/track color for this state */
  color: string;
}

const COLORS: Record<DrainState, string> = {
  steady: "#3E7A52",
  waning: "#B07C1F",
  fading: "#B04E26",
  expired: "#C9BEA8",
  forever: "#3E7A52",
};

function spanLabel(ms: number, long: boolean): string {
  const m = Math.max(0, Math.round(ms / 60000));
  if (m < 1) return long ? "under a minute left" : "<1 min";
  if (m < 60) return long ? `expires in ${m}m` : m + (m < 15 ? " min" : "m");
  const h = Math.floor(m / 60);
  if (h < 48) return long ? `${h} hour${h === 1 ? "" : "s"} left` : h + "h";
  const d = Math.floor(h / 24);
  return long ? `${d} days left` : d + "d";
}

/** Compute the drain for a grant. `expiresAt` null/undefined = forever.
    `createdAt` (when known) sets the true fraction; otherwise state-typical. */
export function drain(expiresAt?: string | null, createdAt?: string | null): Drain {
  if (!expiresAt) {
    return { state: "forever", word: "", label: "forever", longLabel: "forever", fraction: 1, color: COLORS.forever };
  }
  const now = Date.now();
  const end = Date.parse(expiresAt);
  const remaining = end - now;
  if (remaining <= 0) {
    return { state: "expired", word: "", label: "expired", longLabel: "expired", fraction: 0, color: COLORS.expired };
  }
  const state: DrainState =
    remaining < 15 * 60_000 ? "fading" : remaining < 4 * 3_600_000 ? "waning" : "steady";
  let fraction: number;
  if (createdAt) {
    const total = end - Date.parse(createdAt);
    fraction = total > 0 ? Math.min(1, Math.max(0, remaining / total)) : 0.5;
  } else {
    fraction = state === "steady" ? 0.55 : state === "waning" ? 0.16 : 0.05;
  }
  const short = spanLabel(remaining, false);
  return {
    state,
    word: state,
    label: `${short} · ${state}`,
    longLabel: spanLabel(remaining, true),
    fraction,
    color: COLORS[state],
  };
}
