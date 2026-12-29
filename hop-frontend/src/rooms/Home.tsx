// Home (hop-design.md 6.1): the owner's four questions in one look. Waiting
// on you, in two tabs: From people (a request card each) and From your agents
// (an agent's own request each), the first two of each, then Show all. Live
// grants (every live grant, soonest to end first, decision 21 and 36), Lately
// (short lines, each opens its exchange in Activity, or the page of a device
// that joined, Devices once it is removed), and the devices. ?waiting=agents opens From your agents; the
// tab picked and Show all stay in the address. The tab that opens by itself
// stays open while it has cards. While nothing waits, nothing is live, nothing
// happened lately but a device that joined, and either nobody is connected or nothing is on, Home is
// the first Home (design: OnbHome), and the first time after setting up, "hop in
// six lines" over it (ui/SixLines.tsx). Both end with the three ways into the
// learn pages. While setting up the Hop app is not done (the door's status
// says welcome), Home is /welcome.
import { useState } from "react";
import { Link, Navigate, useSearchParams } from "react-router-dom";
import { api } from "../api";
import type { Device, Grant, Me } from "../api/types";
import { hasDoor, useMode } from "../lib/mode";
import { useActivity, useChange, useConnections, useDevices, useGrants, useLocal, useMe, useResources, useRevokeGrant, useWaiting, openTab, soonestFirst } from "../lib/queries";
import { joinedLately, joinedLine, joinedPath, latelyLine } from "../lib/lately";
import { isOn } from "../lib/resources";
import { folderName } from "../lib/server";
import { greeting, isLive, when } from "../lib/time";
import { useNow } from "../lib/useTick";
import { deviceState, firstOf, reachable } from "../lib/words";
import { Avatar, Dot, Icon } from "../ui/marks";
import { OpenLine } from "../ui/OpenLine";
import { AgentCard } from "../ui/AgentCard";
import { Empty, Failed, Heading, LinkButton, SectionHead } from "../ui/parts";
import { RequestCard } from "../ui/RequestCard";
import { Sentence } from "../ui/Sentence";
import { SixLines } from "../ui/SixLines";

/** cards shown in a tab; the rest wait behind "n more" and Show all */
const SHOW = 2;

const LEARN: [string, string, string][] = [
  ["/learn/sharing", "Concept of resource sharing", "you share, others request, you decide"],
  ["/learn/hop", "See how a hop works", "request an action, get an answer back"],
  ["/learn/custom", "Learn about custom resources", "such as your calendar"],
];

/** the three info rows into the learn pages */
const LearnRows = () => (
  <div className="learn">
    {LEARN.map(([to, title, about]) => (
      <Link key={to} to={to} className="learn-row">
        {Icon.info()}
        <strong>{title}</strong>
        <span>{about}</span>
        {Icon.right()}
      </Link>
    ))}
  </div>
);

/** the owner's devices; on the first Home with their agents */
function YourDevices({ devices, now, agents }: { devices: Device[]; now: number; agents?: boolean }) {
  if (!devices.length) return null;
  return (
    <section aria-label="Your devices" className="section tight">
      <SectionHead label="Your devices" to="/devices" link="Devices" />
      <ul className="lines devs">
        {devices.map((d) => {
          const on = d.agents.filter((a) => a.state === "connected").map((a) => a.name).join(", ");
          return (
            <li key={d.id}>
              <Dot up={reachable(d)} />
              <strong>{d.name}</strong>
              <span>{deviceState(d, now)}{agents && ` · ${on || "no agent connected"}`}</span>
            </li>
          );
        })}
      </ul>
    </section>
  );
}

