// One exchange in Activity (hop-design.md 6.6): a row with the time, who,
// "resource · action" and the start of the answer, that opens in place as a
// short conversation: what the agent asked on the left, what the resource
// answered on the right, in green, or in red or amber when it did not go
// through (04-grants.md: "Nothing ran and nothing went back.").
import { Fragment } from "react";
import { Link } from "react-router-dom";
import type { ActivityItem } from "../api/types";
import { answeredBy, askedBy, dayLabel, noQuestion, outcome, preview, questionNo, rowWhat, rowWho } from "../lib/activity";
import { clock } from "../lib/time";
import { upperFirst } from "../lib/words";
import { AgentMark, Avatar, Icon } from "./marks";
import { Words } from "./Sentence";

/** the foot of the answer: what never left, or that nothing ran */
function foot(i: ActivityItem): string {
  if (i.side === "out") return "";
  const o = outcome(i);
  if (o === "stop" || o === "wait") return "Nothing ran and nothing went back.";
  return o === "ok" && i.action === "ask" ? "The file itself never left." : "";
}

/** the two sides of one exchange */
export function ExchangeTalk({ i }: { i: ActivityItem }) {
  const o = outcome(i);
  const text = i.inputs.question ?? i.inputs.instruction;
  const params = Object.entries(i.inputs.params ?? {});
  const f = foot(i);
  return (
    <>
      <div className="x-side x-ask">
        <span className="x-label">{askedBy(i)}</span>
        <div className="x-bubble">
          {text ? (
            <span className="x-q">“<Words text={text} />”</span>
          ) : params.length ? (
            <span className="chips">
              {params.map(([k, v]) => <span key={k} className="chip"><span>{upperFirst(k.replace(/_/g, " "))}</span>{v}</span>)}
            </span>
          ) : (
            <span className="x-plain">{noQuestion(i.action)}</span>
          )}
          {i.question_no !== null && i.side === "in" && <span className="x-note">{questionNo(i.question_no, i.budget)}</span>}
        </div>
      </div>
      <div className="x-side x-reply">
        <span className="x-label">{answeredBy(i)}</span>
        <div className={"x-bubble " + o}>
          <span className="x-back"><Words text={preview(i)} /></span>
          {f && <span className="x-foot">{f}</span>}
        </div>
      </div>
    </>
  );
}

export function ExchangeRow({ i, open, onToggle }: { i: ActivityItem; open: boolean; onToggle: () => void }) {
  const o = outcome(i);
  return (
    <div id={`x-${i.id}`} className={"xrow" + (open ? " opened" : "") + (o === "ok" ? "" : " not") + (i.side === "out" ? " side-out" : "")}>
      <button type="button" className="xrow-btn" aria-expanded={open} onClick={onToggle}>
        <span className="x-time">{clock(i.created_at)}</span>
        {i.side === "out" ? <AgentMark name={i.agent || "agent"} size={30} /> : <Avatar p={i.person} size={30} />}
        <span className="x-who">{rowWho(i)}</span>
        <span className="x-what"><Words text={rowWhat(i)} /></span>
        <span className="x-prev">
          <span aria-hidden="true" className={"dot " + o} />
          <span className="x-prev-text"><Words text={preview(i)} /></span>
        </span>
        {open ? Icon.up() : Icon.down("#756A5C", 16)}
      </button>
      {open && (
        <div className="x-open">
          <ExchangeTalk i={i} />
          {i.side === "in" && <Link className="link small x-page" to={`/activity/${i.id}`}>See details</Link>}
        </div>
      )}
    </div>
  );
}

/** exchanges grouped by day, newest first, one opened in place at a time */
export function ExchangeList({ items, open, onOpen, now, level: H = "h2" }: {
  items: ActivityItem[]; open: string | null; onOpen: (id: string | null) => void; now: number; level?: "h2" | "h3";
}) {
  return items.map((i, n) => {
    const day = dayLabel(i.created_at, now);
    return (
      <Fragment key={i.id}>
        {(n === 0 || dayLabel(items[n - 1].created_at, now) !== day) && <H className="x-day">{day}</H>}
        <ExchangeRow i={i} open={open === i.id} onToggle={() => onOpen(open === i.id ? null : i.id)} />
      </Fragment>
    );
  });
}
