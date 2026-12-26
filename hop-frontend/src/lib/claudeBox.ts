// The text box that hands a text to Claude Code (hop-design.md 5.14), as
// steps: write, busy (written out clearly), ready (handed over), waits. One
// component draws it (src/ui/ClaudeBox.tsx), for Custom and inside each card.
// Its state is kept beside the server's answers, so leaving the page
// and coming back keeps the text and the waiting.
import { useCallback, useEffect, useSyncExternalStore } from "react";
import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { api } from "../api";
import { errorText } from "../api/http";
import type { IntegrationsResponse, ProposalCard } from "../api/types";
import { isOfApp, type CardAction } from "./card";
import { useWaiting } from "./queries";

export interface Box {
  open: boolean;    // inside a card: Change or Add an action was pressed
  add: boolean;     // it was Add an action
  at: "write" | "busy" | "ready" | "waits";
  text: string;     // the owner's words
  prompt: string;   // what Claude Code gets
  copied: boolean;
  problem: string;
  seen: string[];   // the proposals there were when the waiting began
  changed: string;  // the proposal that came from this card's box
  own: Record<string, boolean>; // the chips the owner flipped,
  of: string;       // and on which draft (flips, below)
  came: string[];   // Custom's: the boxes of the proposals that came from it
}
const EMPTY: Box = { open: false, add: false, at: "write", text: "", prompt: "", copied: false, problem: "", seen: [], changed: "", own: {}, of: "", came: [] };

/** a text longer than this does not fit the link that opens Claude Code */
export const FITS = 500;
/** as many lines as the text takes in the box, at most 12 */
export const rowsOf = (text: string): number => Math.min(12, text.split("\n").reduce((n, l) => n + Math.max(1, Math.ceil(l.length / 88)), 0));
/** how long "Copied" shows before the box goes on to wait by itself */
export const COPIED = 1600;

/** whose box it is: Custom's, an app's of Import, or that of a proposal's
    card, which a newer proposal of the same resource keeps */
export const CUSTOM = "custom";
export const appBox = (name: string): string => `app ${name.toLowerCase()}`;
export const proposalBox = (p: ProposalCard): string => `${p.device.id} ${p.key ?? p.id}`;

/** read at once, not through a query: a tick late, the cursor jumps to the end
    of the text while the owner types in the middle of it */
export function useBox(id: string): Box {
  const qc = useQueryClient();
  const get = () => boxOf(qc, id);
  return useSyncExternalStore(useCallback((f: () => void) => qc.getQueryCache().subscribe(f), [qc]), get, get);
}
export const boxOf = (qc: QueryClient, id: string): Box => qc.getQueryData<Box>(["box", id]) ?? EMPTY;
export const setBox = (qc: QueryClient, id: string, o: Partial<Box>): void => void qc.setQueryData<Box>(["box", id], { ...boxOf(qc, id), ...o });

/** the chips the owner flipped on a draft (a proposal's id, or an app's). Those
    of the card whose Change brought this one hold too, but for a pick of an
    action that changes something: under the old name it may do something else
    now, so the owner picks it again. actions: those of this draft */
export function flips(b: Box, draft: string, actions: Pick<CardAction, "name" | "warn">[] = []): Record<string, boolean> {
  if (b.of === draft) return b.own;
  if (b.changed !== draft) return {};
  return Object.fromEntries(Object.entries(b.own).filter(([name, is]) => !is || actions.some((a) => a.name === name && !a.warn)));
}

/** Continue: the words written out by Claude Code on this Mac (door), then the
    frame around them; with no door the words as they are */
export async function writeOut(qc: QueryClient, id: string, door: boolean, about: string, frame: (words: string) => string): Promise<void> {
  const words = boxOf(qc, id).text.trim();
  let clear = words;
  if (door) {
    setBox(qc, id, { at: "busy" });
    try {
      clear = (await api.clearWords(words, about)).words || words;
    } catch {
      // the owner's own words do as well, and they read them before anything is sent
    }
    if (boxOf(qc, id).at !== "busy") return;
  }
  setBox(qc, id, { at: "ready", prompt: frame(clear), copied: false, problem: "" });
}

/** Open Claude Code: with the text typed in. It waits at once, and is back with the reason when nothing opened */
export async function openClaude(qc: QueryClient, id: string, seen: string[]): Promise<void> {
  setBox(qc, id, { at: "waits", seen, problem: "" });
  try {
    await api.openClaude(boxOf(qc, id).prompt);
  } catch (e) {
    if (boxOf(qc, id).at === "waits") setBox(qc, id, { at: "ready", problem: errorText(e) });
  }
}

/** Copy the text, then on to wait by itself */
export async function copyText(qc: QueryClient, id: string, seen: string[]): Promise<void> {
  try {
    await navigator.clipboard.writeText(boxOf(qc, id).prompt);
  } catch {
    return setBox(qc, id, { problem: "Copy it by hand: select the text above." });
  }
  setBox(qc, id, { copied: true, problem: "" });
  setTimeout(() => {
    const b = boxOf(qc, id);
    if (b.copied && b.at === "ready") setBox(qc, id, { at: "waits", seen });
  }, COPIED);
}

/** a proposal that was not there before ends the waiting it answers: that of
    its own card, of the app's card in Import, else Custom's. An app that hop is
    adding has a proposal of its own for a moment, which answers nobody */
export function arrived(qc: QueryClient, proposals: ProposalCard[]): void {
  const adding = qc.getQueryData<IntegrationsResponse>(["apps"])?.integrations.filter((i) => i.state === "adding") ?? [];
  for (const p of proposals) {
    if (adding.some((i) => isOfApp(p, i.name))) continue;
    const id = [proposalBox(p), ...(isOfApp(p, p.name) ? [appBox(p.name)] : []), CUSTOM].find((x) => {
      const b = boxOf(qc, x);
      return b.at === "waits" && !b.seen.includes(p.id);
    });
    if (!id) continue;
    const { own, came } = boxOf(qc, id);
    setBox(qc, id, id === CUSTOM ? { ...EMPTY, came: [...came, proposalBox(p)] } : EMPTY);
    if (id !== CUSTOM) setBox(qc, proposalBox(p), { ...EMPTY, own, changed: p.id });
  }
}

/** on every page: a proposal may come while the owner is on another one */
export function useArrivals(): void {
  const qc = useQueryClient();
  const proposals = useWaiting().data?.proposals;
  useEffect(() => {
    if (proposals) arrived(qc, proposals);
  }, [qc, proposals]);
}
