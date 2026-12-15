// Discover — the smallest possible "find someone" surface: search an exact
// username; if they exist, a card appears that links to their Person page and
// carries the one connection button (Ask to connect, Request sent, Accept, or
// Connected). Deliberately minimal for v1: no roster, no browse.
import { useState } from "react";
import { Link } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { findUser } from "../api/users";
import { ApiError } from "../lib/api";
import { Avatar } from "../components/Avatar";
import { ConnectButton } from "../components/ConnectButton";
import { Pill } from "../components/ui";
import type { PublicUser } from "../types";

function ResultCard({ user }: { user: PublicUser }) {
  return (
    <div
      className="card"
      style={{ padding: "22px 26px", display: "flex", alignItems: "center", gap: 18, maxWidth: 480 }}
    >
      <Link
        to={`/people/${encodeURIComponent(user.username)}`}
        style={{ display: "flex", alignItems: "center", gap: 18, flex: 1, minWidth: 0 }}
      >
        <Avatar name={user.name || user.username} size={52} />
        <div style={{ minWidth: 0 }}>
          <div style={{ fontSize: 17, fontWeight: 600, color: "var(--ink)" }}>@{user.username}</div>
          {user.name && (
            <div style={{ fontSize: 13.5, color: "var(--ink-body)", marginTop: 2 }}>{user.name}</div>
          )}
          <div className="mono" style={{ fontSize: 12.5, color: "var(--ink-muted)", marginTop: 8 }}>
            hey hop, ask {user.username} to …
          </div>
        </div>
      </Link>
      <ConnectButton username={user.username} state={user.state} />
    </div>
  );
}

export function Discover() {
  const [q, setQ] = useState("");
  const [name, setName] = useState("");

  // keyed like the Person page's lookup, so a connect click refreshes the card
  const search = useQuery({
    queryKey: ["user", name],
    queryFn: () => findUser(name),
    enabled: name !== "",
  });
  const missing = search.error instanceof ApiError && search.error.status === 404;

  const submit = () => {
    const username = q.trim().replace(/^@/, "");
    if (!username) return;
    if (username === name) search.refetch();
    else setName(username);
  };

  return (
    <div>
      <div className="h-room">Find someone.</div>
      <div style={{ fontSize: 15, color: "var(--ink-body)", marginTop: 8, maxWidth: 560, lineHeight: 1.55 }}>
        Exact usernames only. Ask to connect here. Once they accept, your AI can ask them for
        things, and theirs can ask you.
      </div>

      <div style={{ display: "flex", gap: 10, marginTop: 28, maxWidth: 480 }}>
        <input
          className="input"
          style={{ marginTop: 0, flex: 1 }}
          placeholder="username"
          value={q}
          onChange={(e) => setQ(e.target.value)}
          onKeyDown={(e) => e.key === "Enter" && submit()}
          autoFocus
        />
        <Pill variant="dark" disabled={!q.trim() || search.isFetching} onClick={submit}>
          {search.isFetching ? "Looking…" : "Find"}
        </Pill>
      </div>

      <div style={{ marginTop: 26 }}>
        {search.data && <ResultCard user={search.data} />}
        {missing && (
          <div className="empty-note" style={{ maxWidth: 480 }}>
            No one named @{name} here yet. Spelled exactly right? If they haven’t joined,
            that’s your invite to send.
          </div>
        )}
        {search.isError && !missing && (
          <div className="empty-note" style={{ maxWidth: 480 }}>
            {search.error.message || "Something went wrong."}
          </div>
        )}
      </div>
    </div>
  );
}
