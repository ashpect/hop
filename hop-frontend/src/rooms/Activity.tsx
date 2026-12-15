// Activity (hop-design.md 6.6, 04-grants.md): everything that was requested
// and answered, in time order. Hop in is what others requested of the owner;
// Hop out is what the owner's agents requested of others. One search across
// people, resources and words. A row opens in place; "See details" opens the
// exchange on its own page. ?side=out, ?open=<id> and ?q=<words> come from a
// person's page.
import { useEffect, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { activitySummary, itemMatches } from "../lib/activity";
import { useActivity } from "../lib/queries";
import { useNow } from "../lib/useTick";
import { ExchangeList } from "../ui/Exchange";
import { Icon } from "../ui/marks";
import { Failed, Heading } from "../ui/parts";

type Side = "in" | "out";
const TABS: [Side, string][] = [["in", "Hop in"], ["out", "Hop out"]];

export function Activity() {
  const now = useNow();
  const [params] = useSearchParams();
  const [side, setSide] = useState<Side>(params.get("side") === "out" ? "out" : "in");
  const [q, setQ] = useState(params.get("q") ?? "");
  const [open, setOpen] = useState<string | null>(params.get("open"));
  // ponytail: the 200 newest of each side; a page past them comes when a log outgrows it
  const inQ = useActivity({ side: "in", limit: 200 });
  const outQ = useActivity({ side: "out", limit: 200 });
  const loaded = !!inQ.data && !!outQ.data;

  // arriving with ?open=<id>: show that row
  useEffect(() => {
    const id = params.get("open");
    if (loaded && id) setTimeout(() => document.getElementById(`x-${id}`)?.scrollIntoView({ block: "center" }), 0);
  }, [loaded, params]);

  if (inQ.error) return <Failed error={inQ.error} />;
  if (!inQ.data || !outQ.data) return null;
  const lists = { in: inQ.data.items, out: outQ.data.items };
  const hits = (s: Side) => lists[s].filter((i) => itemMatches(i, q, now));
  const rows = hits(side);

  return (
    <main className="page wide">
      <Heading title="Activity." size="room-h">{activitySummary(lists[side], now)}</Heading>
      <div className="tabs-bar">
        <div role="tablist" aria-label="Show" className="tabs">
          {TABS.map(([s, label]) => (
            <button key={s} type="button" role="tab" aria-selected={side === s} className="tab" onClick={() => { setSide(s); setOpen(null); }}>
              {label}<span className="tab-count">{hits(s).length}</span>
            </button>
          ))}
        </div>
        <div className="tools">
          <label className="search wide">
            {Icon.search()}
            <input type="search" aria-label="Search the activity" placeholder="A person, a resource, a word" value={q} onChange={(e) => setQ(e.target.value)} />
          </label>
        </div>
      </div>

      <section aria-label={side === "in" ? "Hop in" : "Hop out"} className="xlist">
        <ExchangeList items={rows} open={open} onOpen={setOpen} now={now} />
        {!rows.length && (
          <p className="x-none">
            {q.trim() ? <>Nothing matches “{q.trim()}”.</> : side === "in" ? "Nobody has requested anything of you yet." : "Your agents have not requested anything yet."}
          </p>
        )}
      </section>
    </main>
  );
}
