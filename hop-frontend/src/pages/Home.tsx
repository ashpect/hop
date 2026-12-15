// Home — the signed-in front door (design §2b; first-run empty world §1c).
// The fifteen-second answer is the greeting itself; revoke is one visible tap
// on every grant. All sections are wired to the live broker API.
import { useState } from "react";
import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { decideRequest, getGrants, getRequests, revokeGrant } from "../api/access";
import { getConnections } from "../api/connections";
import { getDaemon } from "../api/daemon";
import { getHops } from "../api/hops";
import { getKeys } from "../api/keys";
import { getRules } from "../api/rules";
import { useSession } from "../lib/auth";
import { POLL_MS } from "../lib/config";
import { actionPast, ago, agoShort, drain, rtPhrase, ruleLetsBackIn } from "../lib/format";
import { outcome } from "../lib/outcomes";
import { useCatalog } from "../lib/useCatalog";
import { useTick } from "../lib/useTick";
import type { CatalogEntry, Grant, HopView, PendingRequest } from "../types";
import { Avatar } from "../components/Avatar";
import { ConnectAIModal } from "../components/ConnectAI";
import { DrainReadout } from "../components/DrainRing";
import { RuleRow } from "../components/RuleRow";
import { toast } from "../components/Toast";
import { MadeBy, Pill, RefusedLine, Section, TTLPills, TTL_CHOICES } from "../components/ui";

/* ============ language helpers ============ */

function greetingWord(): string {
  const h = new Date().getHours();
  return h < 12 ? "Good morning" : h < 17 ? "Good afternoon" : "Good evening";
}

/** display name for a catalog chip (builtins per the canvas; customs Capitalized) */
const CHIP_NAMES: Record<string, string> = {
  calendar: "Calendar",
  documents: "Documents",
  reminder: "Reminders",
  notes: "Notes",
  contacts: "Contacts",
};
function chipName(e: CatalogEntry): string {
  return CHIP_NAMES[e.type] ?? e.type.charAt(0).toUpperCase() + e.type.slice(1);
}

function excerpt(msg: string, n = 44): string {
  const t = msg.trim().replace(/\s+/g, " ");
  return t.length > n ? t.slice(0, n).trimEnd() + "…" : t;
}

/** "{permission} your {resource_type}" — the italic accent in a request card */
function askPhrase(r: PendingRequest): string {
  return `${r.permission} your ${rtPhrase(r.resource_type)}`;
}

function grantPhrase(g: Grant): ReactNode {
  const name = <span style={{ fontWeight: 600 }}>{g.grantee_username}</span>;
  return (
    <>
      {name} can {g.permission} your {rtPhrase(g.resource_type)}
    </>
  );
}

/** one feed row's sentence, built from resource_type / action / message */
function feedSentence(h: HopView): ReactNode {
  if (h.denied_by) return <RefusedLine h={h} />;
  const name = <span style={{ fontWeight: 600 }}>{h.counterparty}</span>;
  const msg = (h.message || "").trim();
  const quote = (
    <em className="serif" style={{ fontStyle: "italic", color: "var(--ink-body)" }}>
      “{excerpt(msg)}”
    </em>
  );
  const rt = h.resource_type;
  if (h.direction === "received") {
    if (rt && h.action)
      return h.status === "responded" ? (
        <>
          {name} {actionPast(h.action)} your {rtPhrase(rt)}
        </>
      ) : (
        <>
          {name} asked to {h.action} your {rtPhrase(rt)}
        </>
      );
    return msg ? <>{name} asked {quote}</> : <>{name} reached out</>;
  }
  if (rt && h.action)
    return h.action === "read" ? (
      <>You asked {name} for their {rtPhrase(rt)}</>
    ) : (
      <>
        You asked {name} to {h.action} their {rtPhrase(rt)}
      </>
    );
  return msg ? <>You asked {name} {quote}</> : <>You asked {name} for something</>;
}

/* ============ small presentational pieces ============ */

const railLink = { fontSize: 13, fontWeight: 600, color: "var(--terra)" } as const;

