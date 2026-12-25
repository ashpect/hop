// People (hop-design.md 6.4, 05-onboarding.md step 7): who is connected, what
// each holds, and what each wants. A wish to connect shows at the top with
// Accept and Decline (05 open point 4). It opens on everyone; one Filter
// button shows only those who have access, or only those who have none. One
// search, and "Connect a person": search a username, ask to connect, and the
// other person accepts (decision 27). A row opens the person.
import { useState, type FormEvent } from "react";
import { Link, useLocation } from "react-router-dom";
import { api } from "../api";
import { ApiError, errorText } from "../api/http";
import type { PersonState } from "../api/types";
import { toast } from "../components/Toast";
import { PEOPLE_CAP, holdText, peopleCounts, peopleInView, peopleRows, peopleSummary, waitText, type PeopleView } from "../lib/people";
import { useChange, useConnections, useGrants, useWaiting } from "../lib/queries";
import { ago, pie, timeLeft } from "../lib/time";
import { usePopover } from "../lib/usePopover";
import { useNow } from "../lib/useTick";
import { nameOf } from "../lib/words";
import { Avatar, Icon, Pie } from "../ui/marks";
import { Failed, Heading, LinkButton, MainButton, SecondButton, StopButton } from "../ui/parts";

const FILTERS: [PeopleView, string][] = [["has", "Has access"], ["no", "No access"]];

/** the Filter button, and its panel: a row for each filter, a tick by the one
    that is on. Of these two only one can be on; a click on it takes it off */
function Filter({ view, counts, onView, pop }: { view: PeopleView; counts: Record<PeopleView, number>; onView: (v: PeopleView) => void; pop: ReturnType<typeof usePopover> }) {
  return (
    <div ref={pop.box} className="filter">
      <SecondButton ref={pop.btn} className={"filter-btn" + (view === "all" ? "" : " on")} aria-expanded={pop.open} onClick={() => pop.setOpen(!pop.open)}>
        {Icon.filter()}Filter
      </SecondButton>
      {pop.open && <FilterPanel view={view} counts={counts} onView={onView} />}
    </div>
  );
}

export const FilterPanel = ({ view, counts, onView }: { view: PeopleView; counts: Record<PeopleView, number>; onView: (v: PeopleView) => void }) => (
  <div role="group" aria-label="Show only" className="filter-panel">
    {FILTERS.map(([v, label]) => (
      <button key={v} type="button" className="acct-item" aria-pressed={view === v} onClick={() => onView(view === v ? "all" : v)}>
        {label}<span className="tab-count">{counts[v]}</span>
        {view === v && Icon.tick()}
      </button>
    ))}
  </div>
);

