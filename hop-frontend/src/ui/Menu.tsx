// The top menu (hop-design.md 5.1), the same on every screen: the logo, the
// rooms in fixed order, the amber count on Requests when something waits,
// the status pill with the devices online now, and the owner's mark.
import { useState } from "react";
import { Link, useLocation, useNavigate } from "react-router-dom";
import { useDevices, useMe, useWaiting } from "../lib/queries";
import { useMode } from "../lib/mode";
import { signOutEverywhere } from "../lib/sso";
import { nameOf } from "../lib/words";
import { initial, tint } from "../lib/tint";
import { Dot } from "./marks";

const ROOMS: [string, string][] = [
  ["/", "Home"], ["/requests", "Requests"], ["/resources", "Resources"], ["/people", "People"],
  ["/rules", "Rules"], ["/activity", "Activity"], ["/devices", "Devices"],
];

export function Menu() {
  const { pathname } = useLocation();
  const waiting = useWaiting().data?.requests.length ?? 0;
  const devices = useDevices().data?.devices;
  const online = devices?.filter((d) => d.online).length ?? 0;
  const here = (to: string) => (to === "/" ? pathname === "/" || pathname === "/welcome" : pathname.startsWith(to));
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

/** the owner's mark. On its own, the app signs in, so the mark holds Sign out. */
function Owner() {
  const me = useMe().data;
  const mode = useMode();
  const navigate = useNavigate();
  const [open, setOpen] = useState(false);
  if (!me) return null;
  const [bg, ink] = tint(me.username);
  const who = nameOf(me);
  if (mode.kind !== "standalone")
    return <span role="img" aria-label={who} className="owner" style={{ background: bg, color: ink }}>{initial(who)}</span>;
  return (
    <>
      <button type="button" className="owner" aria-label={who} aria-expanded={open} style={{ background: bg, color: ink }} onClick={() => setOpen(!open)}>
        {initial(who)}
      </button>
      {open && (
        <div className="owner-menu">
          <span>{who} ({me.username})</span>
          <button type="button" className="link small" style={{ padding: 0 }}
            onClick={() => void signOutEverywhere().then(() => navigate("/signin"))}>
            Sign out
          </button>
        </div>
      )}
    </>
  );
}
