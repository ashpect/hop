// Person — a relationship up close (design §2c). Real: what they hold
// (grants + revoke one / revoke everything with the light confirm), waiting-
// on-you requests (approve/deny with TTL), the between-you feed, and your
// rules about them with Revoke.
// The header carries the connection control, and Remove connection behind one
// confirm. Honestly-pending: their offer catalog (catalogs are v2).
import { useState } from "react";
import { Link, useParams } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { decideRequest, getGrants, getRequests, revokeGrant } from "../api/access";
import { removeConnection } from "../api/connections";
import { getHops } from "../api/hops";
import { getRules } from "../api/rules";
import { findUser } from "../api/users";
import { POLL_MS } from "../lib/config";
import { actionPast, ago, agoShort, drain, rtPhrase, ruleEnded, ruleLetsBackIn } from "../lib/format";
import { outcome } from "../lib/outcomes";
import { useTick } from "../lib/useTick";
import { Avatar } from "../components/Avatar";
import { ConnectButton } from "../components/ConnectButton";
import { DrainReadout } from "../components/DrainRing";
import { RuleRow } from "../components/RuleRow";
import { LoadError, MadeBy, Pill, RefusedLine, Section, TTLPills } from "../components/ui";
import { toast } from "../components/Toast";
import type { Grant, HopView, PendingRequest } from "../types";

const errToast = (e: Error) => toast(e.message || "Something went wrong.", "err");

// a revoked grant comes back at their next ask when an allow rule answers it (03-grants.md)
const RULES_STILL_ANSWER = "Your rules about them still answer: revoke them to stop that.";

function hopLine(h: HopView) {
  if (h.denied_by) return <RefusedLine h={h} />;
  if (h.direction === "received") {
    // "sara read your calendar" only once it was answered: a waiting or refused request never ran
    return (
      <>
        <span style={{ fontWeight: 600 }}>{h.counterparty}</span>{" "}
        {h.action ? (h.status === "responded" ? actionPast(h.action) : `asked to ${h.action}`) : "asked for"} your{" "}
        {rtPhrase(h.resource_type) || "…"}
      </>
    );
  }
  const extra = [h.resource_type, h.action].filter(Boolean).join(" · ");
  return (
    <>
      You asked <span style={{ fontWeight: 600 }}>{h.counterparty}</span>
      {extra && <> · {extra}</>}
    </>
  );
}

/* ---- one waiting-on-you request, with its own TTL choice ---- */
function RequestCard({
  r,
  busy,
  onDecide,
}: {
  r: PendingRequest;
  busy: boolean;
  onDecide: (decision: "approve" | "reject", ttl: number) => void;
}) {
  const [ttl, setTtl] = useState(1);
  return (
    <div className="card-amber" style={{ padding: "18px 22px" }}>
      <div style={{ fontSize: 15.5, color: "var(--ink)" }}>
        asks to <span style={{ fontWeight: 600 }}>{r.permission}</span> your{" "}
        <span style={{ fontWeight: 600 }}>{r.resource_type}</span>
      </div>
      <div style={{ fontSize: 12.5, color: "var(--ink-muted)", marginTop: 2 }}>{ago(r.created_at)}</div>
      <div style={{ display: "flex", alignItems: "center", gap: 8, marginTop: 14, flexWrap: "wrap" }}>
        <TTLPills value={ttl} onChange={setTtl} disabled={busy} />
        <span style={{ flex: 1 }} />
        <Pill variant="dark" size="sm" disabled={busy} onClick={() => onDecide("approve", ttl)}>
          Allow
        </Pill>
        <Pill size="sm" disabled={busy} onClick={() => onDecide("reject", ttl)}>
          Deny
        </Pill>
      </div>
    </div>
  );
}

