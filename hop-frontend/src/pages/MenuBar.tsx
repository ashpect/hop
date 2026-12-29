// /menu, the popover of the Hop app's menu bar item (hop-design.md 5.11 and
// 6.9, design/app-canvas/Notif.dc.html): what waits, each with its answer,
// one line for the agents' own requests with Review (custom resources
// contract 7.9), a quiet row for a device that joined, and "Open hop". No menu
// and no page around the card. The shell sizes the popover to the height this page posts (postHeight, lib/mode.ts).
import { useEffect, useState, type MouseEvent } from "react";
import { Navigate, useNavigate } from "react-router-dom";
import { api } from "../api";
import type { Period, WaitingRequest } from "../api/types";
import { errorText } from "../api/http";
import { toast } from "../components/Toast";
import { useSession } from "../lib/auth";
import { joinedLately, joinedLine } from "../lib/lately";
import { openPage, postHeight, useMode } from "../lib/mode";
import { useChange, useDecide, useDevices, useWaiting } from "../lib/queries";
import { when } from "../lib/time";
import { useNow } from "../lib/useTick";
import { nameOf } from "../lib/words";
import { Avatar } from "../ui/marks";
import { MainButton, StopButton } from "../ui/parts";
import { Sentence, Words } from "../ui/Sentence";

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
        <div className="mmeta"><em className="mact">{r.action}</em> · {r.resource.name} · {r.allow_words} · @{r.person.username}</div>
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
  const now = useNow();
  const mode = useMode();
  const session = useSession();
  const navigate = useNavigate();
  const ready = mode.kind !== "setup" && mode.kind !== "busy" && !(mode.kind === "standalone" && !session);
  const waiting = useWaiting(ready);
  const joined = joinedLately(useDevices(ready).data?.devices ?? [], now);
  const decide = useDecide();
  const accept = useChange((u: string) => api.acceptConnection(u), (p) => toast(`${nameOf(p)} is now a connection.`, "ok"));
  const decline = useChange((u: string) => api.declineConnection(u));

  // the popover has no page around it: only the card shows
  useEffect(() => {
    document.documentElement.classList.add("popover");
    return () => document.documentElement.classList.remove("popover");
  }, []);
  // tell the shell how tall the page is whenever that changes: the card, and a failure under it
  useEffect(() => postHeight(document.body), []);

  if (mode.kind === "standalone" && !session) return <Navigate to="/signin" replace />;

  const reqs = waiting.data?.requests ?? [];
  const wishes = waiting.data?.connections ?? [];
  const agents = waiting.data?.proposals?.length ?? 0;
  const n = reqs.length + wishes.length + agents;
  const open = (to: string) => (e: MouseEvent) => {
    e.preventDefault();
    openPage(to, navigate);
  };
  const busy = decide.isPending || accept.isPending || decline.isPending;
  const quiet =
    mode.kind === "setup" ? "hop is not set up on this Mac yet." :
    mode.kind === "busy" ? "hop is already running on this Mac." :
    waiting.error ? errorText(waiting.error) : waiting.data ? "Nothing waits on you." : "";

  return (
    <div className="mcard">
      <div className="mhead">
        {n > 0 ? (
          <span className="mcount"><span aria-hidden="true" className="dot amber pulse" />{n} waiting</span>
        ) : (
          <span className="mquiet">{quiet}</span>
        )}
        <a className="link small" href="/" onClick={open("/")}>
          Open hop
        </a>
      </div>
      {n + joined.length > 0 && (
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
          {agents > 0 && (
            <li className="mrow">
              <div className="mtext magents">{agents} from your agents</div>
              <a className="link small" href="/?waiting=agents" onClick={open("/?waiting=agents")}>Review</a>
            </li>
          )}
          {joined.map((d) => (
            <li key={d.id} className="mrow">
              <div className="mtext">
                <div className="mquiet"><Sentence s={joinedLine(d)} quiet /></div>
                <div className="mmeta">{when(d.created_at, now)}</div>
              </div>
              <a className="link small" href={`/devices/${d.id}`} aria-label={`Open ${d.name}`} onClick={open(`/devices/${d.id}`)}>Open</a>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
