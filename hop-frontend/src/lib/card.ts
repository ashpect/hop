// The resource card (hop-design.md 5.13) as pure logic: one model for every
// card, whoever wrote its actions. Two adapters fill it: an app of this Mac's
// Claude Code (Import), and an agent's proposal. src/ui/ResourceCard.tsx draws it.
import type { ActionDraft, Integration, IntegrationField, Proposal, ProposalCard, Resource } from "../api/types";
import { ago } from "./time";
import { givesWords, upperFirst } from "./words";

export type CardState =
  | "unknown"  // nothing ready: Suggest actions
  | "looking"  // Claude Code drafts them
  | "pick"     // chips, and the button that counts
  | "adding"
  | "added"
  | "waits"    // on Home
  | "rejected"
  | "answered"; // nothing to do here any more: its name and its actions to read

export interface CardAction { name: string; does: string; prompt: string; picked: boolean; asks: boolean; warn: string; changed?: string[] }
export interface Card {
  name: string;
  state: CardState;
  sub: string;
  problem?: boolean;  // sub says what went wrong
  actions: CardAction[];
  field?: IntegrationField;
  byAgent?: boolean;  // an agent wrote it: What it does is open at first
  known?: boolean;    // hop has it as a proposal: Change names it as a resource of hop
  open?: string;      // added: the page of the resource
  notes?: string[];   // while it waits: what a change ends and what stays, or the name an add gets
}

/** where the owner connects an app to their Claude Code */
export const CONNECTORS = "https://claude.ai/customize/connectors";

export const ADDING = "About half a minute. You can leave this page.";
export const LOOKING = "Your Claude Code is looking at what fits";

const action = (a: ActionDraft, app: string, picked: boolean, asks = false): CardAction => ({
  name: a.name, does: a.does || givesWords(a.gives), prompt: a.prompt, picked, asks,
  warn: a.changes ? `With “${upperFirst(a.name)}”, people you allow can ${a.effect || `change something in ${app}`}.` : "",
});

/** "Find a free slot, read event titles": what an added resource has on */
const onNames = (r?: Resource): string => (r ? upperFirst(r.actions.filter((a) => a.on).map((a) => a.name).join(", ")) || "Every action is off" : "");
const pageOf = (r?: Resource) => r && `/resources/${r.id}`;

/** an app Claude Code uses; r: its resource, once added */
export function fromApp(i: Integration, r?: Resource): Card {
  const c = {
    name: i.name, field: i.field, byAgent: i.by === "claude", problem: !!i.problem,
    actions: (i.actions ?? []).map((a) => action(a, i.name, a.picked, a.asks)),
  };
  switch (i.state) {
    case "unknown": return { ...c, state: "unknown", sub: i.problem ?? "hop has nothing ready for it yet" };
    case "looking": return { ...c, state: "looking", sub: LOOKING };
    case "adding": return { ...c, state: "adding", sub: ADDING };
    case "waiting": return { ...c, state: "waits", sub: "It waits on Home." };
    // "Google Calendar (2)" when another resource had the app's name first. One
    // Claude Code set up on the app can have any name: then this is still the app's card
    case "added": return { ...c, name: r?.name.startsWith(`${i.name} (`) && /^\d+\)$/.test(r.name.slice(i.name.length + 2)) ? r.name : i.name, state: "added", sub: i.problem ?? onNames(r), open: pageOf(r) };
    default: return { ...c, state: "pick", sub: i.problem ?? (i.by === "claude" ? "Suggested by your Claude Code" : "Ready to add") };
  }
}

/** what is picked at first on a proposal, which Approve on Home sends: a kept
    action as its switch is now, a new one unless it changes something. A kept
    one that changes something only from now on is as good as new, and so is one
    that starts anew, as it calls something else. What the owner switched off
    stays off, whatever the change makes of it */
export const firstPicks = (p: Pick<Proposal, "actions">, live?: Resource): string[] =>
  p.actions.filter((a) => {
    const on = live?.actions.find((x) => x.name === a.name)?.on;
    const did = !a.anew && live?.setup?.actions.some((x) => x.name === a.name && x.changes);
    return a.changes ? did && on : on ?? true;
  }).map((a) => a.name);

/** where a proposal's card comes from. changed: it came from Change on a card */
export const proposedBy = (p: Pick<ProposalCard, "agent" | "kind" | "server_words" | "created_at">, changed: boolean, now: number): string =>
  changed ? `Changed by ${p.agent}, ${ago(p.created_at, now)}`
  : `${p.server_words ? `From ${p.server_words}. ` : ""}${p.kind === "add" ? "Proposed" : "Change proposed"} by ${p.agent}, ${ago(p.created_at, now)}`;

/** added so lately that its device may still be setting it up. One not read again yet was added just now */
export const justAdded = (p: Pick<Proposal, "decided_at"> | undefined, now: number): boolean =>
  !p?.decided_at || now - Date.parse(p.decided_at) < 120_000;

/** an agent's proposal. approved: the owner added it here, and then its
    resource shows once its device has it, or never: when a newer one of the
    same resource came first, or the device is gone */
export function fromProposal(p: Proposal, o: { now: number; resources?: Resource[]; online: boolean; changed?: boolean; approved?: boolean; rejected?: boolean }): Card {
  const picks = firstPicks(p, o.resources?.find((r) => r.id === p.resource?.id));
  const c = { name: p.name, byAgent: true, known: true, actions: p.actions.map((a) => ({ ...action(a, p.server_words, picks.includes(a.name)), changed: a.changed })) };
  if (o.rejected || p.state === "denied") return { ...c, state: "rejected", sub: "Rejected" };
  if (o.approved) {
    const r = o.resources?.find((x) => x.setup?.proposal_id === p.id);
    if (r) return { ...c, name: r.name, state: "added", sub: onNames(r), open: pageOf(r) };
    if (!o.online) return { ...c, state: "added", sub: `It shows in Resources once ${p.device.name} is back.` };
    if (justAdded(p, o.now)) return { ...c, state: "adding", sub: ADDING };
  }
  if (p.state === "waiting") return { ...c, state: "pick", notes: p.notes, sub: proposedBy(p, !!o.changed, o.now) };
  return { ...c, state: "answered", sub: p.state === "approved" ? "Approved." : p.state === "replaced" ? `A newer one from ${p.agent} took its place.` : "Its device was removed." };
}

const same = (a: string, b: string): boolean => a.toLowerCase() === b.toLowerCase();

/** a proposal on an app with the app's own name stands in its Import card's
    place. A "Launch list" on Notion is Custom, not the Notion card. */
export const isOfApp = (p: ProposalCard, app: string): boolean => same(p.name, app) && same(p.server_words ?? "", app);

/** the card as the owner has it now. own: the chips they flipped; typed: what
    they typed in the field. missing: why Add cannot go yet */
export function cardNow(c: Card, own: Record<string, boolean>, typed: string | null) {
  const on = c.actions.filter((a) => own[a.name] ?? a.picked);
  const asks = !!c.field && on.some((a) => a.asks);
  const value = typed ?? c.field?.value ?? "";
  return {
    on: on.map((a) => a.name), asks, value, missing: asks && !value.trim() ? c.field!.missing : "",
    warn: on.map((a) => a.warn).filter(Boolean).join(" "),
  };
}

/** the main button: "Add 2 actions" */
export const addWords = (n: number): string => `Add ${n} ${n === 1 ? "action" : "actions"}`;
