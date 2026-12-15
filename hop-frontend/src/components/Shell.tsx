// Shell — the signed-in frame: wordmark, the five doors + Home, the honest
// agent chip (last successful contact, never a heartbeat), and the avatar.
import { NavLink, Outlet, useNavigate } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { getDaemon } from "../api/daemon";
import { useSession } from "../lib/auth";
import { signOutEverywhere } from "../lib/sso";
import { POLL_MS } from "../lib/config";
import { ago } from "../lib/format";
import { Avatar } from "./Avatar";
import { useState } from "react";

const TABS: { to: string; label: string }[] = [
  { to: "/home", label: "Home" },
  { to: "/people", label: "People" },
  { to: "/discover", label: "Discover" },
  { to: "/rules", label: "Rules" },
  { to: "/activity", label: "Activity" },
  { to: "/sharing", label: "Sharing" },
  { to: "/agent", label: "Agent" },
];

function AgentChip() {
  const { data, isFetched } = useQuery({
    queryKey: ["daemon"],
    queryFn: getDaemon,
    refetchInterval: POLL_MS,
    retry: false,
  });
  // no data knows nothing, so never "not connected": blank until the first answer, then "couldn't
  // check". Not isLoadingError, which a re-poll with no data clears while it runs
  if (data === undefined) return isFetched ? <span className="agent-chip off">Agent · couldn’t check</span> : null;
  if (!data.registered) {
    return <span className="agent-chip off">Agent · not connected</span>;
  }
  const seen = data.last_seen;
  return (
    <span className={"agent-chip " + (seen ? "on" : "off")}>
      <span className="dot green" style={{ width: 7, height: 7, background: seen ? "var(--green)" : "var(--ink-faint)" }} />
      {seen ? `Agent · last contact ${ago(seen)}` : "Agent · no contact yet"}
    </span>
  );
}

export function Shell() {
  const session = useSession();
  const navigate = useNavigate();
  const [menu, setMenu] = useState(false);

  return (
    <div>
      <header className="topbar">
        <div className="topbar-left">
          <NavLink to="/home" className="wordmark">
            hop<b>.</b>
          </NavLink>
          <nav className="topnav" aria-label="primary">
            {TABS.map((t) => (
              <NavLink key={t.to} to={t.to} className={({ isActive }) => (isActive ? "active" : "")}>
                {t.label}
              </NavLink>
            ))}
          </nav>
        </div>
        <div style={{ display: "flex", alignItems: "center", gap: 18, position: "relative" }}>
          <AgentChip />
          <button
            onClick={() => setMenu((m) => !m)}
            aria-label="account menu"
            style={{ display: "flex", borderRadius: 999 }}
          >
            <Avatar name={session?.name || session?.username || "?"} size={34} />
          </button>
          {menu && (
            <div className="pop" style={{ position: "absolute", top: 46, right: 0, padding: "14px 18px", width: 220, zIndex: 30 }}>
              <div style={{ fontWeight: 600, fontSize: 14.5 }}>{session?.name || session?.username}</div>
              <div style={{ fontSize: 12.5, color: "var(--ink-muted)", marginTop: 2 }}>@{session?.username}</div>
              <button
                className="pill outline sm"
                style={{ marginTop: 14, width: "100%", justifyContent: "center" }}
                onClick={() => {
                  // Drops the hop JWT synchronously, then Clerk's session too
                  // if one exists — otherwise Google would sign us straight
                  // back in on the next page load.
                  void signOutEverywhere();
                  navigate("/signin");
                }}
              >
                Sign out
              </button>
            </div>
          )}
        </div>
      </header>
      <main className="page">
        <Outlet />
      </main>
    </div>
  );
}
