// ConnectAI — the "Connect your AI" ceremony (design §1d): one chooser, two
// real paths (self-running agent / terminal AI + hop daemon), and the key
// shown exactly once. CONTRACT: this exact signature is imported by Home and
// AgentKeys — keep it stable.
import { useEffect, useRef, useState } from "react";
import type { CSSProperties } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { startPairing, getPairingStatus } from "../api/pairing";
import { getDaemon } from "../api/daemon";
import { API_BASE } from "../lib/config";
import { ago } from "../lib/format";
import { useTick } from "../lib/useTick";
import type { PairStartResponse } from "../types";
import { toast } from "./Toast";
import { Modal, Pill } from "./ui";

type Path = "agent" | "terminal";

async function copyText(text: string, done: string) {
  try {
    await navigator.clipboard.writeText(text);
    toast(done, "ok");
  } catch {
    toast("Couldn’t copy — select it by hand instead.", "err");
  }
}

/* ---- path chooser card ---- */
function PathCard({
  selected,
  title,
  who,
  desc,
  onClick,
}: {
  selected: boolean;
  title: string;
  who: string;
  desc: string;
  onClick: () => void;
}) {
  return (
    <button
      onClick={onClick}
      aria-pressed={selected}
      style={{
        textAlign: "left",
        border: "1px solid " + (selected ? "var(--ink)" : "var(--line)"),
        boxShadow: selected ? "inset 0 0 0 1px var(--ink)" : undefined,
        background: selected ? "var(--paper)" : "var(--card)",
        borderRadius: 14,
        padding: "18px 20px",
        display: "block",
      }}
    >
      <div style={{ fontSize: 15, fontWeight: selected ? 700 : 600, color: "var(--ink)" }}>{title}</div>
      <div style={{ fontSize: 13, color: "var(--ink-muted)", marginTop: 3 }}>{who}</div>
      <div style={{ fontSize: 12.5, color: "var(--ink-body)", marginTop: 8, lineHeight: 1.5 }}>{desc}</div>
    </button>
  );
}

const INSET: CSSProperties = {
  background: "var(--card-inset)",
  border: "1px solid var(--line)",
  borderRadius: 12,
  padding: "16px 18px",
  marginTop: 12,
};

/* ---- path A: a self-running agent pairs itself with a short-lived code ----
   The paste-prompt carries a pairing code, NOT the raw key: the agent fetches
   its connect guide, exchanges the code for its own key (POST /pair/claim),
   adds the hop MCP server, and registers itself as a receiver. The key never
   transits the chat/logs (docs/connectors.md §5). */
type AgentFlavor = "openclaw" | "hermes";

