// Rules as pure logic (hop-design.md 6.5, 01-policy-addition.md): which rules
// still answer, what each did, how long each has, what ends soon, and the
// sentences "Set a rule" and Edit put into the chat box (contract 3.12).
import type { Conversation, Person, Rule } from "../api/types";
import { dayMonth, momentWords, plainText, remaining } from "./time";
import { nameOf } from "./words";

/** a rule that still answers: not revoked, its end not passed, and its
    resource still there (a rule about a resource that went away stays as
    history and answers nothing, 02 open point 4) */
export const isActive = (r: Rule): boolean => r.status === "active" && !r.ended && !r.resource.gone;

const n = (k: number, one: string) => `${k} ${one}${k === 1 ? "" : "s"}`;

/** what a rule has done: "answered 1 request", "refused 2 requests", "made 1 grant", "no requests yet" */
export function ruleDid(r: Rule): string {
  const k = r.access === "allow" ? r.answered : r.refused;
  if (k) return `${r.access === "allow" ? "answered" : "refused"} ${n(k, "request")}`;
  return r.grants_made ? `made ${n(r.grants_made, "grant")}` : "no requests yet";
}

/** how long a rule that still answers has: "47m remaining", "forever", "starts 9 PM today" */
export function ruleLeft(r: Rule, now: number): string {
  if (Date.parse(r.starts_at) > now) return `starts ${momentWords(r.starts_at, new Date(now)) ?? dayMonth(r.starts_at)}`;
  return remaining(r.ends_at, now);
}

/** how a rule that no longer answers ended: "revoked on 30 Nov", "ran out on 5 Dec", "its resource is gone" */
export const ruleEnded = (r: Rule): string =>
  r.revoked_at
    ? `revoked on ${dayMonth(r.revoked_at)}`
    : r.resource.gone && !r.ended
      ? "its resource is gone"
      : `ran out on ${dayMonth(r.ends_at ?? r.created_at)}`;

/** the rules that no longer answer, the one that stopped last first */
export const endedFirst = (rules: Rule[]): Rule[] =>
  rules.filter((r) => !isActive(r)).sort((a, b) => (b.revoked_at ?? b.ends_at ?? "").localeCompare(a.revoked_at ?? a.ends_at ?? ""));

/** the active rules with an end within a week, soonest first, at most three */
export function endsSoon(rules: Rule[], now: number): Rule[] {
  const week = now + 7 * 86_400_000;
  return rules
    .filter((r) => isActive(r) && r.ends_at && Date.parse(r.ends_at) <= week)
    .sort((a, b) => a.ends_at!.localeCompare(b.ends_at!))
    .slice(0, 3);
}

/** what Edit on a saved rule puts into the chat box: "Change this rule: <its
    sentence as shown>", the username with its @, so a copied name asks nothing */
export const changeText = (r: Rule): string =>
  `Change this rule: ${plainText(r.sentence.text).replace(`(${r.person.username})`, `(@${r.person.username})`)}`;

/** what Edit on a saved rule hands the rule screen: that sentence, and the
    rule, which the card that follows replaces (04 open point 5) */
export const editState = (r: Rule) => ({ say: changeText(r), replaces: r.id });

/** what "Set a rule" on a person's page puts into the chat box: "Let Ashish Gupta " */
export const letText = (p: Person): string => `Let ${nameOf(p)} `;

/** the line hop wrote after Accept (01, "After Accept") */
export const doneText = (c: Conversation | null): string =>
  [...(c?.messages ?? [])].reverse().find((m) => m.kind === "done")?.text ?? "";

/** the card Accept and Edit act on, if one shows */
export const showingCard = (c: Conversation | null) => c?.messages.map((m) => m.card).find((x) => x?.showing) ?? null;

/** the rules saved since `before` was read: "It finds the new rule by comparing the rules list before and after" (contract 3.10) */
export const newRuleIds = (before: number[], after: Rule[]): number[] =>
  after.filter((r) => !before.includes(r.id)).map((r) => r.id);
