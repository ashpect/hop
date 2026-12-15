// People — your connections (GET /connections), the requests waiting on you
// with Accept and Decline, and the requests you sent with Cancel. Rows of your
// connections still say what each one holds of yours, from getGrants.
import { Link } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { getGrants } from "../api/access";
import { getConnections } from "../api/connections";
import { POLL_MS } from "../lib/config";
import { drain } from "../lib/format";
import { useTick } from "../lib/useTick";
import { Avatar } from "../components/Avatar";
import { ConnectButton } from "../components/ConnectButton";
import { LoadError, Section } from "../components/ui";
import type { Connection, Grant } from "../types";

function holdsLine(grants: Grant[]): string {
  if (grants.length === 0) return "holds nothing right now";
  return (
    "holds: " +
    grants
      .map((g) => `your ${g.resource_type} · ${drain(g.expires_at, g.created_at).label}`)
      .join(" · ")
  );
}

function PersonRow({ c, line, action }: { c: Connection; line: string; action?: boolean }) {
  return (
    <div style={{ padding: "18px 26px", display: "flex", alignItems: "center", gap: 14 }}>
      <Link
        to={`/people/${encodeURIComponent(c.username)}`}
        style={{ display: "flex", alignItems: "center", gap: 14, flex: 1, minWidth: 0 }}
      >
        <Avatar name={c.name || c.username} size={40} />
        <div style={{ minWidth: 0 }}>
          <div style={{ fontSize: 15.5, fontWeight: 600, color: "var(--ink)" }}>
            @{c.username}
            {c.name && (
              <span style={{ fontWeight: 400, color: "var(--ink-body)" }}> · {c.name}</span>
            )}
          </div>
          <div
            style={{
              fontSize: 13,
              color: "var(--ink-body)",
              marginTop: 2,
              overflow: "hidden",
              textOverflow: "ellipsis",
              whiteSpace: "nowrap",
            }}
          >
            {line}
          </div>
        </div>
      </Link>
      {action ? (
        <ConnectButton username={c.username} state={c.state} />
      ) : (
        <Link
          to={`/people/${encodeURIComponent(c.username)}`}
          aria-label={`open @${c.username}`}
          style={{ fontSize: 16, color: "var(--ink-muted)", flex: "none" }}
        >
          ›
        </Link>
      )}
    </div>
  );
}

export function People() {
  useTick(1000); // keep the drain labels live

  const grantsQ = useQuery({ queryKey: ["grants"], queryFn: getGrants, refetchInterval: POLL_MS });
  const connQ = useQuery({ queryKey: ["connections"], queryFn: getConnections, refetchInterval: POLL_MS });

  const all = connQ.data?.connections ?? [];
  const connected = all.filter((c) => c.state === "connected");
  const received = all.filter((c) => c.state === "received");
  const sent = all.filter((c) => c.state === "sent");
  // live grants only, as Home shows them: the list also holds ended ones (docs/contract.md)
  const grants = (grantsQ.data?.grants ?? []).filter(
    (g) => !g.expires_at || Date.parse(g.expires_at) > Date.now(),
  );
  const count = connected.length;

  return (
    <div>
      <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 20, flexWrap: "wrap" }}>
        <div>
          <div className="h-room">
            Your connections
            {connQ.data && ` · ${count}`}
          </div>
          <div className="sub-room">
            Only your connections can ask you for things. They see nothing of yours until you
            allow it.
          </div>
        </div>
        <Link to="/discover" className="pill dark" style={{ padding: "12px 24px", fontSize: 15 }}>
          Find someone
        </Link>
      </div>

      {connQ.isLoadingError && <LoadError q={connQ} style={{ marginTop: 20 }} />}

      {connQ.isSuccess && all.length === 0 && (
        <div className="empty-note" style={{ marginTop: 20 }}>
          No connections yet. Find someone on Discover and ask to connect.
        </div>
      )}

      <div style={{ display: "flex", flexDirection: "column", gap: 28, marginTop: 20 }}>
        {received.length > 0 && (
          <Section tone="amber" label={`Waiting on you · ${received.length}`}>
            <div className="card rows">
              {received.map((c) => (
                <PersonRow key={c.username} c={c} line="asks to connect with you" action />
              ))}
            </div>
          </Section>
        )}

        {count > 0 && (
          <div className="card rows">
            {connected.map((c) => (
              <PersonRow
                key={c.username}
                c={c}
                // until grants load (or when they fail) say nothing, not "holds nothing"
                line={grantsQ.data ? holdsLine(grants.filter((g) => g.grantee_username === c.username)) : " "}
              />
            ))}
          </div>
        )}

        {sent.length > 0 && (
          <Section label={`You asked · ${sent.length}`}>
            <div className="card rows">
              {sent.map((c) => (
                <PersonRow key={c.username} c={c} line="hasn’t answered yet" action />
              ))}
            </div>
          </Section>
        )}
      </div>
    </div>
  );
}