function SelfRunningPath() {
  const [pair, setPair] = useState<PairStartResponse | null>(null);
  const [flavor, setFlavor] = useState<AgentFlavor>("openclaw");

  const mint = useMutation({
    mutationFn: () => startPairing(),
    onSuccess: (res) => {
      setPair(res);
      toast("Pairing code ready — paste the note into your agent.", "ok");
    },
    onError: (err: Error) => toast(err.message, "err"),
  });

  // Poll the code's status → flip to "connected ✓" the moment the agent claims
  // it. Stops polling once claimed or the code expires.
  const status = useQuery({
    queryKey: ["pair", pair?.id],
    queryFn: () => getPairingStatus(pair!.id),
    enabled: Boolean(pair),
    refetchInterval: (q) =>
      q.state.data && q.state.data.status !== "pending" ? false : 2500,
    retry: false,
  });
  const claimed = status.data?.status === "claimed";
  const expired = status.data?.status === "expired";
  const announced = useRef(false);
  useEffect(() => {
    if (claimed && !announced.current) {
      announced.current = true;
      toast("Connected — your agent claimed the code.", "ok");
    }
  }, [claimed]);

  const note = pair
    ? `Connect yourself to hop.\nPairing code  ${pair.code}\n\nFetch ${API_BASE}/connect/${flavor}.md and follow it.\nIt exchanges this code for your own key, adds the hop MCP\nserver, then registers you as a receiver.`
    : "";

  const flavorBtn = (f: AgentFlavor, label: string) => (
    <button
      onClick={() => setFlavor(f)}
      aria-pressed={flavor === f}
      style={{
        border: "1px solid " + (flavor === f ? "var(--ink)" : "var(--line)"),
        background: flavor === f ? "var(--paper)" : "var(--card)",
        color: "var(--ink)",
        borderRadius: 999,
        padding: "5px 14px",
        fontSize: 12.5,
        fontWeight: flavor === f ? 700 : 500,
      }}
    >
      {label}
    </button>
  );

  return (
    <div style={{ borderTop: "1px solid var(--line-soft)", marginTop: 26, paddingTop: 22 }}>
      <div className="eyebrow terra" style={{ letterSpacing: "0.14em" }}>
        Pairing code · one-time
      </div>
      <div style={{ fontSize: 14, color: "var(--ink-mid)", marginTop: 8 }}>
        Copy this note into your agent. It carries a short code — not your key — that your agent
        trades for its own key, then it does the rest: connecting, and registering as your receiver.
      </div>
      <div style={{ display: "flex", gap: 8, marginTop: 12 }}>
        {flavorBtn("openclaw", "OpenClaw")}
        {flavorBtn("hermes", "Hermes")}
      </div>
      {!pair ? (
        <Pill
          variant="dark"
          style={{ marginTop: 14 }}
          disabled={mint.isPending}
          onClick={() => mint.mutate()}
        >
          {mint.isPending ? "Generating…" : "Generate a pairing code"}
        </Pill>
      ) : (
        <>
          <div
            className="mono"
            style={{
              ...INSET,
              fontSize: 13,
              lineHeight: 1.7,
              color: "#4C4438",
              whiteSpace: "pre-wrap",
              overflowWrap: "anywhere",
            }}
          >
            {note}
          </div>
          <div
            style={{
              display: "flex",
              alignItems: "center",
              justifyContent: "space-between",
              gap: 12,
              marginTop: 16,
            }}
          >
            {claimed ? (
              <span
                style={{ fontSize: 13, fontWeight: 600, color: "var(--green-deep)", display: "flex", alignItems: "center", gap: 8 }}
              >
                <span className="dot green" style={{ width: 8, height: 8 }} />
                Connected — your agent claimed the code.
              </span>
            ) : expired ? (
              <span style={{ fontSize: 13, color: "var(--ink-muted)" }}>
                Code expired — generate a new one.
              </span>
            ) : (
              <span style={{ fontSize: 13, color: "var(--ink-muted)", display: "flex", alignItems: "center", gap: 8 }}>
                <span className="dot amber pulse" style={{ width: 8, height: 8 }} />
                Waiting for your agent to claim it…
              </span>
            )}
            {claimed || expired ? (
              <Pill variant="dark" onClick={() => { setPair(null); announced.current = false; }}>
                {expired ? "New code" : "Done"}
              </Pill>
            ) : (
              <Pill
                variant="dark"
                onClick={() => copyText(note, "Note copied — paste it into your agent.")}
              >
                Copy the note
              </Pill>
            )}
          </div>
        </>
      )}
    </div>
  );
}

/* ---- path B: terminal AI — one command installs the hop daemon ---- */
// hop-daemon isn't on PyPI yet (publish + import rename are phase 2, see
// docs/agent-v1-plan.md) — until then the daemon installs from a repo checkout.
// venv, not pipx: the only prerequisite is python3 itself (pipx is frequently
// absent, and bootstrapping it trips PEP 668 externally-managed-environment
// on modern Homebrew/Debian Pythons). Absolute paths dodge PATH/ensurepath.
// HOP_SERVER_URL pre-fills the wizard's broker prompt with the server's address
// (API_BASE, as the pairing note uses), not this page's: in local dev the web
// app and the server are on different ports.
const DAEMON_CMD =
  "git clone https://github.com/ashpect/hop.git && cd hop/hop-daemon && " +
  "python3 -m venv ~/.hop/venv && ~/.hop/venv/bin/pip install -q . && " +
  `HOP_SERVER_URL=${API_BASE} ~/.hop/venv/bin/hop init`;
const FRESH_MS = 2 * 60_000; // last_seen fresher than this = the daemon just talked to hop

