// One exchange on its own page (hop-design.md 6.6, "See details"): the whole
// exchange, the access it ran under with its time left and Revoke, "Set a
// rule", and the earlier exchanges with the same person on the same resource.
import { useState } from "react";
import { Link, useParams } from "react-router-dom";
import { api } from "../api";
import type { Sentence as S } from "../api/types";
import { dayAndClock } from "../lib/activity";
import { useActivity, useChange, useGrants } from "../lib/queries";
import { isLive, pie, timeLeft } from "../lib/time";
import { useNow } from "../lib/useTick";
import { nameOf, openSentence, setRuleText } from "../lib/words";
import { AgentMark, Avatar, Pie } from "../ui/marks";
import { ExchangeList, ExchangeTalk } from "../ui/Exchange";
import { BackLink, Empty, Failed, StopButton } from "../ui/parts";
import { Sentence } from "../ui/Sentence";

const NOUN: Record<string, string> = { ask: "question", write: "instruction" };

/** "Ashish Gupta can no longer ask about client-notes.md" */
const noLonger = (s: S): S => ({ text: s.text.replace(" can ", " can no longer "), parts: s.parts.map((p) => (p.t === " can " ? { t: " can no longer " } : p)) });

/** keyed by the exchange, so its Revoke and opened rows start fresh on another one */
export function ExchangePage() {
  const { id = "" } = useParams();
  return <Exchange key={id} id={id} />;
}

function Exchange({ id }: { id: string }) {
  const now = useNow();
  const itemQ = useActivity({ side: "all", id });
  const i = itemQ.data?.items[0];
  const mine = i?.side === "in" && !!i.resource.id;
  const earlierQ = useActivity({ resource: i?.resource.id ?? "", person: i?.person.username ?? "", limit: 50 }, mine);
  // the grant's own start, for its pie: the live grants of this person on this resource
  const grant = useGrants({ person: i?.person.username, resource: i?.resource.id ?? undefined }, mine && !!i?.grant).data?.grants.find((g) => g.id === i?.grant?.id);
  const [open, setOpen] = useState<string | null>(null);
  const [revoked, setRevoked] = useState(false);
  const revoke = useChange((g: number) => api.revokeGrant(g), () => setRevoked(true));

  if (itemQ.error) return <Failed error={itemQ.error} />;
  if (!itemQ.data) return null;
  if (!i)
    return (
      <main className="page">
        <BackLink to="/activity">Activity</BackLink>
        <Empty>This exchange is not in your activity.</Empty>
      </main>
    );

  const noun = NOUN[i.action] ?? "request";
  const title = i.side === "in" ? `${nameOf(i.person)}’s ${noun}.` : `Your ${noun} to ${nameOf(i.person)}.`;
  const earlier = (earlierQ.data?.items ?? []).filter((x) => x.id !== i.id && x.created_at < i.created_at);
  const g = i.grant;
  const live = !!g && !revoked && g.live && isLive(g.ends_at, now);
  const say = setRuleText(i.person, i.act_phrase, i.resource.name);

  return (
    <main className="page exchange">
      <BackLink to={`/activity${i.side === "out" ? "?side=out" : ""}`}>Activity</BackLink>
      <div className="detail-head">
        {i.side === "out" ? <AgentMark name={i.agent || "agent"} /> : <Avatar p={i.person} size={56} />}
        <div className="detail-title">
          <h1 className="h1 room-h">{title}</h1>
          <span>{i.resource.name} · {dayAndClock(i.created_at, now)}</span>
        </div>
      </div>

      <section aria-label="The exchange" className="x-whole">
        <ExchangeTalk i={i} />
      </section>

      {i.side === "in" && (
        <div className="x-access">
          {g ? (
            <>
              <span className="x-access-text">
                <Sentence s={live ? openSentence(i.person, i.action, i.resource.name) : noLonger(openSentence(i.person, i.action, i.resource.name))} />
              </span>
              <span className={"x-access-left" + (revoked ? " gone" : "")}>
                {live ? <><Pie background={g.period === "once" || !grant ? null : pie(grant.created_at, g.ends_at, now)} />{timeLeft(g, now)}</> : revoked ? "Revoked just now" : "Ended"}
              </span>
            </>
          ) : (
            <span className="x-access-text quiet-line"><Sentence s={i.line} quiet ruleId={i.rule?.id} /></span>
          )}
          <span className="x-access-acts">
            {live && (
              <StopButton disabled={revoke.isPending} aria-label={`Revoke ${nameOf(i.person)}’s ${i.action} on ${i.resource.name}`} onClick={() => revoke.mutate(g!.id)}>
                Revoke
              </StopButton>
            )}
            <Link className="link" to="/rules" state={{ say }}>Set a rule</Link>
          </span>
        </div>
      )}

      {earlier.length > 0 && (
        <section aria-label={`Earlier on ${i.resource.name}`} className="section" style={{ gap: 10 }}>
          <h2 className="label">Earlier on {i.resource.name}</h2>
          <div className="xlist">
            <ExchangeList items={earlier} open={open} onOpen={setOpen} now={now} level="h3" />
          </div>
        </section>
      )}
    </main>
  );
}
