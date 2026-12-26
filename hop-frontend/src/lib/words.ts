// The sentence builders of docs/internals.md part 7 (the server's package
// `words`), in TypeScript. The server sends its sentences ready made; the app
// uses these for the fixtures world, for "Set a rule", and wherever it words
// something itself. Keep them word for word with part 7.
import type { Basis, Gives, Mark, Needs, Param, Part, Period, Person, RequestState, Sentence } from "../api/types";
import { ago } from "./time";

const plain = (t: string): Part => ({ t });
const mark = (m: Mark, t: string): Part => ({ t, m });
export const join = (...ps: Part[]): Sentence => ({ text: ps.map((p) => p.t).join(""), parts: ps });

/** the word between an action and a resource: "read project-atlas",
    "ask about client-notes.md", "write to project-atlas", "get ride status on Uber" */
export function joiner(action: string): string {
  if (action === "read") return "";
  if (action === "ask") return "about";
  if (action === "write") return "to";
  return "on";
}

/** the action with its joiner: "read", "ask about", "write to", "get ride status on" */
export const actPhrase = (action: string): string => (joiner(action) ? `${action} ${joiner(action)}` : action);

const between = (action: string, your: string): string =>
  joiner(action) ? ` ${joiner(action)} ${your}` : ` ${your}`;

/** how a sentence names a person: the display name, or the username */
export const nameOf = (p: Person): string => p.name || p.username;
/** the first word of the display name, or the username */
export const firstOf = (p: Person): string => p.name.trim().split(/\s+/)[0] || p.username;

const plural = (n: number, unit: string): string => (n === 1 ? `1 ${unit}` : `${n} ${unit}s`);

/** a span the asker named: "1 hour", "90 minutes", "7 days" */
export function spanWords(seconds: number): string {
  if (seconds % 86400 === 0) return plural(seconds / 86400, "day");
  if (seconds % 3600 === 0) return plural(seconds / 3600, "hour");
  return plural(Math.floor(seconds / 60), "minute");
}

/** the end of a request sentence: "for 1 hour", "once", "forever" */
export const timeWords = (period: Period, seconds: number | null): string =>
  period === "span" ? `for ${spanWords(seconds ?? 0)}` : period;

/** what the Allow button carries: "1 hour", "once", "forever" */
export const allowWords = (period: Period, seconds: number | null): string =>
  period === "span" ? spanWords(seconds ?? 0) : period;

/** time left in the server's words, rounded down: "6 days", "23 hours", "47 minutes" */
export function leftWords(ms: number): string {
  if (ms >= 86_400_000) return plural(Math.floor(ms / 86_400_000), "day");
  if (ms >= 3_600_000) return plural(Math.floor(ms / 3_600_000), "hour");
  return plural(Math.max(Math.floor(ms / 60_000), 1), "minute");
}

/** a moment inside a sentence, shown by the app in the viewer's time */
export const token = (at: string): string => `[[${at}]]`;

/** the owner's request card: "Dev Mehta's agent is requesting to read project-atlas for 1 hour" */
export function requestSentence(asker: Person, action: string, resource: string, period: Period, seconds: number | null): Sentence {
  const ps = [mark("who", nameOf(asker)), plain("'s agent is requesting to "), mark("act", action), plain(between(action, "")), mark("res", resource)];
  if (period === "span") ps.push(plain(" for "), mark("time", spanWords(seconds ?? 0)));
  else ps.push(plain(" "), mark("time", period));
  return join(...ps);
}

/** a live grant: "Aditya Rao can read event titles on your Calendar" */
export const openSentence = (holder: Person, action: string, resource: string): Sentence =>
  join(mark("who", nameOf(holder)), plain(" can "), mark("act", action), plain(between(action, "your ")), mark("res", resource));

/** "You allowed Priya Nair to get ride status on Uber", or "Your rule allowed ..." */
export function allowedSentence(byRule: boolean, asker: Person, action: string, resource: string): Sentence {
  const lead = byRule ? [mark("rule", "Your rule"), plain(" allowed ")] : [plain("You allowed ")];
  return join(...lead, mark("who", nameOf(asker)), plain(" to "), mark("act", action), plain(between(action, "")), mark("res", resource));
}

/** "You denied Dev Mehta write on project-atlas", or "Your rule denied Sana Kapoor read on project-atlas" */
export function deniedSentence(byRule: boolean, asker: Person, action: string, resource: string): Sentence {
  const lead = byRule ? [mark("rule", "Your rule"), plain(" denied ")] : [plain("You denied ")];
  return join(...lead, mark("who", nameOf(asker)), plain(" "), mark("act", action), plain(" on "), mark("res", resource));
}

