// An agent's own request in Requests, "From your agents" (custom resources
// contract 7.3, design: Approvals): the agent's square mark, the server's
// sentence, the device and when, then Approve and Review. As the canvas has
// it, no Deny here: Deny is on the request's page. Approving makes it leave.
import { Link } from "react-router-dom";
import type { ProposalCard } from "../api/types";
import { useDecideProposal } from "../lib/queries";
import { ago } from "../lib/time";
import { AgentMark } from "./marks";
import { MainButton } from "./parts";
import { Sentence } from "./Sentence";

export function AgentCard({ p, now }: { p: ProposalCard; now: number }) {
  const decide = useDecideProposal();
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
        <MainButton aria-label={`Approve ${what}`} disabled={decide.isPending} onClick={() => decide.mutate({ id: p.id, answer: "approve" })}>
          Approve
        </MainButton>
        <Link className="btn btn-second" aria-label={`Review ${what}`} to={`/proposals/${p.id}`}>Review</Link>
      </div>
    </div>
  );
}
