// An agent's own request on Home, "From your agents" (custom resources
// contract 7.3, design: Home): the agent's square mark, the server's
// sentence, the device and when, then Approve and Review. Approve adds it with
// what its card has picked at first (lib/card.ts), so an action that changes
// something starts switched off, less what the owner crossed out on that card
// or on the one it came from by Change. With nothing picked there is only
// Review, where the owner picks. As the canvas has it, no Deny here: the x is on the card.
import { Link } from "react-router-dom";
import type { ProposalCard } from "../api/types";
import { firstPicks } from "../lib/card";
import { flips, proposalBox, useBox } from "../lib/claudeBox";
import { useApprove, useProposal, useResources } from "../lib/queries";
import { ago } from "../lib/time";
import { AgentMark } from "./marks";
import { MainButton } from "./parts";
import { Sentence } from "./Sentence";

export function AgentCard({ p, now }: { p: ProposalCard; now: number }) {
  const approve = useApprove();
  const full = useProposal(p.id).data;
  const resources = useResources().data?.resources;
  const own = flips(useBox(proposalBox(p)), p.id);
  const on = full && (full.kind === "add" || resources) ? firstPicks(full, resources?.find((r) => r.id === full.resource?.id)).filter((a) => own[a] ?? true) : null;
  const what = `${p.agent}’s request to ${p.kind} ${p.name}`;
  return (
    <div className="req">
      <div className="req-top">
        <AgentMark name={p.agent} />
        <div style={{ minWidth: 0 }}>
          <div className="sentence"><Sentence s={p.sentence} /></div>
          <div className="req-meta">{p.device.name} · {ago(p.created_at, now)}</div>
        </div>
      </div>
      <div className="req-row">
        {on?.length !== 0 && (
          <MainButton aria-label={`Approve ${what}`} disabled={!on || approve.isPending} onClick={() => approve.mutate({ id: p.id, on: on! })}>
            Approve
          </MainButton>
        )}
        <Link className="btn btn-second" aria-label={`Review ${what}`} to={`/proposals/${p.id}`}>Review</Link>
      </div>
    </div>
  );
}
