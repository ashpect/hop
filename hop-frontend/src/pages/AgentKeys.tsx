// AgentKeys — "Agent & keys" (design §2g). Real: the honest liveness card
// (last successful dispatch, never a heartbeat), Reconnect (ConnectAI
// ceremony), Rotate-its-key (re-register → new secret, shown once), and the
// full API-keys lifecycle (list / mint shown-once / revoke).
import { useState } from "react";
import type { ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { getDaemon, registerDaemon } from "../api/daemon";
import { createKey, getKeys, revokeKey } from "../api/keys";
import { API_BASE, POLL_MS } from "../lib/config";
import { ago } from "../lib/format";
import { useTick } from "../lib/useTick";
import { ConnectAIModal } from "../components/ConnectAI";
import { LoadError, Pill } from "../components/ui";
import { toast } from "../components/Toast";
import type { CreateKeyResponse, RegisterDaemonResponse } from "../types";

const errToast = (e: Error) => toast(e.message || "Something went wrong.", "err");

function copyText(text: string) {
  navigator.clipboard.writeText(text).then(
    () => toast("Copied.", "ok"),
    () => toast("Couldn’t copy — select it by hand.", "err"),
  );
}

/* ---- shown-once inset (rotated secret / minted key) ---- */
function ShownOnce({ value, note }: { value: string; note: ReactNode }) {
  return (
    <div
      style={{
        background: "var(--card-inset)",
        border: "1px solid var(--line)",
        borderRadius: 12,
        padding: "14px 16px",
        marginTop: 16,
      }}
    >
      <div style={{ display: "flex", alignItems: "center", gap: 12 }}>
        <span className="mono" style={{ fontSize: 13, flex: 1, wordBreak: "break-all" }}>
          {value}
        </span>
        <Pill size="sm" onClick={() => copyText(value)}>
          Copy
        </Pill>
      </div>
      <div style={{ fontSize: 12.5, color: "var(--ink-muted)", marginTop: 8, lineHeight: 1.55 }}>{note}</div>
    </div>
  );
}

export function AgentKeys() {
  useTick(1000); // "last contact" / "made … ago" stay live
  const qc = useQueryClient();
  const [connectOpen, setConnectOpen] = useState(false);
  const [rotated, setRotated] = useState<RegisterDaemonResponse | null>(null);
  const [minting, setMinting] = useState(false);
  const [label, setLabel] = useState("");
  const [minted, setMinted] = useState<CreateKeyResponse | null>(null);

  const daemonQ = useQuery({
    queryKey: ["daemon"],
    queryFn: getDaemon,
    refetchInterval: POLL_MS,
    retry: false,
  });
  const keysQ = useQuery({ queryKey: ["keys"], queryFn: getKeys });

  const d = daemonQ.data;
  // Only a push daemon can take a new secret from here. Registering an agent as
  // a daemon would wipe its adapter and token, and a pull daemon stops on a new
  // secret until hop init runs again, which makes its own.
  const canRotate = Boolean(d?.registered && d.kind === "daemon" && d.transport === "push");
  const rotateNote = !d
    ? ""
    : !d.registered
      ? "Nothing to rotate until your agent is connected."
      : d.kind === "agent"
        ? "To change your agent’s key, connect it again with Reconnect."
        : d.transport === "pull"
          ? "To change the daemon’s key, run hop init again on its computer."
          : "";

  const rotate = useMutation({
    mutationFn: () => registerDaemon({ kind: "daemon", transport: "push", endpoint_url: d?.endpoint_url ?? "" }),
    onSuccess: (res) => {
      setRotated(res);
      qc.invalidateQueries({ queryKey: ["daemon"] });
      toast("Rotated — the old secret is dead. Copy the new one now.", "ok");
    },
    onError: errToast,
  });

  const mint = useMutation({
    mutationFn: () => createKey({ label: label.trim() }),
    onSuccess: (k) => {
      setMinted(k);
      setMinting(false);
      setLabel("");
      qc.invalidateQueries({ queryKey: ["keys"] });
      toast("Key minted — copy it now, it’s shown once.", "ok");
    },
    onError: errToast,
  });

  const revoke = useMutation({
    mutationFn: (id: string) => revokeKey({ id }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["keys"] });
      toast("Key revoked — your AI can’t speak with it anymore.", "ok");
    },
    onError: errToast,
  });

  const keys = [...(keysQ.data?.keys ?? [])].sort((a, b) => Number(a.revoked) - Number(b.revoked));

  const dotColor = !d?.registered
    ? "var(--ink-faint)"
    : d.last_seen
      ? "var(--green)"
      : "var(--amber-dot)";
  const headline = !d?.registered
    ? "Your agent isn’t set up."
    : d.last_seen
      ? `Last successful contact: ${ago(d.last_seen)}.`
      : "Connected, no contact yet.";

  return (
    <div
      style={{
        display: "grid",
        gridTemplateColumns: "repeat(auto-fit, minmax(340px, 1fr))",
        gap: 32,
        alignItems: "start",
      }}
    >
      {/* ---- left column ---- */}
      <div style={{ display: "flex", flexDirection: "column", gap: 24 }}>
        <div className="card" style={{ padding: 28 }}>
          <div className="eyebrow body">Your agent · it answers for you</div>
          {/* no data is never "isn't set up": a re-poll with no data clears the error while it runs */}
          {daemonQ.isLoadingError ? (
            <LoadError q={daemonQ} style={{ marginTop: 16 }} />
          ) : d ? (
            <div style={{ display: "flex", alignItems: "center", gap: 12, marginTop: 16 }}>
              <span style={{ width: 10, height: 10, borderRadius: 999, background: dotColor, flex: "none" }} />
              <span className="serif" style={{ fontSize: 24, color: "var(--ink)" }}>
                {headline}
              </span>
            </div>
          ) : null}
          <div style={{ fontSize: 13.5, lineHeight: 1.55, color: "var(--ink-muted)", marginTop: 10 }}>
            That’s what hop truly knows: the last time your agent answered. hop never pretends a
            heartbeat it can’t prove.
          </div>
          <div style={{ display: "flex", gap: 10, marginTop: 20, flexWrap: "wrap" }}>
            <Pill
              variant="outline-ink"
              style={{ padding: "9px 18px", fontSize: 13.5 }}
              onClick={() => setConnectOpen(true)}
            >
              Reconnect
            </Pill>
            <Pill
              style={{ padding: "9px 18px", fontSize: 13.5 }}
              disabled={!canRotate || rotate.isPending}
              onClick={() => rotate.mutate()}
            >
              Rotate its key
            </Pill>
          </div>
          {rotateNote && (
            <div style={{ fontSize: 12.5, color: "var(--ink-muted)", marginTop: 10 }}>{rotateNote}</div>
          )}
          {rotated && (
            <ShownOnce
              value={rotated.secret}
              note="Copy it into your daemon — shown once, never again."
            />
          )}
          <div style={{ fontSize: 12.5, color: "var(--ink-muted)", marginTop: 14 }}>
            Whether it’s a self-running agent or the hop daemon, reconnecting reruns the two-minute
            flow. Rotating mints a new key, shown once.
          </div>
        </div>
      </div>

      {/* ---- right column ---- */}
      <div style={{ display: "flex", flexDirection: "column", gap: 24 }}>
        <div className="card" style={{ padding: 28 }}>
          <div className="eyebrow body">Keys · how your AI speaks as you</div>
          {keysQ.isLoading ? null : keysQ.isLoadingError ? (
            <LoadError q={keysQ} style={{ marginTop: 16 }} />
          ) : keys.length === 0 ? (
            <div className="empty-note" style={{ marginTop: 16 }}>
              No keys yet. Mint one and your AI can speak as you.
            </div>
          ) : (
            <div className="rows">
              {keys.map((k) => (
                <div
                  key={k.id}
                  style={{
                    display: "flex",
                    alignItems: "center",
                    gap: 14,
                    padding: "18px 0",
                    opacity: k.revoked ? 0.65 : 1,
                  }}
                >
                  <span
                    className="mono"
                    style={{
                      fontSize: 13.5,
                      color: "var(--ink)",
                      flex: "none",
                      textDecoration: k.revoked ? "line-through" : undefined,
                    }}
                  >
                    {k.prefix}…
                  </span>
                  <div style={{ flex: 1, minWidth: 0 }}>
                    <div style={{ fontSize: 14.5, fontWeight: 600, color: "var(--ink)" }}>
                      {k.label ? `“${k.label}”` : "(no label)"}
                    </div>
                    <div style={{ fontSize: 12.5, color: "var(--ink-muted)", marginTop: 2 }}>
                      made {ago(k.created_at)} ·{" "}
                      {k.revoked ? (
                        <span style={{ fontWeight: 600 }}>revoked</span>
                      ) : k.last_used_at ? (
                        `last used ${ago(k.last_used_at)}`
                      ) : (
                        "never used"
                      )}
                    </div>
                  </div>
                  {!k.revoked && (
                    <Pill
                      variant="danger"
                      size="sm"
                      disabled={revoke.isPending}
                      onClick={() => revoke.mutate(k.id)}
                    >
                      Revoke
                    </Pill>
                  )}
                </div>
              ))}
            </div>
          )}

          {minted && (
            <ShownOnce
              value={minted.key}
              note={
                <>
                  Shown once — copy it now. Your AI sends it as{" "}
                  <span className="mono">Authorization: Bearer &lt;key&gt;</span> on{" "}
                  <span className="mono">{API_BASE}/mcp</span>.
                </>
              }
            />
          )}

          {minting ? (
            <div style={{ display: "flex", gap: 10, marginTop: 16, flexWrap: "wrap" }}>
              <input
                className="input"
                style={{ flex: 1, minWidth: 160 }}
                placeholder="label it — “laptop”, “work phone”…"
                value={label}
                autoFocus
                onChange={(e) => setLabel(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter" && label.trim() && !mint.isPending) mint.mutate();
                }}
              />
              <Pill variant="dark" disabled={!label.trim() || mint.isPending} onClick={() => mint.mutate()}>
                Mint it
              </Pill>
              <Pill
                onClick={() => {
                  setMinting(false);
                  setLabel("");
                }}
              >
                Cancel
              </Pill>
            </div>
          ) : (
            <Pill
              variant="dark"
              style={{ marginTop: 16, padding: "9px 20px", fontSize: 13.5 }}
              onClick={() => {
                setMinted(null);
                setMinting(true);
              }}
            >
              Mint a new key
            </Pill>
          )}
        </div>

        <div className="card-band" style={{ padding: "22px 26px" }}>
          <div style={{ fontSize: 14.5, fontWeight: 600, color: "var(--ink)" }}>
            Two credentials, never confused
          </div>
          <div style={{ fontSize: 13.5, lineHeight: 1.6, color: "var(--ink-body)", marginTop: 8 }}>
            Your <span style={{ fontWeight: 600 }}>password</span> signs{" "}
            <em className="serif">you</em> into this website. A{" "}
            <span style={{ fontWeight: 600 }}>key</span> lets <em className="serif">your AI</em>{" "}
            send hops as you. Neither can do the other’s job.
          </div>
        </div>
      </div>

      <ConnectAIModal open={connectOpen} onClose={() => setConnectOpen(false)} />
    </div>
  );
}
