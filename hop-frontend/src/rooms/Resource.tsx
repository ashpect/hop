// A resource's page (hop-design.md 6.3, 02-resources.md "A resource's page"):
// what others may do, each action with its switch; who holds what, with the
// time left and Revoke; and the last things that happened on it. A custom
// resource shows its actions as the server has them: what each needs and
// gives back. Its prompts never reach the server, so none shows here.
import { useParams } from "react-router-dom";
import { api } from "../api";
import type { Grant, Person, ResourceAction } from "../api/types";
import { useActivity, useChange, useDevices, useGrants, useResources, useRevokeGrant, soonestFirst } from "../lib/queries";
import { ago, pie, timeLeft } from "../lib/time";
import { useNow } from "../lib/useTick";
import { FILE_ACTION_WORDS, deviceState, nameOf, paramWords, reachable, upperFirst } from "../lib/words";
import { Avatar, Dot, Pie, Thing } from "../ui/marks";
import { BackLink, Empty, Failed, StopButton, Switch } from "../ui/parts";
import { Sentence } from "../ui/Sentence";

function CustomAction({ a }: { a: ResourceAction }) {
  return (
    <>
      <div className="field-group">
        <span className="field-head">Required parameters for agent</span>
        {a.needs.kind === "params" ? (
          a.needs.params?.map((p) => (
            <span key={p.name} className="field"><code>{p.name}</code>{paramWords(p)}</span>
          ))
        ) : (
          <span className="field">None. It takes no input.</span>
        )}
      </div>
      <div className="field-group">
        <span className="field-head">Agent responds with</span>
        {a.gives.kind === "fields" ? (
          a.gives.fields?.map((f) => (
            <span key={f.name} className="field"><code>{f.name}</code>{f.about}</span>
          ))
        ) : (
          <span className="field">{a.gives_words}</span>
        )}
      </div>
    </>
  );
}

export function ResourcePage() {
  const { id = "" } = useParams();
  const now = useNow();
  const resources = useResources();
  const list = resources.data?.resources;
  const devices = useDevices().data?.devices;
  const grants = useGrants({ resource: id }).data?.grants ?? [];
  const lately = useActivity({ resource: id, state: "allowed,denied,lapsed,ran,failed", limit: 5 }).data?.items ?? [];
  const flip = useChange((v: { action: string; on: boolean }) => api.switchAction(id, v.action, v.on));
  const { revoke, isGone, withGone } = useRevokeGrant<Grant>();
  if (resources.error) return <Failed error={resources.error} />;
  if (!list) return null;

  const r = list.find((x) => x.id === id);
  if (!r)
    return (
      <main className="page wide">
        <BackLink to="/resources">Resources</BackLink>
        <Empty>This resource is not here any more.</Empty>
      </main>
    );

  const d = devices?.find((x) => x.id === r.device.id);
  const up = reachable(d);
  // one entry per person, each with the actions they hold here
  const holders: { person: Person; grants: Grant[] }[] = [];
  for (const g of withGone(grants).sort(soonestFirst)) {
    const h = holders.find((x) => x.person.username === g.person.username);
    if (h) h.grants.push(g);
    else holders.push({ person: g.person, grants: [g] });
  }

  return (
    <main className="page wide">
      <BackLink to="/resources">Resources</BackLink>
      <div className="section" style={{ gap: 26 }}>
        <div className="detail-head">
          <Thing r={r} big />
          <div className="detail-title">
            <h1 className="h1 room-h">{r.name}</h1>
            <span>{r.about}</span>
          </div>
          <span className={"pill" + (up ? "" : " down")}>
            <Dot up={up} />
            {r.device.name}{d ? ` · ${deviceState(d, now)}` : ""}
          </span>
        </div>

        <div className="detail-cols">
          <div className="detail-main">
            <h3 className="h3">What others may do</h3>
            <div className="box">
              {r.actions.map((a) => (
                <div key={a.name}>
                  <div className="act-head">
                    <Switch on={a.on} label={upperFirst(a.name)} disabled={flip.isPending} onFlip={() => flip.mutate({ action: a.name, on: !a.on })} />
                    <span className="act-name">{upperFirst(a.name)}</span>
                    <span className="act-state">{a.on ? "on" : "off"}</span>
                  </div>
                  <div className="act-body">
                    {r.kind === "custom" ? <CustomAction a={a} /> : <p>{FILE_ACTION_WORDS[a.name] ?? a.gives_words}</p>}
                  </div>
                </div>
              ))}
            </div>
            {r.kind === "folder" && <p className="note" style={{ fontSize: 13 }}>A folder is one thing. Whatever is inside comes with it.</p>}
            <p className="note">{r.kind === "custom" ? "Prompts stay on this device." : "Its path stays on this device."}</p>
          </div>

          <div className="detail-side">
            <div className="section" style={{ gap: 8 }}>
              <h3 className="h3">Shared with</h3>
              {holders.length ? (
                <div className="box">
                  {holders.map((h) => (
                    <div key={h.person.username} className="holder">
                      <Avatar p={h.person} size={32} />
                      <div style={{ flex: "1 1 auto", minWidth: 0, display: "flex", flexDirection: "column" }}>
                        <span className="holder-name">{nameOf(h.person)}</span>
                        {h.grants.map((g) => (
                          <div key={g.id} className="hold">
                            <span>{upperFirst(g.action)}</span>
                            {isGone(g.id) ? (
                              <span className="revoked" style={{ minHeight: 44, display: "inline-flex", alignItems: "center" }}>Revoked</span>
                            ) : (
                              <>
                                <span className="hold-left"><Pie background={g.period === "once" ? null : pie(g.created_at, g.ends_at, now)} />{timeLeft(g, now)}</span>
                                <StopButton small aria-label={`Revoke ${g.action} from ${nameOf(g.person)}`} onClick={() => revoke(g)}>Revoke</StopButton>
                              </>
                            )}
                          </div>
                        ))}
                      </div>
                    </div>
                  ))}
                </div>
              ) : (
                <p className="nobody">Nobody yet. Switching an action on only makes it requestable.</p>
              )}
            </div>
            {lately.length > 0 && (
              <div className="section" style={{ gap: 8 }}>
                <h3 className="h3">Lately</h3>
                <div className="box">
                  {lately.map((i) => (
                    <div key={i.id} className="late">
                      <span><Sentence s={i.line} quiet ruleId={i.rule?.id} /></span>
                      <span>{ago(i.decided_at ?? i.created_at, now)}</span>
                    </div>
                  ))}
                </div>
              </div>
            )}
          </div>
        </div>
      </div>
    </main>
  );
}
