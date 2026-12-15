// Home (hop-design.md 6.1): the owner's four questions in one look. Waiting
// on you (the first two cards, answerable here), Open now (every live grant,
// soonest to end first, decision 21 and 36), Lately, and the devices. When
// the owner has nobody and shares nothing yet, Home is the first run.
import { Link } from "react-router-dom";
import type { Grant } from "../api/types";
import { useActivity, useConnections, useDevices, useGrants, useMe, useResources, useRevokeGrant, useWaiting, soonestFirst } from "../lib/queries";
import { isOn } from "../lib/resources";
import { greeting, isLive, when } from "../lib/time";
import { useNow } from "../lib/useTick";
import { deviceState, firstOf, reachable } from "../lib/words";
import { Avatar, Dot } from "../ui/marks";
import { OpenLine } from "../ui/OpenLine";
import { Empty, Failed, Heading, SectionHead } from "../ui/parts";
import { RequestCard } from "../ui/RequestCard";
import { Sentence } from "../ui/Sentence";
import { FirstRun } from "./FirstRun";

/** cards shown on Home; the rest wait behind "n more" */
const SHOW = 2;

export function Home() {
  const now = useNow();
  const me = useMe().data;
  const waitingQ = useWaiting();
  const grantsQ = useGrants();
  const lately = useActivity({ side: "all", state: "allowed,denied,lapsed,ran,failed", limit: 4 }).data;
  const devices = useDevices().data;
  const resourcesQ = useResources();
  const peopleQ = useConnections();
  const { revoke, isGone, withGone } = useRevokeGrant<Grant>();

  if (waitingQ.error) return <Failed error={waitingQ.error} />;
  if (!me || [waitingQ, grantsQ, resourcesQ, peopleQ].some((q) => q.isPending)) return null;

  const reqs = waitingQ.data?.requests ?? [];
  const open = withGone((grantsQ.data?.grants ?? []).filter((g) => isLive(g.ends_at, now))).sort(soonestFirst);
  const openN = open.filter((g) => !isGone(g.id)).length;
  const people = peopleQ.data?.connections;
  const resources = resourcesQ.data?.resources;
  // The first run: the owner has nobody and shares nothing yet (6.8).
  if (people && resources && !people.some((c) => c.state === "connected") && !resources.some(isOn) && !reqs.length && !openN)
    return <FirstRun />;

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
        </div>
        <aside aria-label="Lately and your devices" className="col-side">
          {!!lately?.items.length && (
            <section aria-label="Lately" className="section tight">
              <SectionHead label="Lately" to="/activity" link="All activity" />
              <ul className="lines">
                {lately.items.map((i) => (
                  <li key={i.id}>
                    <span className="line-text"><Sentence s={i.line} quiet ruleId={i.rule?.id} /></span>
                    <span className="line-meta">{when(i.decided_at ?? i.created_at, now)}</span>
                  </li>
                ))}
              </ul>
            </section>
          )}
          {!!devices?.devices.length && (
            <section aria-label="Your devices" className="section tight">
              <SectionHead label="Your devices" to="/devices" link="Devices" />
              <ul className="lines devs">
                {devices.devices.map((d) => (
                  <li key={d.id}>
                    <Dot up={reachable(d)} />
                    <strong>{d.name}</strong>
                    <span>{deviceState(d, now)}</span>
                  </li>
                ))}
              </ul>
            </section>
          )}
        </aside>
      </div>
    </main>
  );
}
