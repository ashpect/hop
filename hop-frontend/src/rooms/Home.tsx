// Home (hop-design.md 6.1): the owner's four questions in one look. Waiting
// on you (the first two cards, answerable here), Open now (every live grant,
// soonest to end first, decision 21 and 36), Lately, and the devices. While
// nothing waits, nothing is open, nothing happened lately, and either nobody
// is connected or nothing is on, Home is the first Home (design: OnbHome).
// Both end with the three ways into the learn pages. While setting up the Hop
// app is not done (the door's status says welcome), Home is /welcome.
import { Link, Navigate } from "react-router-dom";
import { api } from "../api";
import type { Device, Grant, Me } from "../api/types";
import { hasDoor, useMode } from "../lib/mode";
import { useActivity, useChange, useConnections, useDevices, useGrants, useLocal, useMe, useResources, useRevokeGrant, useWaiting, soonestFirst } from "../lib/queries";
import { isOn } from "../lib/resources";
import { folderName } from "../lib/server";
import { greeting, isLive, when } from "../lib/time";
import { useNow } from "../lib/useTick";
import { deviceState, firstOf, reachable } from "../lib/words";
import { Avatar, Dot, Icon } from "../ui/marks";
import { OpenLine } from "../ui/OpenLine";
import { Empty, Failed, Heading, MainButton, SectionHead } from "../ui/parts";
import { RequestCard } from "../ui/RequestCard";
import { Sentence } from "../ui/Sentence";

/** cards shown on Home; the rest wait behind "n more" */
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
        {somethingOn ? "Nothing waits on you." : "Nothing is shared yet, and nothing waits on you."}
      </Heading>
      <div className="cols">
        <div className="cards">
          <section aria-label="Share something" className="card">
            <h2>Share something.</h2>
            <p>Put a file or a folder in {folder || "the hop folder on your Mac"}. The people you connect to can request it, and nothing is given until you allow it.</p>
            {folder && <div><MainButton disabled={open.isPending} onClick={() => open.mutate()}>Open {folder}</MainButton></div>}
          </section>
          <section aria-label="Connect a person" className="card">
            <h2>Connect a person.</h2>
            <p>By their username. They see what is on in Resources and can request it.</p>
            <div><Link to="/people" state={{ connect: true }} className="btn btn-main">Connect a person</Link></div>
          </section>
          <LearnRows />
        </div>
        <aside className="col-side first">
          <YourDevices devices={devices} now={now} agents />
        </aside>
      </div>
    </main>
  );
}

export function Home() {
  const now = useNow();
  const mode = useMode();
  const me = useMe().data;
  const localQ = useLocal(hasDoor(mode));
  const waitingQ = useWaiting();
  const grantsQ = useGrants();
  const latelyQ = useActivity({ side: "all", state: "allowed,denied,lapsed,ran,failed", limit: 4 });
  const devices = useDevices().data?.devices ?? [];
  const resourcesQ = useResources();
  const peopleQ = useConnections();
  const { revoke, isGone, withGone } = useRevokeGrant<Grant>();

  if (waitingQ.error) return <Failed error={waitingQ.error} />;
  if (localQ.data?.welcome) return <Navigate to="/welcome" replace />;
  if (!me || (hasDoor(mode) && localQ.isPending) || [waitingQ, grantsQ, latelyQ, resourcesQ, peopleQ].some((q) => q.isPending)) return null;

  const reqs = waitingQ.data?.requests ?? [];
  const open = withGone((grantsQ.data?.grants ?? []).filter((g) => isLive(g.ends_at, now))).sort(soonestFirst);
  const openN = open.filter((g) => !isGone(g.id)).length;
  const lately = latelyQ.data?.items ?? [];
  const people = peopleQ.data?.connections;
  const resources = resourcesQ.data?.resources;
  const somethingOn = !!resources?.some(isOn);
  if (people && resources && !reqs.length && !open.length && !lately.length && (!people.some((c) => c.state === "connected") || !somethingOn))
    return <FirstHome me={me} now={now} somethingOn={somethingOn} devices={devices} />;

  const rest = reqs.slice(SHOW);
  return (
    <main className="page">
      <Heading title={`${greeting(now)}, ${firstOf(me)}.`}>
        {reqs.length ? <><strong>{reqs.length}</strong> {reqs.length === 1 ? "request waits on you." : "requests wait on you."}</> : "Nothing waits on you."}{" "}
        {openN ? <><strong>{openN}</strong> {openN === 1 ? "thing is open." : "things are open."}</> : "Nothing is open."}
      </Heading>
      <div className="cols">
        <div className="col-main">
          <section aria-label="Waiting on you" className="section">
            <SectionHead label={`Waiting on you · ${reqs.length}`} to="/requests" link="All requests" />
            {reqs.slice(0, SHOW).map((r) => <RequestCard key={r.id} r={r} now={now} />)}
            {rest.length > 0 && (
              <div className="more">
                <span aria-hidden="true" className="more-marks">
                  {rest.map((r) => <Avatar key={r.id} p={r.person} size={28} />)}
                </span>
                <Link className="link small" to="/requests" aria-label={`${rest.length} more ${rest.length === 1 ? "request" : "requests"}`}>
                  {rest.length} more
                </Link>
              </div>
            )}
            {!reqs.length && <Empty>Nothing waits on you.</Empty>}
          </section>
          <section aria-label="Open now" className="section">
            <SectionHead label={`Open now · ${openN}`} to="/people" link="People" />
            {open.map((g) => <OpenLine key={g.id} g={g} now={now} gone={isGone(g.id)} onRevoke={() => revoke(g)} />)}
            {!open.length && <Empty>Nothing is open.</Empty>}
          </section>
          <LearnRows />
        </div>
        <aside aria-label="Lately and your devices" className="col-side">
          {lately.length > 0 && (
            <section aria-label="Lately" className="section tight">
              <SectionHead label="Lately" to="/activity" link="All activity" />
              <ul className="lines">
                {lately.map((i) => (
                  <li key={i.id}>
                    <span className="line-text"><Sentence s={i.line} quiet ruleId={i.rule?.id} /></span>
                    <span className="line-meta">{when(i.decided_at ?? i.created_at, now)}</span>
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
