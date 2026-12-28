// Time in the app's words: moments inside the server's sentences, time left
// with its pie, and "asked 2m ago". Every function takes `now` so tests can
// fix the clock.

/* ---- moments in the server's sentences ---- */

// The server writes each moment in a sentence as a token in UTC,
// [[2026-11-24T12:30:00Z]], and the app says it in the viewer's own time.
// Anything not in exactly that form stays plain text.
const MOMENT = /\[\[(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ)\]\]/;

/** a text cut at its tokens: even indexes are text, odd ones a token's moment */
export const sentenceParts = (s: string): string[] => s.split(MOMENT);

/** one moment in friendly local words: "6 PM today", "6:30 PM tomorrow",
    "Fri, Nov 27 at 10 AM", the year only when it is not this year. null when
    the token names no real moment (say Feb 30) */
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

/** a text with each [[moment]] in local words, for a toast or a plain line */
export const plainText = (s: string, now = new Date()): string =>
  sentenceParts(s)
    .map((p, i) => (i % 2 ? (momentWords(p, now) ?? `[[${p}]]`) : p))
    .join("")
    .replace(/'/g, "’");

/** the full local date, for a hover title */
export const localTime = (iso?: string | null): string =>
  iso ? new Date(iso).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" }) : "";

/** the app's current time for the rule conversation (decision 6): RFC 3339
    with the browser's own UTC offset, as 2026-11-24T18:00:00+05:30 */
export function appTime(d = new Date()): string {
  const off = -d.getTimezoneOffset(); // minutes east of UTC
  const local = new Date(d.getTime() + off * 60_000).toISOString().slice(0, 19);
  const a = Math.abs(off);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${local}${off < 0 ? "-" : "+"}${pad(Math.floor(a / 60))}:${pad(a % 60)}`;
}

/** a moment as the server writes it: RFC 3339 in UTC, whole seconds */
export const iso = (ms: number): string => new Date(Math.floor(ms / 1000) * 1000).toISOString().replace(".000Z", "Z");

/* ---- time left (hop-design.md 3.2 and 4.4: "47m remaining", a 12px pie) ---- */

const MIN = 60_000;
const HOUR = 60 * MIN;
const DAY = 24 * HOUR;

/** time left as the app writes it: "47m", "23h", "6 days", each to the
    nearest unit, so a grant of 1 hour reads "1h" when it is made */
export function leftShort(ms: number): string {
  const m = Math.round(ms / MIN);
  if (m < 60) return `${Math.max(1, m)}m`;
  const h = Math.round(ms / HOUR);
  if (h < 24) return `${h}h`;
  const d = Math.round(ms / DAY);
  return d === 1 ? "1 day" : `${d} days`;
}

/** "47m remaining", or "forever" for a grant with no end (hop-design.md 11.1) */
export function remaining(endsAt: string | null, now: number): string {
  if (!endsAt) return "forever";
  return `${leftShort(Math.max(0, Date.parse(endsAt) - now))} remaining`;
}

/** what a grant has left: "47m remaining", "forever", or "once" for a grant
    of one run that is not used yet */
export const timeLeft = (g: { period: string; ends_at: string | null }, now: number): string =>
  g.period === "once" ? "once" : remaining(g.ends_at, now);

/** the pie's CSS background: the filled share is the time left. Amber under
    an hour, green otherwise. null for forever, which shows only its word */
export function pie(createdAt: string, endsAt: string | null, now: number): string | null {
  if (!endsAt) return null;
  const end = Date.parse(endsAt);
  const left = Math.max(0, end - now);
  const total = end - Date.parse(createdAt);
  const pct = total > 0 ? Math.min(100, Math.round((left / total) * 100)) : 0;
  return left < HOUR
    ? `conic-gradient(#B07C1F ${pct}%, #F2E7CC 0)`
    : `conic-gradient(#3E7A52 ${pct}%, #D9E4D4 0)`;
}

/** a live grant: not ended by its time yet */
export const isLive = (endsAt: string | null, now: number): boolean => !endsAt || Date.parse(endsAt) > now;

/* ---- when something happened ---- */

/** "just now", "2m ago", "8h ago", "yesterday", "3 days ago", then the date */
export function ago(at: string | null, now: number): string {
  if (!at) return "";
  const ms = Math.max(0, now - Date.parse(at));
  if (ms < MIN) return "just now";
  if (ms < HOUR) return `${Math.floor(ms / MIN)}m ago`;
  if (ms < DAY) return `${Math.floor(ms / HOUR)}h ago`;
  if (ms < 2 * DAY) return "yesterday";
  if (ms < 14 * DAY) return `${Math.floor(ms / DAY)} days ago`;
  return dayMonth(at);
}

/** ago() written out, for a sentence: "5 minutes ago", "2 hours ago" */
export const agoLong = (at: string, now: number): string =>
  ago(at, now).replace(/^(\d+)([mh]) ago$/, (_, n, unit) => `${n} ${unit === "m" ? "minute" : "hour"}${n === "1" ? "" : "s"} ago`);

/** the day something began: "today", "yesterday", "3 days ago", then the date */
export function dayAgo(at: string, now: number): string {
  const day = (ms: number) => new Date(ms).setHours(0, 0, 0, 0);
  const n = Math.round((day(now) - day(Date.parse(at))) / DAY);
  return n < 1 ? "today" : n === 1 ? "yesterday" : n < 14 ? `${n} days ago` : dayMonth(at);
}

/** "5:02 PM" in the viewer's own clock */
export const clock = (at: string): string =>
  new Date(at).toLocaleTimeString(undefined, { hour: "numeric", minute: "2-digit" });

/** "6 Dec" */
export const dayMonth = (at: string): string =>
  new Date(at).toLocaleDateString(undefined, { day: "numeric", month: "short" });

/** the meta of a past event: the clock time today, "yesterday", else the date */
export function when(at: string, now: number): string {
  const d = new Date(at);
  const today = new Date(now);
  if (d.toDateString() === today.toDateString()) return now - d.getTime() < MIN ? "just now" : clock(at);
  const yesterday = new Date(today.getFullYear(), today.getMonth(), today.getDate() - 1);
  if (d.toDateString() === yesterday.toDateString()) return "yesterday";
  return dayMonth(at);
}

/** "Good evening" by the viewer's own clock */
export function greeting(now: number): string {
  const h = new Date(now).getHours();
  return h < 5 ? "Good evening" : h < 12 ? "Good morning" : h < 17 ? "Good afternoon" : "Good evening";
}
