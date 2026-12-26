// An agent's request, opened from Review on Home (custom resources contract
// 7.4): what it asks, and the same resource card as in Add resources
// (hop-design.md 5.13), where the owner picks its actions and adds it, or
// rejects it. Once a newer one took its place, as after Change, this page is that one's.
import { Navigate, useParams } from "react-router-dom";
import { ApiError } from "../api/http";
import { useLeaving } from "../lib/answered";
import { proposalBox } from "../lib/claudeBox";
import { useDevices, useProposal, useWaiting } from "../lib/queries";
import { useNow } from "../lib/useTick";
import { deviceState, reachable } from "../lib/words";
import { Dot } from "../ui/marks";
import { BackLink, Empty, Failed } from "../ui/parts";
import { Sentence } from "../ui/Sentence";
import { AgentProposal } from "./AddResources";

export function ProposalPage() {
  const { id = "" } = useParams();
  const now = useNow();
  const proposal = useProposal(id);
  const devices = useDevices().data?.devices;
  const waiting = useWaiting().data?.proposals;
  useLeaving();
  if (proposal.error instanceof ApiError && proposal.error.status === 404)
    return (
      <main className="page add">
        <BackLink to="/?waiting=agents">Home</BackLink>
        <Empty>This request is not here any more.</Empty>
      </main>
    );
  if (proposal.error) return <Failed error={proposal.error} />;
  const p = proposal.data;
  if (!p) return null;
  const newer = p.state === "replaced" && waiting?.find((x) => proposalBox(x) === proposalBox(p));
  if (newer) return <Navigate to={`/proposals/${newer.id}`} replace />;

  const d = devices?.find((x) => x.id === p.device.id);
  const up = reachable(d);
  return (
    <main className="page add">
      <BackLink to="/?waiting=agents">Home</BackLink>
      <div className="detail-head">
        <div className="detail-title">
          <h1 className="h1 room-h">A request from {p.agent}.</h1>
          {p.state === "waiting" && <div className="sentence"><Sentence s={p.sentence} /></div>}
        </div>
        <span className={"pill" + (up ? "" : " down")}>
          <Dot up={up} />
          {p.device.name}{d ? ` · ${deviceState(d, now)}` : ""}
        </span>
      </div>
      <AgentProposal key={p.id} p={p} />
      <p className="note">{p.tried_words}</p>
    </main>
  );
}
