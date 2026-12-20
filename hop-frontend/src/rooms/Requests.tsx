// Requests (hop-design.md 6.2): the one place where the owner says yes or no.
// From people: a card for each request that waits, newest first. From your
// agents: a card for each custom resource an agent asks to add or change,
// newest first (custom resources contract 7.3). Answered today: the owner's
// and the rules' decisions as sentences, each allow with its time left and
// Revoke (contract 3.12).
import { Link } from "react-router-dom";
import type { ActivityItem } from "../api/types";
import { useActivity, useRevokeGrant, useWaiting } from "../lib/queries";
import { isLive, midnight, pie, timeLeft, when } from "../lib/time";
import { useNow } from "../lib/useTick";
import { AgentCard } from "../ui/AgentCard";
import { Pie } from "../ui/marks";
import { Empty, Failed, Heading, StopButton } from "../ui/parts";
import { RequestCard } from "../ui/RequestCard";
import { Sentence } from "../ui/Sentence";

function Answered({ i, now, gone, onRevoke }: { i: ActivityItem; now: number; gone: boolean; onRevoke: () => void }) {
  const g = i.grant;
  const open = !!g && g.live && isLive(g.ends_at, now) && !gone;
  const at = i.decided_at ?? i.created_at;
  return (
    <li>
      <span className={"line-text" + (gone ? " dim" : "")}><Sentence s={i.line} quiet ruleId={i.rule?.id} /></span>
      <span className="answered-meta">
        {open ? (
          <>
            <span className="with-pie"><Pie background={g.period === "once" ? null : pie(at, g.ends_at, now)} />{timeLeft(g, now)}</span>
            <StopButton aria-label={`Revoke ${i.person.name || i.person.username} on ${i.resource.name}`} onClick={onRevoke}>Revoke</StopButton>
          </>
        ) : gone ? (
          <span className="revoked">Revoked</span>
        ) : (
          <span>{g?.period === "once" && i.state !== "denied" ? "once · " : ""}{when(at, now)}</span>
        )}
      </span>
    </li>
  );
}

export function Requests() {
  const now = useNow();
  const waiting = useWaiting();
  const answered = useActivity({ side: "in", basis: "owner,rule", since: midnight(now) }).data?.items;
  const { revoke, isGone } = useRevokeGrant<{ id: number }>();
  if (waiting.error) return <Failed error={waiting.error} />;
  if (!waiting.data) return null;
  const reqs = waiting.data.requests;
  const agents = waiting.data.proposals ?? []; // an older server sends none
  return (
    <main className="page">
      <Heading title="Waiting on you.">Nothing runs until you answer.</Heading>
      <div className="cols" style={{ gap: "32px 40px" }}>
        <div className="req-main">
          <h2 className="label">From people · {reqs.length}</h2>
          {reqs.map((r) => <RequestCard key={r.id} r={r} now={now} />)}
          {!reqs.length && <Empty>No one is waiting.</Empty>}
          <div style={{ height: 6 }} />
          <h2 className="label">From your agents · {agents.length}</h2>
          {agents.map((p) => <AgentCard key={p.id} p={p} now={now} />)}
          {!agents.length && <Empty>Nothing from your agents.</Empty>}
        </div>
        <div className="req-side">
          <h2 className="label">Answered today</h2>
          {answered?.length ? (
            <ul className="answered">
              {answered.map((i) => (
                <Answered key={i.id} i={i} now={now} gone={!!i.grant && isGone(i.grant.id)} onRevoke={() => i.grant && revoke({ id: i.grant.id })} />
              ))}
            </ul>
          ) : (
            <Empty>Nothing answered today.</Empty>
          )}
          <div className="dashed-note">
            <span className="say">Repeated requests? Set a rule.<br />hop takes care of the security.</span>
            <span className="why">A rule answers for you. No hassle. <Link to="/rules" style={{ fontWeight: 600 }}>Write a rule</Link></span>
          </div>
        </div>
      </div>
    </main>
  );
}
