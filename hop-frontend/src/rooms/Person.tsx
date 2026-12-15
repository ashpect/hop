// A person's page (hop-design.md 6.4, 04-grants.md "What the owner sees"):
// what waits on the owner from them, what they hold on the owner (Revoke on
// each), what the owner holds of them (theirs to revoke, so no Revoke), the
// last hops both ways, and the owner's rules about them (Edit, Revoke).
// "Revoke everything" ends their grants and every allow rule about them;
// rules that block them stay (decision 25). Removing the connection is
// decision 28.
import { useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { api } from "../api";
import { errorText } from "../api/http";
import type { Grant, Rule } from "../api/types";
import { toast } from "../components/Toast";
import { agoShort, hopStatus } from "../lib/activity";
import { useActivity, useChange, useConnections, useGrants, useRevokeGrant, useRules, useWaiting, soonestFirst } from "../lib/queries";
import { changeText, isActive, letText, ruleDid, ruleLeft } from "../lib/rules";
import { isLive, pie, timeLeft } from "../lib/time";
import { useNow } from "../lib/useTick";
import { firstOf, joiner, nameOf, upperFirst } from "../lib/words";
import { Avatar, Pie } from "../ui/marks";
import { BackLink, Empty, Failed, SecondButton, StopButton } from "../ui/parts";
import { RequestCard } from "../ui/RequestCard";
import { Sentence, Words } from "../ui/Sentence";

/** "Read event titles on Calendar", the action in serif italic */
const What = ({ action, resource }: { action: string; resource: string }) => (
  <>
    <em>{upperFirst(action)}</em>{joiner(action) ? ` ${joiner(action)} ` : " "}<strong>{resource}</strong>
  </>
);

const plural = (n: number, w: string) => `${n} ${w}${n === 1 ? "" : "s"}`;

export function PersonPage() {
  const { username = "" } = useParams();
  const now = useNow();
  const navigate = useNavigate();
  const connsQ = useConnections();
  const waiting = useWaiting().data?.requests;
  const holdsQ = useGrants({ person: username });
  const held = useGrants({ side: "held", person: username }).data?.grants ?? [];
  const asking = useActivity({ side: "out", person: username, state: "waiting" }).data?.items ?? [];
  const hops = useActivity({ side: "all", person: username, limit: 5 }).data?.items ?? [];
  const rulesQ = useRules();
  const { revoke, markGone, isGone, withGone } = useRevokeGrant<Grant>();
  const [ruleGone, setRuleGone] = useState<Record<number, string>>({});
  const [confirm, setConfirm] = useState(false);
  const revokeRule = useChange((r: Rule) => api.revokeRule(r.id), (res, r) => setRuleGone((x) => ({ ...x, [r.id]: res.sentence })));
  // what the page showed is passed along, so the lines it ends can stay, dimmed
  const everything = useChange(
    (_v: { grants: Grant[]; rules: number[]; first: string }) => api.revokeEverything(username),
    (res, v) => {
      markGone(v.grants);
      setRuleGone((x) => ({ ...x, ...Object.fromEntries(v.rules.map((id) => [id, ""])) }));
      toast(`${v.first}’s access ended: ${plural(res.grants_ended, "grant")} and ${plural(res.rules_revoked, "allow rule")}. Rules that block ${v.first} stay.`, "ok");
    },
  );
  const remove = useChange((_name: string) => api.removeConnection(username), (_r, name) => {
    toast(`${name} is no longer a connection.`, "ok");
    navigate("/people");
  });

  if (connsQ.error) return <Failed error={connsQ.error} />;
  if (!connsQ.data) return null;
  const c = connsQ.data.connections.find((x) => x.username === username && x.state === "connected");
  if (!c)
    return (
      <main className="page">
        <BackLink to="/people">People</BackLink>
        <Empty>{username} is not one of your connections.</Empty>
      </main>
    );

  const p = { username, name: c.name };
  const name = nameOf(p);
  const first = firstOf(p);
  const waits = waiting?.filter((r) => r.person.username === username) ?? [];
  const holds = withGone((holdsQ.data?.grants ?? []).filter((g) => isLive(g.ends_at, now))).sort(soonestFirst);
  const live = holds.filter((g) => !isGone(g.id));
  const rules = (rulesQ.data?.rules ?? []).filter((r) => r.person.username === username && (isActive(r) || r.id in ruleGone));
  const liveRules = rules.filter((r) => !(r.id in ruleGone));
  const anyLive = live.length > 0 || liveRules.some((r) => r.access === "allow");
  const nothing = !waits.length && !holds.length && !held.length && !asking.length && !hops.length;

  return (
    <main className="page person">
      <BackLink to="/people">People</BackLink>
      <div className="detail-head">
        <Avatar p={p} size={56} />
        <div className="detail-title">
          <h1 className="h1 room-h">{name}</h1>
          <span>@{username}</span>
        </div>
        <div className="person-acts">
          <Link className="link" to="/rules" state={{ say: letText(p) }}>Set a rule</Link>
          {anyLive && (
            <StopButton
              disabled={everything.isPending}
              onClick={() => everything.mutate({ grants: live, rules: liveRules.filter((r) => r.access === "allow").map((r) => r.id), first })}
            >
              Revoke everything
            </StopButton>
          )}
        </div>
      </div>

      <div className="person-cols">
        <div className="person-main">
          {waits.length > 0 && (
            <section aria-label="Waiting on you" className="section">
              <h2 className="label">Waiting on you · {waits.length}</h2>
              {waits.map((r) => <RequestCard key={r.id} r={r} now={now} />)}
            </section>
          )}

          {holds.length > 0 && (
            <section aria-label={`What ${first} holds on you`} className="section">
              <h2 className="label">What {first} holds on you · {live.length}</h2>
              <div className="plist">
                {holds.map((g) => {
                  const gone = isGone(g.id);
                  return (
                    <div key={g.id} className={"pline" + (gone ? " dim" : "")}>
                      <span className="pline-text"><What action={g.action} resource={g.resource.name} /></span>
                      <span className="pline-by">
                        {g.made_by === "rule" && <>by <Link className="m-rule" to={g.rule ? `/rules?rule=${g.rule.id}` : "/rules"}>Your rule</Link></>}
                      </span>
                      {gone ? (
                        <span className="pline-left revoked">Revoked</span>
                      ) : (
                        <>
                          <span className="pline-left"><Pie background={g.period === "once" ? null : pie(g.created_at, g.ends_at, now)} />{timeLeft(g, now)}</span>
                          <StopButton aria-label={`Revoke ${g.action} on ${g.resource.name}`} onClick={() => revoke(g)}>Revoke</StopButton>
                        </>
                      )}
                    </div>
                  );
                })}
              </div>
            </section>
          )}

          {held.length + asking.length > 0 && (
            <section aria-label={`What you hold of ${first}`} className="section">
              <h2 className="label">What you hold of {first} · {held.length}</h2>
              <div className="plist">
                {held.map((g) => (
                  <div key={g.id} className="pline mine">
                    <span className="pline-text"><What action={g.action} resource={g.resource.name} /></span>
                    <span className="pline-left"><Pie background={g.period === "once" ? null : pie(g.created_at, g.ends_at, now)} />{timeLeft(g, now)}</span>
                  </div>
                ))}
                {asking.map((i) => (
                  <div key={i.id} className="pline mine">
                    <span className="pline-text"><What action={i.action} resource={i.resource.name} /></span>
                    <span className="pline-left wait"><span aria-hidden="true" className="dot amber" />waiting on {first}</span>
                  </div>
                ))}
              </div>
            </section>
          )}

          {hops.length > 0 && (
            <section aria-label="Hops" className="section">
              <h2 className="label">Hops</h2>
              <div className="hops">
                {hops.map((i) => {
                  const [word, tone] = hopStatus(i);
                  return (
                    <Link key={i.id} className="hop" to={`/activity?side=${i.side}&open=${i.id}`}>
                      <span className={"hop-tag " + i.side}>{i.side === "in" ? "↘ in" : "↗ out"}</span>
                      <span className="hop-body">
                        <span className="hop-say"><Sentence s={i.line} quiet noLink /></span>
                        <span className={"hop-st " + tone}>{word}</span>
                      </span>
                      <span className="hop-time">{agoShort(i.created_at, now)}</span>
                    </Link>
                  );
                })}
              </div>
              <Link className="head-link" style={{ alignSelf: "flex-start", marginTop: -6 }} to={`/activity?q=${encodeURIComponent(username)}`}>See all in Activity</Link>
            </section>
          )}

          {nothing && <Empty>Nothing between you and {first} yet.</Empty>}

          <section aria-label="This connection" className="section remove-conn">
            {confirm ? (
              <div className="confirm">
                <span>Remove {name}? It ends what each of you holds of the other, and each one’s rules about the other.</span>
                <StopButton disabled={remove.isPending} onClick={() => remove.mutate(name)}>Remove</StopButton>
                <SecondButton onClick={() => setConfirm(false)}>Keep</SecondButton>
              </div>
            ) : (
              <StopButton small style={{ alignSelf: "flex-start", marginLeft: -8 }} onClick={() => setConfirm(true)}>Remove connection</StopButton>
            )}
          </section>
        </div>

        <aside aria-label={`Your rules for ${first}`} className="person-side">
          <h2 className="label">Your rules for {first} · {liveRules.length}</h2>
          {rules.length ? (
            <div className="prules">
              {rules.map((r) => {
                const gone = ruleGone[r.id];
                return (
                  <div key={r.id} className={"prule" + (gone !== undefined ? " dim" : "")}>
                    <span className="prule-text">“<Words text={r.sentence.text} />”</span>
                    {gone !== undefined ? (
                      <span className="prule-note">Revoked.{gone && <> <Words text={gone} /></>}</span>
                    ) : (
                      <>
                        <span className="prule-note">{ruleLeft(r, now)} · {ruleDid(r)}</span>
                        <span className="prule-acts">
                          <Link className="link" to="/rules" state={{ say: changeText(r) }} aria-label={`Edit the rule: ${r.sentence.text}`}>Edit</Link>
                          <StopButton disabled={revokeRule.isPending} aria-label={`Revoke the rule: ${r.sentence.text}`} onClick={() => revokeRule.mutate(r)}>Revoke</StopButton>
                        </span>
                      </>
                    )}
                  </div>
                );
              })}
            </div>
          ) : (
            <Empty>{rulesQ.error ? errorText(rulesQ.error) : `No rule about ${first}.`}</Empty>
          )}
          <Link className="link" style={{ alignSelf: "flex-start" }} to="/rules" state={{ say: letText(p) }}>Set a rule</Link>
        </aside>
      </div>
    </main>
  );
}