function FirstHome({ me, now, somethingOn, devices }: { me: Me; now: number; somethingOn: boolean; devices: Device[] }) {
  const mode = useMode();
  const local = useLocal(hasDoor(mode)).data;
  const open = useChange((_: void) => api.openFolder());
  const folder = local ? folderName(local.hop_folder) : "";
  return (
    <main className="page">
      <Heading title={`${greeting(now)}, ${firstOf(me)}.`}>
        The people you connect to can request access to an action on a resource. Access requests are shown here.
      </Heading>
      <div className="cols">
        <div className="cards">
          <section aria-labelledby="first-add" className="card">
            <h2 id="first-add">{somethingOn ? "Add more resources." : "Share something."}</h2>
            <p>Import from the apps your agent controls, such as your calendar or projects.</p>
            <div className="card-acts">
              <Link to="/resources/add" className="btn btn-main">Add resources</Link>
              {folder && <LinkButton disabled={open.isPending} onClick={() => open.mutate()}>Open {folder}</LinkButton>}
            </div>
          </section>
          <section aria-label="Connect a person" className="card">
            <h2>Connect a person.</h2>
            <p>Your connections see only available resources and actions, and can request access.</p>
            <div><Link to="/people" state={{ connect: true }} className="btn btn-main">Connect a person</Link></div>
          </section>
          <LearnRows />
        </div>
        <aside className="col-side first">
          <YourDevices devices={devices} now={now} agents />
        </aside>
      </div>
      <SixLines folder={folder || "hop-shared"} />
    </main>
  );
}