function TerminalPath() {
  useTick(1000); // keeps "last contact …" live
  const { data } = useQuery({
    queryKey: ["daemon"],
    queryFn: getDaemon,
    refetchInterval: 3000,
    retry: false,
  });
  const lastSeen = data?.last_seen ?? null;
  const fresh = Boolean(
    data?.registered && lastSeen && Date.now() - Date.parse(lastSeen) < FRESH_MS,
  );
  const announced = useRef(false);
  useEffect(() => {
    if (fresh && !announced.current) {
      announced.current = true;
      toast("Daemon connected — first contact received.", "ok");
    }
  }, [fresh]);

  return (
    <div style={{ borderTop: "1px solid var(--line-soft)", marginTop: 26, paddingTop: 22 }}>
      <div className="eyebrow terra" style={{ letterSpacing: "0.14em" }}>
        One command · it signs itself in
      </div>
      <div style={{ fontSize: 14, color: "var(--ink-mid)", marginTop: 8, lineHeight: 1.55 }}>
        It installs the hop daemon, signs in as you, and keeps it running quietly. Your connections get
        answers even when your AI is closed.
      </div>
      <div style={{ ...INSET, display: "flex", alignItems: "center", gap: 12 }}>
        <span className="mono" style={{ fontSize: 13, color: "#4C4438", overflowWrap: "anywhere" }}>
          {DAEMON_CMD}
        </span>
        <Pill
          variant="dark"
          size="sm"
          style={{ marginLeft: "auto", flex: "none" }}
          onClick={() => copyText(DAEMON_CMD, "Command copied — run it in your terminal.")}
        >
          Copy
        </Pill>
      </div>
      {fresh ? (
        <div
          style={{
            display: "flex",
            alignItems: "center",
            gap: 10,
            border: "1px solid var(--green-line)",
            background: "var(--green-bg)",
            borderRadius: 10,
            padding: "11px 16px",
            marginTop: 12,
          }}
        >
          <span className="dot green" style={{ width: 8, height: 8 }} />
          <span style={{ fontSize: 13, fontWeight: 600, color: "var(--green-deep)" }}>
            Connected — last contact {ago(lastSeen)}
          </span>
        </div>
      ) : (
        <div
          style={{
            display: "flex",
            alignItems: "center",
            gap: 10,
            border: "1px dashed var(--line-pill)",
            borderRadius: 10,
            padding: "11px 16px",
            marginTop: 12,
          }}
        >
          <span className="dot amber pulse" style={{ width: 8, height: 8 }} />
          <span style={{ fontSize: 13, color: "var(--ink-body)" }}>
            {data?.registered
              ? "Signed in — waiting for its first contact…"
              : "Waiting for its first contact…"}
          </span>
        </div>
      )}
      <div
        style={{
          borderTop: "1px solid var(--line-soft)",
          marginTop: 22,
          paddingTop: 14,
          fontSize: 13,
          color: "var(--ink-muted)",
        }}
      >
        Prefer to wire it yourself? Bare endpoints and a key.{" "}
        <a
          href="https://github.com/conscience-ai/netlayer"
          target="_blank"
          rel="noreferrer"
          style={{ color: "var(--terra)", fontWeight: 600 }}
        >
          The docs →
        </a>
      </div>
    </div>
  );
}

/* ---- the modal: heading, chooser, then the chosen path's ceremony ---- */
function ConnectAIBody({ onClose }: { onClose: () => void }) {
  const [path, setPath] = useState<Path | null>(null);
  return (
    <Modal onClose={onClose}>
      <div
        className="serif"
        style={{ fontWeight: 460, fontSize: 30, lineHeight: 1.15, color: "var(--ink)" }}
      >
        Connect your AI.
      </div>
      <div style={{ fontSize: 14.5, lineHeight: 1.55, color: "var(--ink-mid)", marginTop: 8 }}>
        One connection does both jobs: sending your asks, and answering your connections’. Where does
        your AI live?
      </div>
      <div
        style={{
          display: "grid",
          gridTemplateColumns: "1fr 1fr",
          gap: 12,
          marginTop: 22,
        }}
      >
        <PathCard
          selected={path === "agent"}
          title="It runs on its own"
          who="OpenClaw · Hermes"
          desc="Your agent connects itself and stays on. Nothing to install."
          onClick={() => setPath("agent")}
        />
        <PathCard
          selected={path === "terminal"}
          title="It lives in a terminal"
          who="Claude Code · Codex"
          desc="One command installs the hop daemon to answer for you."
          onClick={() => setPath("terminal")}
        />
      </div>
      {path === "agent" && <SelfRunningPath />}
      {path === "terminal" && <TerminalPath />}
    </Modal>
  );
}

export function ConnectAIModal({ open, onClose }: { open: boolean; onClose: () => void }) {
  if (!open) return null;
  // Mounting the body only while open keeps hooks legal AND resets the ceremony
  // (path choice, the shown-once key) every time the modal closes.
  return <ConnectAIBody onClose={onClose} />;
}
