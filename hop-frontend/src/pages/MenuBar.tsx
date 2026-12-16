// /menu, the popover of the Hop app's menu bar item (hop-design.md 5.11 and
// 6.9, design/app-canvas/Notif.dc.html): what waits, each with its answer,
// and "Open hop". No menu and no page around the card. The shell sizes the
// popover to the height this page posts (postHeight, lib/mode.ts).
import { useEffect, useRef, useState } from "react";
import { Navigate, useNavigate } from "react-router-dom";
import { api } from "../api";
import type { Period, WaitingRequest } from "../api/types";
import { errorText } from "../api/http";
import { toast } from "../components/Toast";
import { useSession } from "../lib/auth";
import { openPage, postHeight, useMode } from "../lib/mode";
import { useChange, useDecide, useWaiting } from "../lib/queries";
import { nameOf } from "../lib/words";
import { Avatar } from "../ui/marks";
import { MainButton, StopButton } from "../ui/parts";
import { Words } from "../ui/Sentence";

/** the small clock before Allow: a ring with a dot for once, a part-filled
    circle for a time, a full accent disc for forever (5.11) */
const Clock = ({ period }: { period: Period }) => <span aria-hidden="true" className={`clock ${period}`} />;

function Row({ r, busy, onAnswer }: { r: WaitingRequest; busy: boolean; onAnswer: (a: "allow" | "deny") => void }) {
  const [open, setOpen] = useState(false);
  const asked = r.inputs.question ?? r.inputs.instruction;
  return (
    <li className="mrow">
      <Avatar p={r.person} size={30} />
      <div className="mtext">
        <div className="mname">{nameOf(r.person)}</div>
        <div className="mmeta"><em className="mact">{r.action}</em> · {r.resource.name} · {r.allow_words}</div>
        {asked && (
          // an ask's question or a write's instruction: one clipped line, the whole of it on a click
          <button type="button" className={"mask" + (open ? " open" : "")} aria-expanded={open} title={open ? undefined : asked} onClick={() => setOpen(!open)}>
            “<Words text={asked} />”
          </button>
        )}
      </div>
      <MainButton className="mallow" aria-label={`Allow, ${r.allow_words}`} disabled={busy} onClick={() => onAnswer("allow")}>
        <Clock period={r.period} />Allow
      </MainButton>
      <StopButton disabled={busy} onClick={() => onAnswer("deny")}>Deny</StopButton>
    </li>
  );
}

export function MenuBar() {
  const mode = useMode();
  const session = useSession();
  const navigate = useNavigate();
  const card = useRef<HTMLDivElement>(null);
  const ready = mode.kind !== "setup" && mode.kind !== "busy" && !(mode.kind === "standalone" && !session);
  const waiting = useWaiting(ready);
  const decide = useDecide();
  const accept = useChange((u: string) => api.acceptConnection(u), (p) => toast(`${nameOf(p)} is now a connection.`, "ok"));
  const decline = useChange((u: string) => api.declineConnection(u));

  // the popover has no page around it: only the card shows
  useEffect(() => {
    document.documentElement.classList.add("popover");
    return () => document.documentElement.classList.remove("popover");
  }, []);
  // tell the shell how tall the card is whenever that changes
  useEffect(() => (card.current ? postHeight(card.current) : undefined), []);

  if (mode.kind === "standalone" && !session) return <Navigate to="/signin" replace />;

  const reqs = waiting.data?.requests ?? [];
  const wishes = waiting.data?.connections ?? [];
  const n = reqs.length + wishes.length;
  const busy = decide.isPending || accept.isPending || decline.isPending;
  const quiet =
    mode.kind === "setup" ? "hop is not set up on this Mac yet." :
    mode.kind === "busy" ? "hop is already running on this Mac, in a terminal." :
    waiting.error ? errorText(waiting.error) : waiting.data ? "Nothing waits on you." : "";

  return (
    <div ref={card} className="mcard">
      <div className="mhead">
        {n > 0 ? (
          <span className="mcount"><span aria-hidden="true" className="dot amber pulse" />{n} waiting</span>
        ) : (
          <span className="mquiet">{quiet}</span>
        )}
        <a className="link small" href="/requests" onClick={(e) => { e.preventDefault(); openPage(mode.kind === "setup" || mode.kind === "busy" ? "/" : "/requests", navigate); }}>
          Open hop
        </a>
      </div>
      {n > 0 && (
        <ul className="mlist">
          {reqs.map((r) => (
            <Row key={r.id} r={r} busy={busy} onAnswer={(answer) => decide.mutate({ id: r.id, answer })} />
          ))}
          {wishes.map((w) => (
            <li key={w.username} className="mrow">
              <Avatar p={w} size={30} />
              <div className="mtext">
                <div className="mname">{nameOf(w)}</div>
                <div className="mmeta">wants to connect · @{w.username}</div>
              </div>
              <MainButton className="mallow" disabled={busy} onClick={() => accept.mutate(w.username)}>Accept</MainButton>
              <StopButton disabled={busy} onClick={() => decline.mutate(w.username)}>Decline</StopButton>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