export function Person() {
  const { username = "" } = useParams();
  useTick(1000); // drain rings + relative times stay live
  const qc = useQueryClient();
  const [confirmAll, setConfirmAll] = useState(false);
  const [confirmRemove, setConfirmRemove] = useState(false);

  const grantsQ = useQuery({ queryKey: ["grants"], queryFn: getGrants, refetchInterval: POLL_MS });
  const requestsQ = useQuery({ queryKey: ["requests"], queryFn: getRequests, refetchInterval: POLL_MS });
  const hopsQ = useQuery({ queryKey: ["hops"], queryFn: getHops, refetchInterval: POLL_MS });
  const userQ = useQuery({
    queryKey: ["user", username],
    queryFn: () => findUser(username),
    refetchInterval: POLL_MS,
  });
  // Polls once loaded, so rules switched off (503) are asked once.
  const rulesQ = useQuery({
    queryKey: ["rules"],
    queryFn: getRules,
    refetchInterval: (query) => (query.state.data ? POLL_MS : false),
  });
  const state = userQ.data?.state;
  const rules = (rulesQ.data?.rules ?? []).filter((r) => r.username === username && r.status === "active");

  // live grants only, as Home shows them: the list also holds ended ones (docs/contract.md)
  const grants = (grantsQ.data?.grants ?? []).filter(
    (g) => g.grantee_username === username && (!g.expires_at || Date.parse(g.expires_at) > Date.now()),
  );
  // a rule's grant, or an allow rule about them that has not ended: it answers their next ask
  const byRule = grants.some((g) => g.made_by === "rule") || rules.some((r) => r.access === "allow" && !ruleEnded(r));
  const requests = (requestsQ.data?.pending ?? []).filter((r) => r.requester_username === username);
  const between = [...(hopsQ.data?.hops ?? [])]
    .filter((h) => h.counterparty === username)
    .sort((a, b) => Date.parse(b.created_at) - Date.parse(a.created_at))
    .slice(0, 5);

  const revokeAll = useMutation({
    // byRule is read when the button is clicked: a poll may drop the grants before the reply
    mutationFn: (_byRule: boolean) => revokeGrant({ grantee_username: username }),
    onSuccess: (_d, byRule) => {
      qc.invalidateQueries({ queryKey: ["grants"] });
      setConfirmAll(false);
      toast(
        `Everything @${username} held is revoked. They’ll have to ask again.${byRule ? ` ${RULES_STILL_ANSWER}` : ""}`,
        "ok",
      );
    },
    onError: errToast,
  });

  const revokeOne = useMutation({
    mutationFn: (g: Grant) =>
      revokeGrant({ grantee_username: username, resource_type: g.resource_type, permission: g.permission }),
    onSuccess: (_d, g) => {
      qc.invalidateQueries({ queryKey: ["grants"] });
      toast(
        ruleLetsBackIn(g, rules)
          ? `Revoked. Your rule still answers @${username}’s next request: revoke the rule to stop it.`
          : `Revoked — @${username} can no longer ${g.permission} your ${g.resource_type}.`,
        "ok",
      );
    },
    onError: errToast,
  });

  const remove = useMutation({
    mutationFn: () => removeConnection({ username }),
    onSuccess: () => {
      // the server also revoked the grants and the rules between you and rejected the asks waiting between you
      for (const key of ["connections", "user", "grants", "requests", "hops", "rules"]) {
        qc.invalidateQueries({ queryKey: [key] });
      }
      setConfirmRemove(false);
      toast(`@${username} is no longer a connection. Grants and rules between you have ended.`, "ok");
    },
    onError: errToast,
  });

  const decide = useMutation({
    mutationFn: (v: { request_id: string; decision: "approve" | "reject"; ttl_hours: number }) =>
      decideRequest(v),
    onSuccess: (_d, v) => {
      qc.invalidateQueries({ queryKey: ["requests"] });
      qc.invalidateQueries({ queryKey: ["grants"] });
      qc.invalidateQueries({ queryKey: ["hops"] }); // either answer marks the waiting request
      if (v.decision === "approve") toast(`Allowed — the door is open for @${username}.`, "ok");
      else toast("You declined it. Nothing was shared.");
    },
    onError: errToast,
  });


  const n = grants.length;

  return (
    <div>
      <Link
        to="/people"
        style={{ fontSize: 13.5, color: "var(--ink-muted)", display: "inline-block", marginBottom: 22 }}
      >
        ← All people
      </Link>

      <div style={{ display: "flex", alignItems: "flex-start", gap: 20 }}>
        <Avatar name={username} size={60} />
        <div>
          <div className="h-room">@{username}</div>
          {userQ.data?.name && (
            <div style={{ fontSize: 14.5, color: "var(--ink-body)", marginTop: 4 }}>{userQ.data.name}</div>
          )}
          {state && state !== "self" && (
            <div style={{ marginTop: 10 }}>
              <ConnectButton username={username} state={state} />
            </div>
          )}
        </div>
        <div style={{ marginLeft: "auto", position: "relative", flex: "none", display: "flex", gap: 10 }}>
          <Pill
            variant="danger"
            style={{ padding: "10px 20px" }}
            disabled={n === 0}
            onClick={() => {
              setConfirmRemove(false);
              setConfirmAll((v) => !v);
            }}
          >
            Revoke everything
          </Pill>
          {state === "connected" && (
            <Pill
              variant="danger"
              style={{ padding: "10px 20px" }}
              onClick={() => {
                setConfirmAll(false);
                setConfirmRemove((v) => !v);
              }}
            >
              Remove connection
            </Pill>
          )}
          {confirmRemove && state === "connected" && (
            <div
              className="pop"
              style={{ position: "absolute", top: 52, right: 0, width: 340, padding: "20px 22px", zIndex: 5 }}
            >
              <div style={{ fontSize: 15, fontWeight: 600, color: "var(--ink)", lineHeight: 1.45 }}>
                Remove @{username} as a connection?
              </div>
              <div style={{ fontSize: 13.5, lineHeight: 1.55, color: "var(--ink-body)", marginTop: 6 }}>
                Every grant either of you holds on the other’s things ends now, each of your rules
                about the other is revoked, and asks waiting between you are declined. You can
                connect again later.
              </div>
              <div style={{ display: "flex", gap: 10, marginTop: 16 }}>
                <Pill
                  variant="danger-solid"
                  size="sm"
                  style={{ padding: "9px 18px", fontSize: 13.5 }}
                  disabled={remove.isPending}
                  onClick={() => remove.mutate()}
                >
                  Remove
                </Pill>
                <Pill
                  size="sm"
                  style={{ padding: "9px 18px", fontSize: 13.5 }}
                  onClick={() => setConfirmRemove(false)}
                >
                  Keep
                </Pill>
              </div>
            </div>
          )}
          {confirmAll && n > 0 && (
            <div
              className="pop"
              style={{ position: "absolute", top: 52, right: 0, width: 340, padding: "20px 22px", zIndex: 5 }}
            >
              <div style={{ fontSize: 15, fontWeight: 600, color: "var(--ink)", lineHeight: 1.45 }}>
                End @{username}’s {n} grant{n === 1 ? "" : "s"} now?
              </div>
              <div style={{ fontSize: 13.5, lineHeight: 1.55, color: "var(--ink-body)", marginTop: 6 }}>
                They’ll have to ask again. They stay your connection.
                {byRule && ` ${RULES_STILL_ANSWER}`}
              </div>
              <div style={{ display: "flex", gap: 10, marginTop: 16 }}>
                <Pill
                  variant="danger-solid"
                  size="sm"
                  style={{ padding: "9px 18px", fontSize: 13.5 }}
                  disabled={revokeAll.isPending}
                  onClick={() => revokeAll.mutate(byRule)}
                >
                  {n === 1 ? "Revoke it" : n === 2 ? "Revoke both" : `Revoke all ${n}`}
                </Pill>
                <Pill
                  size="sm"
                  style={{ padding: "9px 18px", fontSize: 13.5 }}
                  onClick={() => setConfirmAll(false)}
                >
                  {n === 1 ? "Keep it" : "Keep them"}
                </Pill>
              </div>
            </div>
          )}
        </div>
      </div>

      <div
        style={{
          display: "grid",
          gridTemplateColumns: "minmax(0, 1fr) 400px",
          gap: 32,
          marginTop: 36,
          alignItems: "start",
        }}
      >
        {/* ---- left column ---- */}
        <div style={{ display: "flex", flexDirection: "column", gap: 28 }}>
          <Section label={`What @${username} holds on you${grantsQ.data ? ` · ${n}` : ""}`}>
            {grantsQ.isLoading ? null : grantsQ.isLoadingError ? (
              <LoadError q={grantsQ} />
            ) : n === 0 ? (
              <div className="empty-note">@{username} holds nothing of yours right now.</div>
            ) : (
              <div className="card rows" style={{ overflow: "hidden" }}>
                {grants.map((g) => (
                  <div
                    key={g.resource_id + g.permission}
                    style={{ padding: "18px 24px", display: "flex", alignItems: "center", gap: 14 }}
                  >
                    <div style={{ flex: 1, minWidth: 0 }}>
                      <div style={{ fontSize: 15.5, color: "var(--ink)" }}>
                        {g.permission} your <span style={{ fontWeight: 600 }}>{g.resource_type}</span>
                      </div>
                      <div style={{ fontSize: 13, color: "var(--ink-muted)", marginTop: 2 }}>
                        <MadeBy g={g} /> · {ago(g.created_at)}
                      </div>
                    </div>
                    <DrainReadout d={drain(g.expires_at, g.created_at)} />
                    <Pill
                      variant="danger"
                      size="sm"
                      disabled={revokeOne.isPending}
                      onClick={() => revokeOne.mutate(g)}
                    >
                      Revoke
                    </Pill>
                  </div>
                ))}
              </div>
            )}
          </Section>

          <Section label="Waiting on you">
            {requestsQ.isLoading ? null : requestsQ.isLoadingError ? (
              <LoadError q={requestsQ} />
            ) : requests.length === 0 ? (
              <div className="empty-note">
                Nothing right now. @{username} isn’t asking for anything new.
              </div>
            ) : (
              <div style={{ display: "flex", flexDirection: "column", gap: 12 }}>
                {requests.map((r) => (
                  <RequestCard
                    key={r.id}
                    r={r}
                    busy={decide.isPending}
                    onDecide={(decision, ttl) => decide.mutate({ request_id: r.id, decision, ttl_hours: ttl })}
                  />
                ))}
              </div>
            )}
          </Section>

          <Section label="Between you lately">
            {hopsQ.isLoading ? null : hopsQ.isLoadingError ? (
              <LoadError q={hopsQ} />
            ) : between.length === 0 ? (
              <div className="empty-note">Nothing between you two yet. Asks and answers land here.</div>
            ) : (
              <div className="card rows" style={{ padding: "8px 24px" }}>
                {between.map((h) => {
                  const o = outcome(h);
                  const sent = h.direction === "sent";
                  return (
                    <div
                      key={h.id}
                      style={{ display: "flex", alignItems: "baseline", gap: 12, padding: "13px 0", fontSize: 14 }}
                    >
                      <span style={{ color: sent ? "#8F3E1D" : "#2E5C3E", fontWeight: 700, flex: "none" }}>
                        {sent ? "↗ out" : "↘ in"}
                      </span>
                      <span
                        style={{
                          color: "var(--ink)",
                          minWidth: 0,
                          overflow: "hidden",
                          textOverflow: "ellipsis",
                          whiteSpace: "nowrap",
                        }}
                      >
                        {hopLine(h)}
                      </span>
                      <span style={{ marginLeft: "auto", color: o.color, fontWeight: 600, flex: "none" }}>
                        {o.text}
                      </span>
                      <span style={{ color: "var(--ink-muted)", flex: "none" }}>{agoShort(h.created_at)}</span>
                    </div>
                  );
                })}
              </div>
            )}
          </Section>
        </div>

        {/* ---- right column ---- */}
        <div style={{ display: "flex", flexDirection: "column", gap: 28 }}>
          {/* hidden on any error, so with rules off the page says nothing about rules */}
          {rulesQ.isSuccess && (
            <Section label={`Your rules about @${username} · ${rules.length}`}>
              {rules.length === 0 ? (
                <div className="empty-note">No rules about @{username}.</div>
              ) : (
                <div className="card rows">
                  {rules.map((r) => (
                    <RuleRow key={r.id} r={r} />
                  ))}
                </div>
              )}
            </Section>
          )}
          <Section label={`What @${username} offers you`}>
            <div className="empty-note">
              You’ll see what @{username} offers once catalogs arrive. Ask through your own
              AI meanwhile — the website never sends.
            </div>
          </Section>
        </div>
      </div>
    </div>
  );
}