function SideRow({
  dot,
  label,
  sub,
  last,
}: {
  dot: "green" | "amber" | "faint";
  label: string;
  sub: string;
  last?: boolean;
}) {
  const bg =
    dot === "green" ? "var(--green)" : dot === "amber" ? "var(--amber-drain)" : "var(--ink-faint)";
  return (
    <div
      style={{
        display: "flex",
        alignItems: "center",
        gap: 10,
        padding: "10px 0",
        borderBottom: last ? undefined : "1px solid var(--line)",
      }}
    >
      <span style={{ width: 8, height: 8, borderRadius: 999, background: bg, flex: "none" }} />
      <span style={{ fontSize: 13.5, color: "var(--ink)", fontWeight: 600 }}>{label}</span>
      <span style={{ fontSize: 12.5, color: "var(--ink-muted)", marginLeft: "auto", whiteSpace: "nowrap" }}>
        {sub}
      </span>
    </div>
  );
}

/* ============ the page ============ */

const FOREVER = 8.64e15;
const endOf = (g: Grant) => (g.expires_at ? Date.parse(g.expires_at) : FOREVER);

export function Home() {
  useTick(1000); // countdown labels ("47m · waning") stay live between polls
  const session = useSession();
  const qc = useQueryClient();
  const [connectOpen, setConnectOpen] = useState(false);

  const requestsQ = useQuery({ queryKey: ["requests"], queryFn: getRequests, refetchInterval: POLL_MS });
  const grantsQ = useQuery({ queryKey: ["grants"], queryFn: getGrants, refetchInterval: POLL_MS });
  const hopsQ = useQuery({ queryKey: ["hops"], queryFn: getHops, refetchInterval: POLL_MS });
  const keysQ = useQuery({ queryKey: ["keys"], queryFn: getKeys, refetchInterval: POLL_MS });
  const daemonQ = useQuery({ queryKey: ["daemon"], queryFn: getDaemon, refetchInterval: POLL_MS });
  const connQ = useQuery({ queryKey: ["connections"], queryFn: getConnections, refetchInterval: POLL_MS });
  // Polls once loaded, so rules switched off (503) are asked once.
  const rulesQ = useQuery({
    queryKey: ["rules"],
    queryFn: getRules,
    refetchInterval: (query) => (query.state.data ? POLL_MS : false),
  });
  const { catalog } = useCatalog();

  const invalidateAll = () => {
    qc.invalidateQueries({ queryKey: ["requests"] });
    qc.invalidateQueries({ queryKey: ["grants"] });
    qc.invalidateQueries({ queryKey: ["hops"] });
  };

  const decide = useMutation({
    mutationFn: decideRequest,
    onSuccess: (_res, v) => {
      if (v.decision === "approve") {
        const label = TTL_CHOICES.find((c) => c.hours === v.ttl_hours)?.label ?? `${v.ttl_hours}h`;
        toast(`Allowed — ${label}`, "ok");
      } else {
        toast("Denied — nothing was shared.");
      }
      invalidateAll();
    },
    onError: (err: Error) => toast(err.message, "err"),
  });

  const revoke = useMutation({
    mutationFn: (g: Grant) =>
      revokeGrant({ grantee_username: g.grantee_username, resource_type: g.resource_type, permission: g.permission }),
    onSuccess: (_res, g) => {
      // the grant is gone, but an allow rule answers their next ask again (03-grants.md)
      toast(
        ruleLetsBackIn(g, rulesQ.data?.rules ?? [])
          ? `Revoked. Your rule still answers ${g.grantee_username}’s next request: revoke the rule to stop it.`
          : `Revoked — ${g.grantee_username} can no longer reach your ${rtPhrase(g.resource_type)}.`,
        "ok",
      );
      invalidateAll();
    },
    onError: (err: Error) => toast(err.message, "err"),
  });

  /* ---- derived world state ---- */
  const now = Date.now();
  const pending = requestsQ.data?.pending ?? [];
  const liveGrants = (grantsQ.data?.grants ?? []).filter(
    (g) => !g.expires_at || Date.parse(g.expires_at) > now,
  );
  const sortedGrants = [...liveGrants].sort((a, b) => endOf(a) - endOf(b));
  const people = new Set(liveGrants.map((g) => g.grantee_username)).size;
  const hops = [...(hopsQ.data?.hops ?? [])]
    .sort((a, b) => Date.parse(b.created_at) - Date.parse(a.created_at))
    .slice(0, 3);
  // newest first from the server; an error (rules off) leaves the rail out
  const rules = (rulesQ.data?.rules ?? []).filter((r) => r.status === "active").slice(0, 2);

  const liveKeys = (keysQ.data?.keys ?? []).filter((k) => !k.revoked);
  const newestKey = [...liveKeys].sort(
    (a, b) => Date.parse(b.created_at) - Date.parse(a.created_at),
  )[0];
  const daemon = daemonQ.data;
  // unknown until both have loaded (a failed load too): never "isn’t connected" without knowing
  const hasAI = liveKeys.length > 0 || Boolean(daemon?.registered) || !keysQ.data || !daemon;

  // unknown (a failed load too) counts as connected: never "No one’s here yet" without knowing
  const connected = !connQ.data || (connQ.data.connections ?? []).some((c) => c.state === "connected");

  // Connections, keys and the daemon only pick which screen shows: each counts once
  // answered, failed or not. isFetched stays true while the poll asks again, so the
  // page never blanks or waits for good.
  const loaded =
    requestsQ.data !== undefined &&
    grantsQ.data !== undefined &&
    connQ.isFetched &&
    keysQ.isFetched &&
    daemonQ.isFetched;
  // The empty world is for someone with no connections. A connected person still
  // gets the "Connect my AI" card until their AI is connected.
  const doors = loaded && pending.length === 0 && liveGrants.length === 0 && !(hasAI && connected);
  const showGrid = loaded && (!doors || hops.length > 0);

  const loadErr = requestsQ.error ?? grantsQ.error ?? hopsQ.error ?? connQ.error;

  const first =
    (session?.name || session?.username || "").trim().split(/\s+/)[0] || "there";
  const sep = <span style={{ color: "var(--ink-faint)", padding: "0 10px" }}>·</span>;

  return (
    <div>
      {/* ---- greeting + the fifteen-second sentence ---- */}
      <div className="h-greeting">
        {greetingWord()}, {first}.
      </div>
      {doors && !connected ? (
        <div style={{ fontSize: 17, color: "var(--ink-mid)", marginTop: 8 }}>
          Your world is empty right now. No one can reach your stuff, and nothing can, until you
          say otherwise.
        </div>
      ) : loaded ? (
        <div style={{ fontSize: 17, color: "var(--ink-body)", marginTop: 8 }}>
          {people === 0 ? (
            <>No one can reach your things right now</>
          ) : (
            <>
              <span style={{ fontWeight: 600, color: "var(--ink)" }}>
                {people} {people === 1 ? "person" : "people"}
              </span>{" "}
              can reach your things right now
            </>
          )}
          {pending.length > 0 && (
            <>
              {sep}
              <span style={{ fontWeight: 600, color: "var(--amber-deep)" }}>
                {pending.length} {pending.length === 1 ? "hop" : "hops"}
              </span>{" "}
              {pending.length === 1 ? "needs" : "need"} you
            </>
          )}
          {people > 0 ? <>{sep}every grant below is one tap from revoked.</> : <>.</>}
        </div>
      ) : null}
      {loadErr && (
        <div style={{ fontSize: 13.5, color: "var(--red)", marginTop: 6 }}>{loadErr.message}</div>
      )}

      {/* ---- first run: the empty world that teaches (design 1c) ---- */}
      {doors && (
        <>
          <div
            style={{
              display: "grid",
              gridTemplateColumns: hasAI || connected ? "1fr" : "1.4fr 1fr",
              gap: 20,
              marginTop: 44,
            }}
          >
            {!hasAI && (
              <div
                className="card"
                style={{ padding: 30, display: "flex", flexDirection: "column", gap: 12, minHeight: 240 }}
              >
                <div className="serif" style={{ fontStyle: "italic", fontSize: 24, color: "var(--ink)" }}>
                  Your AI isn’t connected.
                </div>
                <div style={{ fontSize: 15, lineHeight: 1.55, color: "var(--ink-mid)" }}>
                  One connection does both jobs: sending your asks, and answering your connections’. If
                  your AI runs on its own, it connects itself. If it lives in a terminal, hop’s
                  little daemon answers for it. Two minutes, once.
                </div>
                <Pill
                  variant="dark"
                  style={{ marginTop: "auto", alignSelf: "flex-start" }}
                  onClick={() => setConnectOpen(true)}
                >
                  Connect my AI
                </Pill>
              </div>
            )}
            {!connected && (
              <div
                className="card"
                style={{ padding: 30, display: "flex", flexDirection: "column", gap: 12, minHeight: 240 }}
              >
                <div className="serif" style={{ fontStyle: "italic", fontSize: 24, color: "var(--ink)" }}>
                  No one’s here yet.
                </div>
                <div style={{ fontSize: 15, lineHeight: 1.55, color: "var(--ink-mid)" }}>
                  hop works between connections. Find someone by username and ask to connect.
                  They see nothing of yours until you allow it.
                </div>
                <Link
                  to="/discover"
                  className="pill outline-ink"
                  style={{ marginTop: "auto", alignSelf: "flex-start" }}
                >
                  Add a connection
                </Link>
              </div>
            )}
          </div>
        </>
      )}

      {/* ---- the working home (design 2b) ---- */}
      {showGrid && (
        <div
          style={{
            display: "grid",
            gridTemplateColumns: "minmax(0, 1fr) 380px",
            gap: 28,
            marginTop: 32,
            alignItems: "start",
          }}
        >
          <div style={{ display: "flex", flexDirection: "column", gap: 32, minWidth: 0 }}>
            {/* Needs you — pending requests, amber */}
            {pending.length > 0 && (
              <Section tone="amber" label={`Needs you · ${pending.length} waiting`}>
                <div style={{ display: "flex", flexDirection: "column", gap: 14 }}>
                  {pending.map((r) => {
                    const busy = decide.isPending && decide.variables?.request_id === r.id;
                    return (
                      <div key={r.id} className="card-amber" style={{ padding: "24px 26px" }}>
                        <div style={{ display: "flex", alignItems: "center", gap: 14 }}>
                          <Avatar name={r.requester_username} size={44} />
                          <div>
                            <div style={{ fontSize: 17, fontWeight: 600, color: "var(--ink)" }}>
                              {r.requester_username} asks to{" "}
                              <span
                                className="serif"
                                style={{ fontStyle: "italic", fontWeight: 500, fontSize: 19, color: "var(--amber-deep)" }}
                              >
                                {askPhrase(r)}
                              </span>
                            </div>
                            <div
                              className="serif"
                              style={{ fontStyle: "italic", fontSize: 15.5, color: "var(--ink-muted)", marginTop: 2 }}
                            >
                              · {ago(r.created_at)}
                            </div>
                          </div>
                          <span className="dot amber pulse" style={{ marginLeft: "auto" }} />
                        </div>
                        <div
                          style={{ display: "flex", alignItems: "center", gap: 10, marginTop: 20, flexWrap: "wrap" }}
                        >
                          <span style={{ fontSize: 13, fontWeight: 600, color: "var(--ink-body)", marginRight: 2 }}>
                            Allow for
                          </span>
                          <TTLPills
                            size="lg"
                            value={1}
                            disabled={busy}
                            onChange={(hours) =>
                              decide.mutate({ request_id: r.id, decision: "approve", ttl_hours: hours })
                            }
                          />
                          <button
                            style={{ marginLeft: "auto", color: "var(--red)", fontWeight: 600, fontSize: 14.5 }}
                            disabled={busy}
                            onClick={() => decide.mutate({ request_id: r.id, decision: "reject" })}
                          >
                            Deny
                          </button>
                        </div>
                      </div>
                    );
                  })}
                </div>
              </Section>
            )}

            {/* Who can reach you right now — live grants, one-tap revoke */}
            {sortedGrants.length > 0 && (
              <div id="grants">
                <Section
                  label={`Who can reach you right now · ${people}`}
                  side={
                    <a href="#grants" style={railLink}>
                      All grants
                    </a>
                  }
                >
                  <div className="card rows" style={{ overflow: "hidden" }}>
                    {sortedGrants.map((g) => {
                      const d = drain(g.expires_at, g.created_at);
                      const busy =
                        revoke.isPending &&
                        revoke.variables?.grantee_username === g.grantee_username &&
                        revoke.variables?.resource_type === g.resource_type &&
                        revoke.variables?.permission === g.permission;
                      return (
                        <div
                          key={`${g.grantee_username}-${g.resource_id}-${g.permission}`}
                          style={{ padding: "18px 26px", display: "flex", alignItems: "center", gap: 14 }}
                        >
                          <Avatar name={g.grantee_username} size={40} />
                          <div style={{ flex: 1, minWidth: 0 }}>
                            <div style={{ fontSize: 15.5, color: "var(--ink)" }}>{grantPhrase(g)}</div>
                            <div style={{ fontSize: 13, color: "var(--ink-muted)", marginTop: 2 }}>
                              <MadeBy g={g} /> · {ago(g.created_at)}
                            </div>
                          </div>
                          <DrainReadout d={d} width={84} />
                          <Pill
                            variant="danger"
                            size="sm"
                            disabled={busy}
                            onClick={() => revoke.mutate(g)}
                          >
                            {busy ? "Revoking…" : "Revoke"}
                          </Pill>
                        </div>
                      );
                    })}
                  </div>
                </Section>
              </div>
            )}

            {/* What just happened — the latest three hops */}
            {hops.length > 0 && (
              <Section
                label="What just happened"
                side={
                  <Link to="/activity" style={railLink}>
                    All activity
                  </Link>
                }
              >
                <div className="card rows" style={{ padding: "8px 26px" }}>
                  {hops.map((h) => {
                    const inbound = h.direction === "received";
                    const o = outcome(h);
                    return (
                      <div
                        key={h.id}
                        style={{ display: "flex", alignItems: "baseline", gap: 12, padding: "14px 0", fontSize: 14.5 }}
                      >
                        <span
                          style={{ color: inbound ? "var(--green-deep)" : "var(--terra-deep)", fontWeight: 700, flex: "none" }}
                        >
                          {inbound ? "↘ in" : "↗ out"}
                        </span>
                        <span style={{ color: "var(--ink)", minWidth: 0 }}>{feedSentence(h)}</span>
                        <span style={{ marginLeft: "auto", color: o.color, fontWeight: 600, flex: "none" }}>
                          {o.text}
                        </span>
                        <span style={{ color: "var(--ink-muted)", flex: "none", width: 56, textAlign: "right" }}>
                          {agoShort(h.created_at)}
                        </span>
                      </div>
                    );
                  })}
                </div>
              </Section>
            )}
          </div>

          {/* ---- right rail ---- */}
          <div style={{ display: "flex", flexDirection: "column", gap: 28 }}>
            <Section label="What you share">
              <Link to="/sharing" style={{ display: "block" }}>
                <div
                  className="card"
                  style={{ padding: "18px 22px", display: "flex", flexWrap: "wrap", gap: 8 }}
                >
                  {catalog.map((e) => (
                    <span
                      key={e.type_id}
                      style={{
                        border: e.custom ? "1px dashed var(--line-dashed)" : "1px solid var(--line)",
                        borderRadius: 999,
                        padding: "7px 14px",
                        whiteSpace: "nowrap",
                        fontSize: 13.5,
                        fontWeight: 600,
                        color: e.custom ? "#6B5636" : "var(--ink)",
                      }}
                    >
                      {chipName(e)}
                      {e.custom ? " · yours" : ""}
                    </span>
                  ))}
                  {catalog.length === 0 && (
                    <span style={{ fontSize: 13, color: "var(--ink-muted)" }}>
                      Loading what you can share…
                    </span>
                  )}
                </div>
              </Link>
            </Section>

            {rules.length > 0 && (
              <Section
                label="Your rules"
                side={
                  <Link to="/rules" style={railLink}>
                    All rules
                  </Link>
                }
              >
                <div className="card rows">
                  {rules.map((r) => (
                    <RuleRow key={r.id} r={r} />
                  ))}
                </div>
              </Section>
            )}

            <div className="card-band" style={{ padding: "20px 22px" }}>
              <div style={{ fontSize: 14.5, fontWeight: 600, color: "var(--ink)" }}>Your side</div>
              <div style={{ display: "flex", flexDirection: "column", marginTop: 6 }}>
                {/* no data here is a failed load (the page waits for both), never "not connected".
                    Not isLoadingError, which a re-poll with no data clears while it runs */}
                {!daemon ? (
                  <SideRow dot="faint" label="Couldn’t check your agent" sub="trying again" />
                ) : daemon?.registered && daemon.last_seen ? (
                  <SideRow dot="green" label="Agent reachable" sub={`last contact ${ago(daemon.last_seen)}`} />
                ) : daemon?.registered ? (
                  <SideRow dot="amber" label="Agent registered" sub="no contact yet" />
                ) : (
                  <SideRow dot="faint" label="Agent not connected" sub="no daemon yet" />
                )}
                {!keysQ.data ? (
                  <SideRow dot="faint" label="Couldn’t check your keys" sub="trying again" last />
                ) : newestKey ? (
                  <SideRow dot="green" label="AI connected" sub={`key “${newestKey.label || newestKey.prefix}”`} last />
                ) : (
                  <SideRow dot="faint" label="AI not connected" sub="no key yet" last />
                )}
              </div>
            </div>
          </div>
        </div>
      )}

      <ConnectAIModal open={connectOpen} onClose={() => setConnectOpen(false)} />
    </div>
  );
}
