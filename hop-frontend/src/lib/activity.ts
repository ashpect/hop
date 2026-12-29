// Activity as pure logic (hop-design.md 6.6, 04-grants.md "What the owner
// sees"): what an exchange came to, its words, the day it sits under, the
// search, and the summary line. Every function takes `now` where the clock
// matters, so tests can fix it. Words made here are curled already.
import type { ActivityItem, StoredResult } from "../api/types";
import { clock, dayMonth } from "./time";
import { firstOf, nameOf, upperFirst } from "./words";

/** ok: it ran. wait: it waits on someone. run: allowed, on its way. stop: it did not go through */
export type Outcome = "ok" | "wait" | "run" | "stop";

export function outcome(i: Pick<ActivityItem, "state">): Outcome {
  if (i.state === "ran") return "ok";
  if (i.state === "waiting") return "wait";
  if (i.state === "allowed") return "run";
  return "stop";
}

/** what came back, in the owner's words */
export function resultWords(r: StoredResult | null): string {
  if (!r) return "";
  if (r.kind === "text") return r.text;
  if (r.kind === "version") return `A new version was saved as ${r.name}.`;
  if (r.kind === "file") return `Handed over ${r.name}.`;
  const fs = Object.entries(r.fields).map(([k, v]) => [k, v.trim() || "nothing"]);
  return fs.length === 1 && fs[0][1] !== "nothing" ? fs[0][1] : fs.map(([k, v]) => `${k}: ${v}`.replace(/\.$/, "")).join(". ");
}

/** the answer, or what the asker was told when it did not go through. Server
    words keep the straight apostrophe; <Words> curls it. */
export function preview(i: ActivityItem): string {
  switch (i.state) {
    // a reason on what ran: it was withheld
    case "ran": return i.reason && i.result?.kind === "file" ? `${i.result.name} was not handed over.` : resultWords(i.result);
    case "waiting": return "Access request not approved yet.";
    case "allowed": return i.device ? `Running on ${i.device.name}.` : "Running.";
    case "lapsed": return "Nobody answered it within 24 hours.";
  }
  return i.told ?? "Denied by the owner.";
}

/** the foot of the owner's answer: what never left, that nothing ran (or that
    hop cannot tell) with the device's reason, or why a result that ran was not
    handed over ("Taken back by the asker.") */
export function foot(i: ActivityItem): string {
  if (i.side === "out") return "";
  const o = outcome(i);
  if (o === "stop" || o === "wait") {
    // the device says "this device" from where it stands, and this page is read on any
    const why = i.detail?.replace(/\bthis (device|Mac)\b/gi, (t) => i.device?.name || `${t[0]}he device`);
    if (i.may_have_run) return `hop cannot tell whether it ran. Nothing went back.${why ? ` ${why}` : ""}`;
    return why ? `Nothing went back. ${why}` : "Nothing ran and nothing went back."; // with a reason, a box may have run and failed
  }
  if (o !== "ok") return "";
  const never = i.action === "ask" ? "The file itself never left." : "";
  return [i.told ?? "", never].filter(Boolean).join(" ");
}

/** over the question: "Ashish’s agent asked", "Your Claude Code asked" */
export const askedBy = (i: ActivityItem): string =>
  i.side === "out" ? `Your ${i.agent || "agent"} asked` : `${firstOf(i.person)}’s agent asked`;

/** over the answer: "Your client-notes.md answered", "Ashish’s design-notes.md answered", "Did not go through",
    or "No answer came back" for a run that may have gone through */
export function answeredBy(i: ActivityItem): string {
  const o = outcome(i);
  if (o === "run") return "Not answered yet";
  if (o !== "ok") return i.may_have_run ? "No answer came back" : "Did not go through";
  return i.side === "out" ? `${firstOf(i.person)}’s ${i.resource.name} answered` : `Your ${i.resource.name} answered`;
}

const ordinal = (n: number): string => {
  const t = n % 100, u = n % 10;
  return n + (t >= 11 && t <= 13 ? "th" : u === 1 ? "st" : u === 2 ? "nd" : u === 3 ? "rd" : "th");
};