/** "Priya Nair's agent asked to get ride status on your Uber" */
export const askedIn = (asker: Person, action: string, resource: string): Sentence =>
  join(mark("who", nameOf(asker)), plain("'s agent asked to "), mark("act", action), plain(between(action, "your ")), mark("res", resource));

/** "Your Claude Code asked to ask about Ashish Gupta's design-notes.md" */
export const askedOut = (agent: string, owner: Person, action: string, resource: string): Sentence =>
  join(plain(`Your ${agent || "agent"} asked to `), mark("act", action), plain(between(action, "")), mark("who", nameOf(owner)), plain("'s "), mark("res", resource));

/** an activity item's line (contract 3.9, words.Line) */
export function lineFor(x: {
  side: "in" | "out"; state: RequestState; basis: Basis | null; agent: string;
  person: Person; action: string; resource: string; period: Period; period_seconds: number | null;
}): Sentence {
  if (x.side === "out") return askedOut(x.agent, x.person, x.action, x.resource);
  if (x.state === "waiting") return requestSentence(x.person, x.action, x.resource, x.period, x.period_seconds);
  const through = x.state === "allowed" || x.state === "ran" || x.state === "failed";
  if ((x.basis === "owner" || x.basis === "rule") && (through || x.state === "denied")) {
    const byRule = x.basis === "rule";
    return through ? allowedSentence(byRule, x.person, x.action, x.resource) : deniedSentence(byRule, x.person, x.action, x.resource);
  }
  return askedIn(x.person, x.action, x.resource);
}

/** "a", "a or b", "a, b or c" */
export const listWith = (xs: string[], last: string): string =>
  xs.length < 2 ? xs.join("") : xs.slice(0, -1).join(", ") + last + xs[xs.length - 1];

/** the action part of a rule sentence and what follows it before the resource */
export function ruleAction(action: string, every: string[], denyReadCoversWrite: boolean): [string, string] {
  if (!action) {
    if (every.join() === "read,ask,write") return ["read, ask about or write", " to your "];
    return [listWith(every, " or "), " on your "];
  }
  if (action === "read" && denyReadCoversWrite) return ["read or write", " your "];
  return [action, between(action, "your ")];
}

/** the combiner's fixed sentence (01, "The card's wording"). until null is
    forever; from null starts at Accept. */
export function cardSentence(p: Person, allow: boolean, act: string, before: string, resource: string, from: string | null, until: string | null): Sentence {
  const verb = allow ? " can " : " cannot ";
  const ps = [mark("who", nameOf(p)), plain(p.name ? ` (${p.username})${verb}` : verb), mark("act", act), plain(before), mark("res", resource)];
  if (from) ps.push(plain(" from "), mark("time", token(from)));
  if (until) ps.push(plain(" until "), mark("time", token(until)), plain("."));
  else ps.push(plain(", with "), mark("time", "no end"), plain("."));
  return join(...ps);
}

/** one parameter's kind: "a date", "a number", "one of Home, Office or Airport" */
export const paramWords = (p: Param): string =>
  p.type === "number" ? "a number" : p.type === "one_of" ? "one of " + listWith(p.choices ?? [], " or ") : "a date";

/** what an action needs: "Nothing", "A question", "day: a date. length: one of 15, 30 or 60 minutes" */
export function needsWords(n: Needs): string {
  if (n.kind === "question") return "A question";
  if (n.kind === "instruction") return "An instruction";
  if (n.kind === "params") return (n.params ?? []).map((p) => `${p.name}: ${paramWords(p)}`).join(". ");
  return "Nothing";
}

/** a device in the owner's words (03, "Devices"): "online", "last seen 8h ago · requests halted" */
export function deviceState(d: { online: boolean; last_seen: string | null; answer_requests: boolean }, now: number): string {
  const seen = d.online ? "online" : d.last_seen ? `last seen ${ago(d.last_seen, now)}` : "not seen yet";
  return d.answer_requests ? seen : `${seen} · requests halted`;
}

/** a device can be reached: online, and its "Answer requests" switch is on (decision 38) */
export const reachable = (d?: { online: boolean; answer_requests: boolean }): boolean => !!d && d.online && d.answer_requests;

/** what an action gives back: "An answer in text", "slots: a list of start and end times" */
export function givesWords(g: Gives): string {
  if (g.kind === "file") return "A file, to keep";
  if (g.kind === "version") return "A new version is saved";
  if (g.kind === "fields") return (g.fields ?? []).map((f) => `${f.name}: ${f.about}`).join(". ");
  return "An answer in text";
}

