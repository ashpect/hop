// The top menu (hop-design.md 5.1), the same on every screen: the logo, the
// rooms in fixed order, the amber count on Requests when something waits,
// the status pill with the devices online now, and the owner's mark with the
// account menu. The learn pages count as Home.
import { useEffect, useRef, useState } from "react";
import { Link, useLocation } from "react-router-dom";
import { api } from "../api";
import { errorText } from "../api/http";
import type { Me } from "../api/types";
import { toast } from "../components/Toast";
import { useDevices, useMe, useSignOut, useWaiting } from "../lib/queries";
import { hasDoor, useMode } from "../lib/mode";
import { firstOf, nameOf } from "../lib/words";
import { initial, tint } from "../lib/tint";
import { Dot } from "./marks";
import { MainButton } from "./parts";

const ROOMS: [string, string][] = [
  ["/", "Home"], ["/requests", "Requests"], ["/resources", "Resources"], ["/people", "People"],
  ["/rules", "Rules"], ["/activity", "Activity"], ["/devices", "Devices"],
];

export function Menu() {
  const { pathname } = useLocation();
  const w = useWaiting().data;
  const waiting = (w?.requests.length ?? 0) + (w?.proposals?.length ?? 0); // people's and the agents' own
  const devices = useDevices().data?.devices;
  const online = devices?.filter((d) => d.online).length ?? 0;
  const here = (to: string) =>
    to === "/" ? pathname === "/" || pathname.startsWith("/learn")
    : pathname.startsWith(to) || (to === "/requests" && pathname.startsWith("/proposals")); // an agent's request is in Requests
  return (
    <nav aria-label="Rooms" className="menu">
      <div className="menu-left">
        <Link to="/" className="logo">hop<span>.</span></Link>
        <div className="rooms">
          {ROOMS.map(([to, name]) => (
            <Link key={to} to={to} className="room" aria-current={here(to) ? "page" : undefined}>
              {name}
              {to === "/requests" && waiting > 0 && (
                <span className="badge">{waiting}<span className="sr-only"> waiting</span></span>
              )}
            </Link>
          ))}
        </div>
      </div>
      <div className="menu-right">
        {devices && (
          <Link to="/devices" className={"status-pill" + (online ? "" : " down")}>
            <Dot up={online > 0} small />
            {online} {online === 1 ? "device" : "devices"}
          </Link>
        )}
        <Owner />
      </div>
    </nav>
  );
}

/** the owner's mark, and the account menu under it (design: IconMenu). It
    closes on Escape, on a click outside it, and after a choice. */
function Owner() {
  const me = useMe().data;
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  const btn = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (!open) return;
    const away = (e: MouseEvent) => !box.current?.contains(e.target as Node) && setOpen(false);
    const esc = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      setOpen(false);
      btn.current?.focus();
    };
    document.addEventListener("mousedown", away);
    document.addEventListener("keydown", esc);
    return () => {
      document.removeEventListener("mousedown", away);
      document.removeEventListener("keydown", esc);
    };
  }, [open]);
  if (!me) return null;
  const [bg, ink] = tint(me.username);
  return (
    <div ref={box} className="acct-wrap">
      <button ref={btn} type="button" className="owner-btn" aria-label={`${firstOf(me)}, your account`} aria-expanded={open} onClick={() => setOpen(!open)}>
        <span aria-hidden="true" className="owner" style={{ background: bg, color: ink }}>{initial(nameOf(me))}</span>
      </button>
      {open && <AccountMenu me={me} onDone={() => setOpen(false)} />}
    </div>
  );
}

/** the Hop app's question in place of Sign out (the menu's, Settings'): a
    group named by it, with the focus on Stay */
export function SignOutAsk({ out, onStay, className }: { out: { busy: boolean; go: () => void }; onStay: () => void; className: string }) {
  const q = "Sign out on this Mac?";
  return (
    <div role="group" aria-label={q} className={className}>
      <div>
        <strong>{q}</strong> <span>What lives here can’t be reached until you sign in again. Nothing is deleted.</span>
      </div>
      <div className="acct-acts">
        <MainButton className="small-btn" disabled={out.busy} onClick={out.go}>Sign out</MainButton>
        <button type="button" className="btn-quiet" autoFocus onClick={onStay}>Stay</button>
      </div>
    </div>
  );
}

/** name and username; Settings; Open hop folder (with a door); How hop works;
    Sign out, which the Hop app asks about first (useSignOut) */
export function AccountMenu({ me, onDone }: { me: Me; onDone: () => void }) {
  const mode = useMode();
  const out = useSignOut();
  // null until asked; false after Stay, so Sign out takes the focus back
  const [asking, setAsking] = useState<boolean | null>(null);
  if (asking && out)
    return (
      <div className="acct">
        <SignOutAsk out={out} onStay={() => setAsking(false)} className="acct-out" />
      </div>
    );
  const openFolder = () => {
    void api.openFolder().catch((e) => toast(errorText(e), "err"));
    onDone();
  };
  return (
    <div className="acct">
      <div className="acct-who">
        <strong>{nameOf(me)}</strong>
        <span>{me.username}</span>
      </div>
      <div className="acct-list">
        <Link to="/settings" className="acct-item" onClick={onDone}>Settings</Link>
        {hasDoor(mode) && <button type="button" className="acct-item" onClick={openFolder}>Open hop folder</button>}
        <Link to="/learn/hop" className="acct-item" onClick={onDone}>How hop works</Link>
      </div>
      {out && (
        <div className="acct-list">
          <button type="button" className="acct-item" autoFocus={asking === false} onClick={() => (out.ask ? setAsking(true) : out.go())}>Sign out</button>
        </div>
      )}
    </div>
  );
}
