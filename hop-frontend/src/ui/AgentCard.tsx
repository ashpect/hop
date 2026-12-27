// An agent's own request on Home, "From your agents" (custom resources
// contract 7.3, design: Home): the agent's square mark, the server's
// sentence, the device and when, what each action does and what a change
// changes, as its card says it, then Approve and Review. Approve adds it with
// what its card has picked at first (lib/card.ts), so an action that changes
// something starts switched off, less what the owner crossed out on that card
// or on the one it came from by Change. With nothing picked there is only
// Review, where the owner picks. As the canvas has it, no Deny here: the x is on the card.
import { Link } from "react-router-dom";
import type { ProposalCard } from "../api/types";
import { cardNow, fromProposal } from "../lib/card";
import { flips, proposalBox, useBox } from "../lib/claudeBox";
import { useApprove, useProposal, useResources } from "../lib/queries";
import { ago } from "../lib/time";
import { upperFirst } from "../lib/words";
import { AgentMark } from "./marks";
import { MainButton } from "./parts";
import { Sentence, Words } from "./Sentence";

export function AgentCard({ p, now }: { p: ProposalCard; now: number }) {
  const approve = useApprove();
  const full = useProposal(p.id).data;
  const resources = useResources().data?.resources;
  const own = flips(useBox(proposalBox(p)), p.id);
  const c = full && (full.kind === "add" || resources) ? fromProposal(full, { now, resources, online: true }) : null;
  // what the owner crossed out stays out; what starts off is picked only on its card
  const { on, warn } = c ? cardNow(c, Object.fromEntries(Object.entries(own).filter(([, is]) => !is)), null) : { on: null, warn: "" };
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
      {c && on && (
        <div className="acard-does">
          {c.actions.map((a) => (
            <div key={a.name}>
              <strong>{upperFirst(a.name)}</strong>
              <span><Words text={a.does} /></span>
              {!on.includes(a.name) && <span className="note">Off until you switch it on.</span>}
              {a.changed?.map((t) => <span key={t} className="note">{t}</span>)}
            </div>
          ))}
        </div>
      )}
      {warn && <div className="amber">{warn}</div>}
      {!!c?.notes?.length && <div className="section tight">{c.notes.map((n) => <p key={n} className="note"><Words text={n} /></p>)}</div>}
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