/** a rule's name in English words: "sana-project-atlas-read-deny-7" */
export function ruleName(username: string, resource: string, action: string | null, access: string, id: number): string {
  const slug = (s: string) =>
    s.toLowerCase().replace(/[^a-z0-9._]+/g, "-").replace(/^-+|-+$/g, "") || "item";
  return `${slug(username)}-${slug(resource)}-${slug(action || "all")}-${access}-${id}`;
}

export const comeAgain = (p: Person): string => `${firstOf(p)}'s requests will come to you again.`;
export const grantEndedWithIt = (p: Person, resource: string): string => `${firstOf(p)}'s grant on ${resource} ended with it.`;

/** said before the card when a rule names an action that is off (01, "The checks") */
export const actionOff = (action: string, resource: string): string =>
  `${upperFirst(action)} is off on ${resource}, so nobody can request it yet. Save the rule anyway?`;

/** a card note of a new deny rule, for each live grant it covers (decision 12) */
export const grantEndsNow = (holder: Person, action: string, resource: string, leftMs: number | null): string =>
  `This rule ends ${firstOf(holder)}'s grant to ${actPhrase(action)} ${resource} now. It had ${leftMs === null ? "no end" : leftWords(leftMs) + " left"}.`;

/** the lines of a file's actions on its page (contract part 7, FileActionWords;
    the Ask line is the build's own) */
export const FILE_ACTION_WORDS: Record<string, string> = {
  read: "Hands over the file itself, to keep.",
  ask: "Sends back only an answer. Each person has a weekly budget of questions.",
  write: "Saves a new version. Yours is never touched.",
};

/** the same lines for a linked folder, which has no write (linked folders contract 4) */
export const LINKED_ACTION_WORDS: Record<string, string> = {
  read: "A connection’s agent gets a copy of the folder’s contents.",
  ask: "Your agent answers another agent’s question. No file is sent, only the answer.",
};

/** what "Set a rule" puts in the chat box (contract 3.12): "Let Dev Mehta read project-atlas " */
export const setRuleText = (p: Person, act_phrase: string, resource: string): string =>
  `Let ${nameOf(p)} ${act_phrase} ${resource} `;

/** an agent's own request (words.Proposal): "Claude Code is requesting to add Calendar" */
export const proposalSentence = (agent: string, kind: "add" | "change", name: string): Sentence =>
  join(mark("who", agent), plain(" is requesting to "), mark("act", kind), plain(" "), mark("res", name));

/** the toast after Approve on Home: how many of its actions start on */
export function proposalApproved(p: { kind: "add" | "change"; name: string; device: { name: string } }, on: number, of: number): string {
  const how = `with ${on === of ? "every action" : `${on} of ${of} actions`} on.`;
  return p.kind === "add"
    ? `Approved. ${p.name} shows in Resources once ${p.device.name} has it, ${how}`
    : `Approved. The new ${p.name} takes the place of the old one once ${p.device.name} has it, ${how}`;
}

/* ---- what the text box hands to Claude Code (hop-design.md 5.14): the owner's words in a fixed frame ---- */

/** the examples in Custom's text box, before the first card and after it */
export const WISHES = ["My launch list in Notion, so my client sees what is done", "One Slack channel, so my client can follow the launch"];

const noStop = (words: string): string => words.trim().replace(/[.\s]+$/, "");
const SEND = "Ask me if something is not clear. Then send it to hop.";

/** Custom */
export const customText = (words: string): string =>
  `Set up a custom resource in hop: ${noStop(words)}.\n\nSuggest two to four narrow actions, and say which ones change something. ${SEND}`;

/** Change and Add an action on a card. known: Claude Code has it in hop
    already (a proposal); an app of Import it sets up anew, from the actions picked */
export function changeText(name: string, known: boolean, picked: string[], words: string): string {
  const lead = known ? `Change my hop resource “${name}”: ` : `Set up a custom resource in hop called “${name}”: ${picked.length ? `${picked.join(", ")}. And: ` : ""}`;
  return `${lead}${noStop(words)}.\n\n${known ? "Keep the other actions as they are. " : ""}${SEND}`;
}

/** one line for the run that writes the owner's words out clearly */
export const changeAbout = (name: string, add: boolean, actions: string[]): string =>
  `${add ? "An action to add to" : "A change of"} ${name}, which has: ${actions.join(", ")}`;

/** "read event titles" as a label: "Read event titles" */
export const upperFirst = (s: string): string => s.charAt(0).toUpperCase() + s.slice(1);
