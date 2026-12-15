// Activity — "Everything that hopped." (design §2f). Fully real: the live
// hops feed (GET /hops, polled), client-side Sent/Received filters, the
// expand-to-ask-and-answer detail, and a real JSON export of the trail.
import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { getHops } from "../api/hops";
import { POLL_MS } from "../lib/config";
import { actionPast, agoShort, rtPhrase } from "../lib/format";
import { outcome } from "../lib/outcomes";
import { useTick } from "../lib/useTick";
import { LoadError, Pill, RefusedLine } from "../components/ui";
import { toast } from "../components/Toast";
import type { HopView } from "../types";

type Filter = "all" | "sent" | "received";

const FILTERS: { id: Filter; label: string }[] = [
  { id: "all", label: "All" },
  { id: "sent", label: "Sent" },
  { id: "received", label: "Received" },
];

function sentence(h: HopView) {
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

function FeedItem({ h, open, onToggle }: { h: HopView; open: boolean; onToggle: () => void }) {
  const o = outcome(h);
  const sent = h.direction === "sent";
  return (
    <div style={open ? { background: "#FCFAF2" } : undefined}>
      {/* a div, not a button: a refused row holds a link to its rule. The chevron is the button */}
      <div
        onClick={onToggle}
        style={{
          display: "flex",
          alignItems: "baseline",
          gap: 12,
          padding: "16px 26px",
          fontSize: 14.5,
          cursor: "pointer",
        }}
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
          {sentence(h)}
        </span>
        <span style={{ marginLeft: "auto", color: o.color, fontWeight: 600, flex: "none" }}>{o.text}</span>
        <span style={{ color: "var(--ink-muted)", flex: "none", width: 56, textAlign: "right" }}>
          {agoShort(h.created_at)}
        </span>
        <button
          onClick={(e) => {
            e.stopPropagation(); // or the row's own click toggles it straight back
            onToggle();
          }}
          aria-expanded={open}
          aria-label={open ? "Hide the ask and the answer" : "Show the ask and the answer"}
          style={{ color: "var(--ink-muted)", flex: "none" }}
        >
          {open ? "⌃" : "⌄"}
        </button>
      </div>
      {open && (
        <div
          style={{
            display: "grid",
            gridTemplateColumns: "1fr 1fr",
            gap: 16,
            padding: "4px 26px 22px 58px",
          }}
        >
          <div className="card" style={{ borderRadius: 12, padding: "16px 18px" }}>
            <div
              style={{
                fontSize: 11.5,
                fontWeight: 700,
                letterSpacing: "0.1em",
                textTransform: "uppercase",
                color: "var(--ink-muted)",
                marginBottom: 8,
              }}
            >
              The ask
            </div>
            <div
              className="serif"
              style={{
                fontStyle: "italic",
                fontSize: 16,
                lineHeight: 1.45,
                color: "var(--ink)",
                whiteSpace: "pre-wrap",
                wordBreak: "break-word",
              }}
            >
              “{h.message}”
            </div>
          </div>
          <div className="card" style={{ borderRadius: 12, padding: "16px 18px" }}>
            <div
              style={{
                fontSize: 11.5,
                fontWeight: 700,
                letterSpacing: "0.1em",
                textTransform: "uppercase",
                color: "var(--ink-muted)",
                marginBottom: 8,
              }}
            >
              What went back
            </div>
            <div
              style={{
                fontSize: 14,
                lineHeight: 1.5,
                color: "var(--ink)",
                whiteSpace: "pre-wrap",
                wordBreak: "break-word",
              }}
            >
              {h.response_text || h.status_reason || "—"}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

export function Activity() {
  useTick(1000); // keep the time column live
  const [filter, setFilter] = useState<Filter>("all");
  const [open, setOpen] = useState<string | null>(null);

  const hopsQ = useQuery({ queryKey: ["hops"], queryFn: getHops, refetchInterval: POLL_MS });
  const hops = useMemo(
    () =>
      [...(hopsQ.data?.hops ?? [])].sort(
        (a, b) => Date.parse(b.created_at) - Date.parse(a.created_at),
      ),
    [hopsQ.data],
  );
  const shown = filter === "all" ? hops : hops.filter((h) => h.direction === filter);

  function exportTrail() {
    const blob = new Blob([JSON.stringify(hops, null, 2)], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `hop-activity-${new Date().toISOString().slice(0, 10)}.json`;
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
    toast("The trail is yours — a JSON file, every hop included.", "ok");
  }

  return (
    <div>
      <div
        style={{
          display: "flex",
          alignItems: "center",
          justifyContent: "space-between",
          gap: 14,
          flexWrap: "wrap",
        }}
      >
        <div className="h-room">Everything that hopped.</div>
        <div style={{ display: "flex", alignItems: "center", gap: 10 }}>
          {FILTERS.map((f) => (
            <Pill
              key={f.id}
              size="sm"
              variant={filter === f.id ? "dark" : "outline"}
              aria-pressed={filter === f.id}
              style={{ padding: "7px 16px", fontSize: 13.5 }}
              onClick={() => setFilter(f.id)}
            >
              {f.label}
            </Pill>
          ))}
          <button
            style={{ color: "var(--ink-body)", padding: "7px 10px", fontSize: 13.5, fontWeight: 600 }}
            disabled={hops.length === 0}
            onClick={exportTrail}
          >
            Export the trail ↓
          </button>
        </div>
      </div>

      {hopsQ.isLoading ? null : hopsQ.isLoadingError ? (
        <LoadError q={hopsQ} style={{ marginTop: 24 }} />
      ) : shown.length === 0 ? (
        <div className="empty-note" style={{ marginTop: 24 }}>
          {hops.length === 0
            ? "Nothing has hopped yet. When your agent asks — or answers — it lands here."
            : filter === "sent"
              ? "Nothing sent yet."
              : "Nothing received yet."}
        </div>
      ) : (
        <div className="card rows" style={{ marginTop: 24, overflow: "hidden" }}>
          {shown.map((h) => (
            <FeedItem
              key={h.id}
              h={h}
              open={open === h.id}
              onToggle={() => setOpen(open === h.id ? null : h.id)}
            />
          ))}
        </div>
      )}
    </div>
  );
}
