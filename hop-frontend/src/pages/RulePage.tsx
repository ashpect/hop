// RulePage — one rule, plain until 04-design.md gives it a design
// (impl/14-screens-and-endpoints.md "The rule page"). Opened from a log link,
// a grant's "by your rule", or the rules list.
import { Link, useParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { getGrants } from "../api/access";
import { getRule } from "../api/rules";
import { ApiError, apiErrorMessage } from "../lib/api";
import { POLL_MS } from "../lib/config";
import { drain, localTime, rtPhrase, ruleEnded } from "../lib/format";
import { useTick } from "../lib/useTick";
import { DrainReadout } from "../components/DrainRing";
import { RevokeRule, Sentence } from "../components/RuleRow";
import { LoadError, Section } from "../components/ui";

export function RulePage() {
  const id = Number(useParams().id); // a bad id comes back as the server's 400 text
  useTick(1000); // drain readouts stay live
  // Polls once loaded, so a remove by the other person shows here: a refetch
  // with no data yet would blank "No such rule." on every poll.
  const q = useQuery({
    queryKey: ["rule", id],
    queryFn: () => getRule(id),
    refetchInterval: (query) => (query.state.data ? POLL_MS : false),
  });
  const grantsQ = useQuery({ queryKey: ["grants"], queryFn: getGrants, refetchInterval: POLL_MS });
  const r = q.data;
  // the grants this rule made that are still live
  const grants = (grantsQ.data?.grants ?? []).filter(
    (g) => g.made_by === "rule" && g.rule_id === id && (!g.expires_at || Date.parse(g.expires_at) > Date.now()),
  );
  const status = q.error instanceof ApiError ? q.error.status : 0;

  return (
    <div>
      <Link to="/rules" style={{ fontSize: 13.5, color: "var(--ink-muted)", display: "inline-block", marginBottom: 22 }}>
        ← All rules
      </Link>
      {q.isError ? (
        <div className="empty-note">
          {status === 404 ? "No such rule." : status === 503 ? "Rules are off." : apiErrorMessage(q.error)}
        </div>
      ) : r ? (
        <div style={{ display: "flex", flexDirection: "column", gap: 28, maxWidth: 760 }}>
          <div>
            <div className="serif" style={{ fontStyle: "italic", fontSize: 26, lineHeight: 1.35, color: "var(--ink)" }}>
              <Sentence text={r.card_sentence} />
            </div>
            {r.typed_sentence && (
              <div style={{ fontSize: 14.5, color: "var(--ink-body)", marginTop: 8, whiteSpace: "pre-wrap", wordBreak: "break-word" }}>
                You typed: “{r.typed_sentence}”
              </div>
            )}
            <div style={{ fontSize: 13.5, lineHeight: 1.7, color: "var(--ink-muted)", marginTop: 14 }}>
              <div>
                Created {localTime(r.created_at)}
                {ruleEnded(r) && ` · ${ruleEnded(r)}`}
              </div>
              <div>{r.status === "revoked" ? `Revoked ${localTime(r.revoked_at)}` : "Active"}</div>
            </div>
            {r.status === "active" && (
              <div style={{ marginTop: 18 }}>
                <RevokeRule id={r.id} />
              </div>
            )}
          </div>
          <Section label="Live grants from this rule">
            {grantsQ.isLoadingError ? (
              <LoadError q={grantsQ} />
            ) : grants.length === 0 ? (
              <div className="empty-note">No live grants from this rule.</div>
            ) : (
              <div className="card rows">
                {grants.map((g) => (
                  <div
                    key={`${g.grantee_username}-${g.resource_id}-${g.permission}`}
                    style={{ padding: "18px 24px", display: "flex", alignItems: "center", gap: 14 }}
                  >
                    <div style={{ flex: 1, minWidth: 0, fontSize: 15.5, color: "var(--ink)" }}>
                      <span style={{ fontWeight: 600 }}>{g.grantee_username}</span> can {g.permission} your{" "}
                      {rtPhrase(g.resource_type)}
                    </div>
                    <DrainReadout d={drain(g.expires_at, g.created_at)} />
                  </div>
                ))}
              </div>
            )}
          </Section>
        </div>
      ) : null}
    </div>
  );
}
