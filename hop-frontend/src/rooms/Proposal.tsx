// An agent's request, opened (custom resources contract 7.4): what the agent
// proposes to add or change, built like a resource's page (hop-design.md 5.8).
// Each action shows its prompt, what the asker sends, what comes back, the
// tool in hop's words and the exact call, open: the owner approves on what is
// shown. No switch: while it waits, each action says how it will be, "starts
// off", or for a change an action that keeps its name keeps its switch (D-8).
import { useNavigate, useParams } from "react-router-dom";
import { ApiError } from "../api/http";
import type { Proposal } from "../api/types";
import { useDecideProposal, useDevices, useProposal, useResources, useWaiting } from "../lib/queries";
import { useNow } from "../lib/useTick";
import { deviceState, reachable, upperFirst } from "../lib/words";
import { CustomAction } from "../ui/CustomAction";
import { Dot, Thing } from "../ui/marks";
import { BackLink, Empty, Failed, MainButton, StopButton } from "../ui/parts";
import { Sentence } from "../ui/Sentence";

/** the quiet line of a proposal that no longer waits */
function decided(p: Proposal): string {
  if (p.state === "approved") return "Approved.";
  if (p.state === "denied") return "Denied.";
  if (p.state === "replaced") return `A newer one from ${p.agent} took its place.`;
  return "Its device was removed.";
}

export function ProposalPage() {
  const { id = "" } = useParams();
  const now = useNow();
  const navigate = useNavigate();
  const proposal = useProposal(id);
  const devices = useDevices().data?.devices;
  const resources = useResources().data?.resources;
  // back to the agents' tab while another of their requests waits there, else to Home as it opens
  const others = useWaiting().data?.proposals?.some((x) => x.id !== id);
  const decide = useDecideProposal(() => navigate(others ? "/?waiting=agents" : "/"));
  if (proposal.error instanceof ApiError && proposal.error.status === 404)
    return (
      <main className="page wide">
        <BackLink to="/?waiting=agents">Home</BackLink>
        <Empty>This request is not here any more.</Empty>
      </main>
    );
  if (proposal.error) return <Failed error={proposal.error} />;
  const p = proposal.data;
  if (!p) return null;

  const d = devices?.find((x) => x.id === p.device.id);
  const up = reachable(d);
  const waiting = p.state === "waiting";
  const busy = decide.isPending;
  const live = resources?.find((r) => r.id === p.resource?.id);
  /** how an action will be once approved; "" once answered, or while a change's resource loads */
  const willBe = (name: string) => {
    if (!waiting || (p.kind === "change" && !resources)) return "";
    const kept = live?.actions.find((x) => x.name === name);
    return kept ? (kept.on ? "stays on" : "stays off") : "starts on";
  };
  return (
    <main className="page wide">
      <BackLink to="/?waiting=agents">Home</BackLink>
      <div className="section" style={{ gap: 26 }}>
        <div className="section">
          <div className="detail-head">
            <Thing r={{ kind: "custom", name: p.name }} big />
            <div className="detail-title">
              <h1 className="h1 room-h">{p.name}</h1>
              <span>Set up by {p.agent}</span>
            </div>
            <span className={"pill" + (up ? "" : " down")}>
              <Dot up={up} />
              {p.device.name}{d ? ` · ${deviceState(d, now)}` : ""}
            </span>
          </div>
          {waiting ? <div className="sentence"><Sentence s={p.sentence} /></div> : <p className="empty">{decided(p)}</p>}
        </div>

        <div className="detail-main proposal">
          {p.notes.map((n) => <p key={n} className="note">{n}</p>)}
          <h3 className="h3">What others may do</h3>
          <div className="box">
            {p.actions.map((a) => (
              <div key={a.name}>
                <div className="act-head plain">
                  <span className="act-name">{upperFirst(a.name)}</span>
                  {willBe(a.name) && <span className="act-state">{willBe(a.name)}</span>}
                </div>
                <div className="act-body">
                  <CustomAction a={a} s={a} server={p.server_words} callOpen />
                </div>
              </div>
            ))}
          </div>
          <p className="note">{p.tried_words}</p>
          <p className="note">Prompts are visible only to you.</p>
          {waiting && (
            <div className="req-row">
              <MainButton disabled={busy} onClick={() => decide.mutate({ id: p.id, answer: "approve" })}>Approve</MainButton>
              <StopButton disabled={busy} onClick={() => decide.mutate({ id: p.id, answer: "deny" })}>Deny</StopButton>
            </div>
          )}
        </div>
      </div>
    </main>
  );
}