/** "4th of 10 questions this week" (02-resources.md, "Actions") */
export const questionNo = (n: number, budget: number): string => `${ordinal(n)} of ${budget} questions this week`;

/** the plain line under a request that carries nothing: "Get ride status. No question with it." */
export const noQuestion = (action: string): string => `${upperFirst(action)}. No question with it.`;

const sameDay = (a: Date, b: Date) => a.toDateString() === b.toDateString();

/** the day an exchange sits under: "Today · Thursday 10 Dec", "Yesterday · …", "Tuesday 8 Dec" */
export function dayLabel(at: string, now: number): string {
  const d = new Date(at);
  const date = d.toLocaleDateString(undefined, { weekday: "long", day: "numeric", month: "short" });
  const today = new Date(now);
  if (sameDay(d, today)) return `Today · ${date}`;
  if (sameDay(d, new Date(today.getFullYear(), today.getMonth(), today.getDate() - 1))) return `Yesterday · ${date}`;
  return date;
}

/** when, in a page's head: "Today, 4:47 PM", "Yesterday, 6:15 PM", "8 Dec, 10:20 AM" */
export function dayAndClock(at: string, now: number): string {
  const d = new Date(at), today = new Date(now);
  const day = sameDay(d, today) ? "Today"
    : sameDay(d, new Date(today.getFullYear(), today.getMonth(), today.getDate() - 1)) ? "Yesterday" : dayMonth(at);
  return `${day}, ${clock(at)}`;
}

/** who a row is about: the person who asked, or the owner's own agent */
export const rowWho = (i: ActivityItem): string => (i.side === "out" ? `Your ${i.agent || "agent"}` : nameOf(i.person));

/** what a row is about: "client-notes.md · Ask", "Ashish Gupta’s design-notes.md · Ask" */
export const rowWhat = (i: ActivityItem): string =>
  `${i.side === "out" ? `${nameOf(i.person)}’s ` : ""}${i.resource.name} · ${upperFirst(i.action)}`;

/** search looks at people, resources and words: who, the resource, the action, what was asked and answered, the time */
export function itemMatches(i: ActivityItem, q: string, now: number): boolean {
  const needle = q.trim().toLowerCase().replace(/’/g, "'");
  if (!needle) return true;
  const hay = [
    i.person.name, i.person.username, i.agent, i.resource.name, i.action,
    i.inputs.question ?? "", i.inputs.instruction ?? "", ...Object.values(i.inputs.params ?? {}),
    preview(i), clock(i.created_at), dayLabel(i.created_at, now),
  ];
  return hay.join(" ").toLowerCase().includes(needle);
}

/** the line under the heading: "Today, 4 answered, 2 did not go through and 1 got no answer." */
export function activitySummary(items: ActivityItem[], now: number): string {
  const today = items.filter((i) => sameDay(new Date(i.created_at), new Date(now)));
  const answered = today.filter((i) => outcome(i) === "ok").length;
  const unsure = today.filter((i) => outcome(i) === "stop" && i.may_have_run).length;
  const not = today.filter((i) => outcome(i) === "stop" || outcome(i) === "wait").length - unsure;
  const parts = [answered ? `${answered} answered` : "", not ? `${not} did not go through` : "", unsure ? `${unsure} got no answer` : ""].filter(Boolean);
  return parts.length ? `Today, ${new Intl.ListFormat("en-GB").format(parts)}.` : "Nothing today yet.";
}

/** a short time for a narrow column: "now", "5m", "3h", "2d" */
export function agoShort(at: string, now: number): string {
  const m = Math.floor(Math.max(0, now - Date.parse(at)) / 60_000);
  if (m < 1) return "now";
  if (m < 60) return `${m}m`;
  if (m < 24 * 60) return `${Math.floor(m / 60)}h`;
  return `${Math.floor(m / (24 * 60))}d`;
}

/** the status word of a line in a person's Hops, and its tone */
export function hopStatus(i: ActivityItem): [string, Outcome] {
  const o = outcome(i);
  if (o === "ok") return ["answered", o];
  if (o === "run") return ["running", o];
  if (o === "wait") return [i.side === "in" ? "waiting on you" : `waiting on ${firstOf(i.person)}`, o];
  return [i.may_have_run ? "no answer" : "did not go through", o];
}
