// How the owner answers a proposal on its card (hop-design.md 5.13). Add
// approves it with the actions picked, and the card stays until the resource
// shows. The x reads "Rejected", with "Undo", and the deny is sent only when
// the time for Undo ends, or at once when the page is left. Undo sends nothing.
import { useEffect } from "react";
import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { api } from "../api";
import { errorText } from "../api/http";
import type { Proposal, ProposalCard, ResourcesResponse } from "../api/types";
import { toast } from "../components/Toast";
import { justAdded } from "./card";
import { proposalBox } from "./claudeBox";
import { useKept } from "./queries";

const APPROVED = ["approved"], REJECTED = ["rejected"];

const NONE: ProposalCard[] = [];
/** the proposals the owner added here: they no longer wait, and may not be in Resources yet */
export const useApproved = (): ProposalCard[] => useKept(APPROVED, NONE);

/** this Mac's client hears of an answer a few seconds later: one more look at the apps then */
const lookLater = (qc: QueryClient) => setTimeout(() => void qc.invalidateQueries({ queryKey: ["apps"] }), 4000);

export async function approve(qc: QueryClient, p: ProposalCard, on: string[]): Promise<void> {
  await api.decideProposal(p.id, "approve", on);
  qc.setQueryData<ProposalCard[]>(APPROVED, (list = NONE) => [...list.filter((x) => proposalBox(x) !== proposalBox(p)), p]);
  lookLater(qc);
  await qc.invalidateQueries();
}

export const UNDO = 6000;

type Rejected = Record<string, "undo" | "sent" | undefined>;
const NOBODY: Rejected = {};
/** the proposals rejected here: Undo still works, or the deny is sent */
export const useRejected = (): Rejected => useKept(REJECTED, NOBODY);
const mark = (qc: QueryClient, id: string, at?: "undo" | "sent") => qc.setQueryData<Rejected>(REJECTED, (x) => ({ ...x, [id]: at }));

/** the denies that wait for Undo, each with what sends it now */
const going = new Map<string, { timer: ReturnType<typeof setTimeout>; send: () => void }>();
function stop(id: string): void {
  clearTimeout(going.get(id)?.timer);
  going.delete(id);
}

export function reject(qc: QueryClient, id: string): void {
  const send = () => {
    stop(id);
    mark(qc, id, "sent");
    api.decideProposal(id, "deny")
      .catch((e) => {
        mark(qc, id); // the card is back
        toast(errorText(e), "err");
      })
      .finally(() => {
        void qc.invalidateQueries();
        lookLater(qc);
      });
  };
  going.set(id, { timer: setTimeout(send, UNDO), send });
  mark(qc, id, "undo");
}

export function undoReject(qc: QueryClient, id: string): void {
  stop(id);
  mark(qc, id);
}

/** the page is left: what waits for Undo is sent, and what shows in Resources by now, or never will, is let go */
export function leave(qc: QueryClient): void {
  for (const g of [...going.values()]) g.send();
  const there = qc.getQueryData<ResourcesResponse>(["resources"])?.resources ?? [];
  qc.setQueryData<ProposalCard[]>(APPROVED, (list) => list?.filter((p) =>
    !there.some((r) => r.setup?.proposal_id === p.id) && justAdded(qc.getQueryData<Proposal>(["proposal", p.id]), Date.now())));
}

/** on each page with proposals to answer. A window that is closed is left too (pagehide) */
export function useLeaving(): void {
  const qc = useQueryClient();
  useEffect(() => {
    const gone = () => leave(qc);
    window.addEventListener("pagehide", gone);
    return () => {
      window.removeEventListener("pagehide", gone);
      gone();
    };
  }, [qc]);
}
