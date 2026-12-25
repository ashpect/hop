// A resource's page (hop-design.md 6.3, 02-resources.md "A resource's page"):
// what others may do, each action with its switch; who holds what, with the
// time left and Revoke; and the last things that happened on it. A custom
// resource that an approved proposal defines shows each action as it was
// approved: its prompt, read only, and the exact call, folded (custom
// resources contract 7.5); a change that waits says so, with Review. One with
// no setup shows what the server has: what each action needs and gives back.
// A linked folder (linked folders contract 4) has read and ask, a Write row
// with no switch, and, on the Mac that holds it, where it is and Unlink.
import { Link, useNavigate, useParams } from "react-router-dom";
import { api } from "../api";
import type { Grant, Person } from "../api/types";
import { toast } from "../components/Toast";
import { hasDoor, useMode } from "../lib/mode";
import { latelyLine } from "../lib/lately";
import { useActivity, useChange, useDevices, useGrants, useLocal, useMe, useResources, useRevokeGrant, soonestFirst } from "../lib/queries";
import { isLinked, placeOf } from "../lib/resources";
import { folderName } from "../lib/server";
import { ago, pie, timeLeft } from "../lib/time";
import { useNow } from "../lib/useTick";
import { FILE_ACTION_WORDS, LINKED_ACTION_WORDS, deviceState, nameOf, reachable, upperFirst } from "../lib/words";
import { Avatar, Dot, Pie, Thing } from "../ui/marks";
import { CustomAction } from "../ui/CustomAction";
import { BackLink, Empty, Failed, SecondButton, StopButton, Switch } from "../ui/parts";
import { Sentence } from "../ui/Sentence";

export function ResourcePage() {
  const { id = "" } = useParams();
  const now = useNow();
  const resources = useResources();
  const list = resources.data?.resources;
  const devices = useDevices().data?.devices;
  const grants = useGrants({ resource: id }).data?.grants ?? [];
  const me = useMe().data;
  const lately = useActivity({ resource: id, state: "allowed,denied,lapsed,ran,failed", limit: 5 }).data?.items ?? [];
  const flip = useChange((v: { action: string; on: boolean }) => api.switchAction(id, v.action, v.on));
  const { revoke, isGone, withGone } = useRevokeGrant<Grant>();
  const local = useLocal(hasDoor(useMode())).data;
  const navigate = useNavigate();
  const unlink = useChange((_name: string) => api.unlinkFolder(id), (_r, name) => {
    toast(`Unlinked ${name}.`, "ok");
    navigate("/resources");
  });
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
  const setup = r.setup ?? null; // an older server sends none
  const linked = isLinked(r);
  const place = placeOf(r, local?.links); // "" but on the Mac that holds it
  const hop = local && local.device.id === r.device.id ? folderName(local.hop_folder) : "hop-shared";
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
            <div style={{ display: "flex", flexWrap: "wrap", alignItems: "center", gap: "4px 12px" }}>
              <h1 className="h1 room-h">{r.name}</h1>
              {linked && <span className="pill down">Linked folder</span>}
            </div>
            <span>{r.about}</span>
            {place && <span>Shared from {place}.</span>}
          </div>
          <span className={"pill" + (up ? "" : " down")}>
            <Dot up={up} />
            {r.device.name}{d ? ` · ${deviceState(d, now)}` : ""}
          </span>
        </div>

        <div className="detail-cols">
          <div className="detail-main">
            <h3 className="h3">What others may do</h3>
            {setup?.waiting && (
              <p className="waits">
                <span>{setup.agent} is requesting to change {r.name}.</span>
                <Link className="link small" to={`/proposals/${setup.waiting}`}>Review →</Link>
              </p>
            )}
            <div className="box">
              {r.actions.map((a) => (
                <div key={a.name}>
                  <div className="act-head">
                    <Switch on={a.on} label={upperFirst(a.name)} disabled={flip.isPending} onFlip={() => flip.mutate({ action: a.name, on: !a.on })} />
                    <span className="act-name">{upperFirst(a.name)}</span>
                    <span className="act-state">{a.on ? "on" : "off"}</span>
                  </div>
                  <div className="act-body">
                    {r.kind === "custom" ? (
                      <CustomAction a={a} s={setup?.actions.find((x) => x.name === a.name)} server={setup?.server_words} callOpen={false} />
                    ) : <p>{(linked ? LINKED_ACTION_WORDS : FILE_ACTION_WORDS)[a.name] ?? a.gives_words}</p>}
                  </div>
                </div>
              ))}
              {linked && (
                <div>
                  <div className="act-head plain">
                    <span className="act-name" style={{ color: "var(--meta)" }}>Write</span>
                  </div>
                  <div className="act-body">
                    <p>Not for a linked folder. To allow write, copy it into {hop}.</p>
                  </div>
                </div>
              )}
            </div>
            {r.kind === "folder" && <p className="note" style={{ fontSize: 13 }}>A folder is one thing. Whatever is inside comes with it.</p>}
            {setup ? (
              <>
                <p className="note">To change it, ask {setup.agent}.</p>
                <p className="note">Prompts are visible only to you.</p>
              </>
            ) : (
              <p className="note">{r.kind === "custom" ? "Prompts stay on this device." : "Its path stays on this device."}</p>
            )}
            {place && (
              <div className="step-acts" style={{ gap: "8px 14px", marginTop: 14 }}>
                <SecondButton disabled={unlink.isPending} onClick={() => unlink.mutate(r.name)}>Unlink</SecondButton>
                <span className="small-meta">hop stops sharing it and its grants end.</span>
              </div>
            )}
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
                      <span><Sentence s={latelyLine(i, me?.username ?? "")} quiet ruleId={i.rule?.id} /></span>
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