export function Home() {
  const now = useNow();
  const mode = useMode();
  const [params, setParams] = useSearchParams();
  const me = useMe().data;
  const localQ = useLocal(hasDoor(mode));
  const waitingQ = useWaiting();
  const grantsQ = useGrants();
  const latelyQ = useActivity({ side: "all", state: "allowed,denied,lapsed,ran,failed", limit: 4 });
  const devicesQ = useDevices();
  const devices = devicesQ.data?.devices ?? [];
  const resourcesQ = useResources();
  const peopleQ = useConnections();
  const { revoke, isGone, withGone } = useRevokeGrant<Grant>();
  const [opened, setOpened] = useState<"people" | "agents" | null>(null);

  if (waitingQ.error) return <Failed error={waitingQ.error} />;
  if (localQ.data?.welcome) return <Navigate to="/welcome" replace />;
  if (!me || (hasDoor(mode) && localQ.isPending) || [waitingQ, grantsQ, latelyQ, resourcesQ, peopleQ].some((q) => q.isPending)) return null;

  const reqs = waitingQ.data?.requests ?? [];
  const agents = waitingQ.data?.proposals ?? []; // an older server sends none
  const n = reqs.length + agents.length;
  const open = withGone((grantsQ.data?.grants ?? []).filter((g) => isLive(g.ends_at, now))).sort(soonestFirst);
  const openN = open.filter((g) => !isGone(g.id)).length;
  const lately = latelyQ.data?.items ?? [];
  const people = peopleQ.data?.connections;
  const resources = resourcesQ.data?.resources;
  const somethingOn = !!resources?.some(isOn);
  if (people && resources && !n && !open.length && !lately.length && (!people.some((c) => c.state === "connected") || !somethingOn))
    return <FirstHome me={me} now={now} somethingOn={somethingOn} devices={devices} />;

  // the devices are not among the four asked for, so no burst of requests pushes one out
  const lines = [
    ...lately.map((i) => ({ id: i.id, s: latelyLine(i, me.username), ruleId: i.rule?.id, at: i.decided_at ?? i.created_at, to: `/activity?side=${i.side}&open=${i.id}`, room: "Activity" })),
    ...joinedLately(devicesQ.data, now).map((d) => ({ id: d.id, s: joinedLine(d), ruleId: undefined, at: d.created_at, to: joinedPath(d), room: "Devices" })),
  ].sort((a, b) => Date.parse(b.at) - Date.parse(a.at));

  const picked = params.get("waiting");
  const opens = openTab(opened, reqs.length, agents.length);
  if (opens !== opened) setOpened(opens); // kept: the next poll must not swap the cards
  const tab = picked === "people" || picked === "agents" ? picked : opens;
  const all = params.has("all");
  const go = (p: Record<string, string>) => setParams(p, { replace: true });
  const cards = tab === "people"
    ? reqs.map((r) => <RequestCard key={r.id} r={r} now={now} />)
    : agents.map((p) => <AgentCard key={p.id} p={p} now={now} />);
  const tabs: [string, string, number][] = [["people", "From people", reqs.length], ["agents", "From your agents", agents.length]];
  return (
    <main className="page">
      <Heading title={`${greeting(now)}, ${firstOf(me)}.`}>
        {n ? <><strong>{n}</strong> {n === 1 ? "request waits on you." : "requests wait on you."}</> : "Nothing waits on you."}{" "}
        {openN ? <><strong>{openN}</strong> {openN === 1 ? "live grant." : "live grants."}</> : "No live grants."}
      </Heading>
      <div className="cols">
        <div className="col-main">
          <section aria-label="Waiting on you" className="section">
            <SectionHead label={`Waiting on you · ${n}`} />
            {n ? (
              <>
                <div role="tablist" aria-label="Who is asking" className="tabs waiting-tabs">
                  {tabs.map(([k, label, count]) => (
                    <button key={k} id={`waiting-${k}`} type="button" role="tab" aria-selected={tab === k} className="tab" onClick={() => go({ waiting: k })}>
                      {label}<span className="tab-count">{count}</span>
                    </button>
                  ))}
                </div>
                <div role="tabpanel" aria-labelledby={`waiting-${tab}`} className="section">
                  {all ? cards : cards.slice(0, SHOW)}
                  {cards.length > SHOW && (
                    // one row, so the focus stays on the button when Show all turns into Show fewer
                    <div className="more" style={all ? { marginLeft: -4 } : undefined}>
                      {!all && tab === "people" && (
                        <span aria-hidden="true" className="more-marks">
                          {reqs.slice(SHOW).map((r) => <Avatar key={r.id} p={r.person} size={28} />)}
                        </span>
                      )}
                      {!all && <span className="more-n">{cards.length - SHOW} more</span>}
                      <LinkButton className="small" aria-expanded={all}
                        aria-label={all ? undefined : `Show all ${cards.length} requests from ${tab === "people" ? "people" : "your agents"}`}
                        onClick={() => go(all ? { waiting: tab } : { waiting: tab, all: "1" })}>
                        {all ? "Show fewer" : "Show all"}
                      </LinkButton>
                    </div>
                  )}
                  {!cards.length && <Empty>{tab === "people" ? "No one is waiting." : "Nothing from your agents."}</Empty>}
                </div>
              </>
            ) : (
              <Empty>Nothing waits on you.</Empty>
            )}
          </section>
          <section aria-label="Live grants" className="section">
            <SectionHead label={`Live grants · ${openN}`} to="/people" link="People" />
            {open.map((g) => <OpenLine key={g.id} g={g} now={now} gone={isGone(g.id)} onRevoke={() => revoke(g)} />)}
            {!open.length && <Empty>No live grants.</Empty>}
          </section>
          <LearnRows />
        </div>
        <aside aria-label="Lately and your devices" className="col-side">
          {lines.length > 0 && (
            <section aria-label="Lately" className="section tight">
              <SectionHead label="Lately" to="/activity" link="All activity" />
              <ul className="lines">
                {lines.map((l) => (
                  <li key={l.id} className="opens">
                    <span className="line-text"><Sentence s={l.s} quiet ruleId={l.ruleId} /></span>
                    <Link className="line-meta" to={l.to}>{when(l.at, now)}<span className="sr-only">, open in {l.room}</span></Link>
                  </li>
                ))}
              </ul>
            </section>
          )}
          <YourDevices devices={devices} now={now} />
        </aside>
      </div>
    </main>
  );
}