/** "Connect a person": find a username, then ask to connect */
function ConnectPerson({ onClose }: { onClose: () => void }) {
  const [u, setU] = useState("");
  const [found, setFound] = useState<PersonState | null>(null);
  const [miss, setMiss] = useState("");
  const [busy, setBusy] = useState(false);
  const done = (p: PersonState) => {
    setFound(p);
    toast(p.state === "connected" ? `${nameOf(p)} is now a connection.` : `Asked ${nameOf(p)} to connect. They see it in their People room.`, "ok");
  };
  const ask = useChange((name: string) => api.askToConnect(name), done);
  const accept = useChange((name: string) => api.acceptConnection(name), done);

  async function look(e: FormEvent) {
    e.preventDefault();
    if (!u.trim()) return;
    setBusy(true);
    setMiss("");
    setFound(null);
    try {
      setFound(await api.findPerson(u.trim()));
    } catch (err) {
      setMiss(err instanceof ApiError && err.status === 404 ? "No one on hop has that username." : errorText(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section aria-label="Connect a person" className="find">
      <form className="find-row" onSubmit={look}>
        <label className="search">
          {Icon.search()}
          <input type="search" aria-label="Their username" placeholder="Their username" autoComplete="off" autoFocus value={u} onChange={(e) => setU(e.target.value)} />
        </label>
        <SecondButton type="submit" disabled={busy || !u.trim()}>Find</SecondButton>
        <LinkButton className="small find-close" onClick={onClose}>Close</LinkButton>
      </form>
      {miss && <p className="find-miss">{miss}</p>}
      {found && (
        <div className="find-hit">
          <Avatar p={found} size={36} />
          <span className="find-name">
            <strong>{nameOf(found)}</strong>
            <span>@{found.username}</span>
          </span>
          {found.state === "none" && <MainButton disabled={ask.isPending} onClick={() => ask.mutate(found.username)}>Connect</MainButton>}
          {found.state === "received" && <MainButton disabled={accept.isPending} onClick={() => accept.mutate(found.username)}>Accept</MainButton>}
          <span className="find-state">
            {found.state === "sent" && "Asked. Waiting for them to accept."}
            {found.state === "received" && "They asked to connect with you."}
            {found.state === "connected" && <>Already a connection. <Link to={`/people/${found.username}`}>Open</Link></>}
            {found.state === "self" && "That is you."}
          </span>
        </div>
      )}
    </section>
  );
}

export function People() {
  const now = useNow();
  const connsQ = useConnections();
  const grantsQ = useGrants();
  const waitingQ = useWaiting();
  const [view, setView] = useState<PeopleView>("all");
  const pop = usePopover();
  const [q, setQ] = useState("");
  const [all, setAll] = useState(false);
  // "Connect a person" on the first Home opens the search at once
  const arrived = useLocation().state as { connect?: boolean } | null;
  const [adding, setAdding] = useState(!!arrived?.connect);
  const accept = useChange((u: string) => api.acceptConnection(u), (p) => toast(`${nameOf(p)} is now a connection.`, "ok"));
  const decline = useChange((u: string) => api.declineConnection(u));
  if (connsQ.error) return <Failed error={connsQ.error} />;
  if (!connsQ.data || !grantsQ.data || !waitingQ.data) return null;

  const rows = peopleRows(connsQ.data.connections, grantsQ.data.grants, waitingQ.data.requests, now);
  const counts = peopleCounts(rows, q);
  const list = peopleInView(rows, view, q);
  const on = rows.length ? FILTERS.find(([v]) => v === view) : undefined;
  const shown = all ? list : list.slice(0, PEOPLE_CAP);
  const wishes = waitingQ.data.connections;
  const sent = connsQ.data.connections.filter((c) => c.state === "sent");
  const busy = accept.isPending || decline.isPending;

  return (
    <main className="page wide">
      <div className="section">
        <div className="room-bar">
          <Heading title="People." size="room-h">{peopleSummary(rows)}</Heading>
          <div className="tools">
            <label className="search">
              {Icon.search()}
              <input type="search" aria-label="Find a person" placeholder="Find a person" value={q} onChange={(e) => setQ(e.target.value)} />
            </label>
            {rows.length > 0 && <Filter view={view} counts={counts} onView={setView} pop={pop} />}
            <SecondButton style={{ padding: "0 18px 0 14px", gap: 8 }} aria-expanded={adding} onClick={() => setAdding(!adding)}>
              {Icon.plus()}Connect a person
            </SecondButton>
          </div>
        </div>
        {adding && <ConnectPerson onClose={() => setAdding(false)} />}
      </div>

      {wishes.length > 0 && (
        <section aria-label="Wants to connect" className="section">
          <h2 className="label">Wants to connect · {wishes.length}</h2>
          {wishes.map((w) => (
            <div key={w.username} className="req">
              <div className="req-top">
                <Avatar p={w} />
                <div style={{ minWidth: 0 }}>
                  <div className="sentence"><span className="m-b m-who">{nameOf(w)}</span> wants to connect with you</div>
                  <div className="req-meta">@{w.username} · asked {ago(w.created_at, now)}</div>
                </div>
              </div>
              <div className="req-row">
                <MainButton disabled={busy} onClick={() => accept.mutate(w.username)}>Accept</MainButton>
                <StopButton disabled={busy} onClick={() => decline.mutate(w.username)}>Decline</StopButton>
              </div>
            </div>
          ))}
        </section>
      )}

      {on && (
        <div className="filter-on">
          <button type="button" className="filter-chip" aria-label={`Stop showing only: ${on[1]}`} onClick={() => { setView("all"); pop.btn.current?.focus(); }}>
            <span>{on[1]}{Icon.x()}</span>
          </button>
        </div>
      )}
      <span role="status" className="sr-only">{on && `${list.length} of ${rows.length} people`}</span>

      {rows.length > 0 && (
        <section aria-label="People" className="glance">
          <div aria-hidden="true" className="glance-cols pcols">
            <span className="pc1">Person</span>
            <span className="pc2">Holds now</span>
            <span className="pc3">Waiting on you</span>
            <span className="pc4">Last asked</span>
            <span className="c5" />
          </div>
          {shown.map((r) => {
            const h = r.holds[0];
            const w = r.waiting[0];
            return (
              <Link key={r.person.username} to={`/people/${r.person.username}`} className="row prow">
                <span className="pc1">
                  <Avatar p={r.person} size={36} />
                  <span className="pname">
                    <span>{nameOf(r.person)}</span>
                    <span>@{r.person.username}</span>
                  </span>
                </span>
                <span className="pc2">
                  {h ? (
                    <>
                      <span className="ptext">{holdText(h)}</span>
                      <span className="hold-left"><Pie background={h.period === "once" ? null : pie(h.created_at, h.ends_at, now)} />{timeLeft(h, now)}</span>
                      {r.holds.length > 1 && <span className="small-meta">+{r.holds.length - 1} more</span>}
                    </>
                  ) : (
                    <span className="ptext none">Nothing</span>
                  )}
                </span>
                <span className="pc3">
                  {w && (
                    <>
                      <span aria-hidden="true" className="dot s7 amber" />
                      <span className="ptext">{waitText(w)}</span>
                      {r.waiting.length > 1 && <span className="small-meta">+{r.waiting.length - 1} more</span>}
                    </>
                  )}
                </span>
                <span className="pc4">{r.lastAsked ? ago(r.lastAsked, now) : <span className="small-meta">Not yet</span>}</span>
                {Icon.right()}
              </Link>
            );
          })}
          {list.length > PEOPLE_CAP && (
            <div className="more-row" style={{ paddingLeft: 22 }}>
              <LinkButton className="small" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : "Show all"}</LinkButton>
            </div>
          )}
          {!list.length && (
            <div className="nothing in-list">
              <span>{counts.all ? "Nobody like that right now." : "Nobody here by that name."}</span>
              {on && <LinkButton className="small" onClick={() => { setView("all"); setQ(""); pop.btn.current?.focus(); }}>Show everyone</LinkButton>}
            </div>
          )}
        </section>
      )}

      {sent.length > 0 && (
        <section aria-label="Waiting for them to accept" className="section tight">
          <h2 className="label">Waiting for them to accept · {sent.length}</h2>
          <ul className="lines">
            {sent.map((c) => (
              <li key={c.username} className="sent">
                <Avatar p={c} size={28} />
                <span className="line-text"><strong>{nameOf(c)}</strong> <span className="small-meta">@{c.username} · asked {ago(c.created_at, now)}</span></span>
                <StopButton small disabled={busy} onClick={() => decline.mutate(c.username)}>Withdraw</StopButton>
              </li>
            ))}
          </ul>
        </section>
      )}
    </main>
  );
}
