// Sharing — kinds of things, not tools (canvas 2e). Cards come from the live
// catalog (GET /resources); each status line is a client-side join of
// GET /grants (who holds live access) and GET /requests (asks waiting on you),
// polled on the app cadence. "Define a kind" is just a name and its verbs →
// POST /resources/types.
import { useState } from "react";
import type { ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { createResourceType, getGrants, getRequests } from "../api/access";
import { useCatalog } from "../lib/useCatalog";
import type { CatalogEntry, Grant, PendingRequest } from "../types";
import { Pill } from "../components/ui";
import { toast } from "../components/Toast";
import { POLL_MS } from "../lib/config";
import { isPending } from "../lib/pending";

function errText(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

const cap = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

/* ---- little verb chip (display-only) ---- */
function Chip({ children }: { children: ReactNode }) {
  return (
    <span
      style={{
        border: "1px solid var(--line)",
        borderRadius: 999,
        padding: "4px 11px",
        whiteSpace: "nowrap",
        fontSize: 12.5,
        fontWeight: 600,
        color: "var(--ink)",
      }}
    >
      {children}
    </span>
  );
}

/* ---- the status line: asks waiting > live grants > quiet truths ---- */
function statusLine(
  entry: CatalogEntry,
  grants: Grant[],
  grantsLoaded: boolean,
  requests: PendingRequest[],
): ReactNode {
  const waiting = requests.filter((r) => r.resource_type === entry.type).length;
  if (waiting > 0) {
    return (
      <>
        <span style={{ fontWeight: 600 }}>{waiting}</span>{" "}
        {waiting === 1 ? "ask" : "asks"} waiting on you
      </>
    );
  }
  if (!grantsLoaded) return " "; // hold the line while grants load
  const now = Date.now();
  const people = new Set(
    grants
      .filter(
        (g) =>
          g.resource_type === entry.type &&
          (!g.expires_at || Date.parse(g.expires_at) > now),
      )
      .map((g) => g.grantee_username),
  ).size;
  if (people === 0) return "shared with no one";
  return (
    <>
      shared with{" "}
      <span style={{ fontWeight: 600 }}>
        {people} {people === 1 ? "person" : "people"}
      </span>{" "}
      right now
    </>
  );
}

function KindCard({
  entry,
  status,
  index,
}: {
  entry: CatalogEntry;
  status: ReactNode;
  index: number;
}) {
  let name: string;
  if (entry.custom) name = entry.type;
  else name = cap(entry.type);

  let verbs: string[];
  if (entry.type === "contacts") verbs = ["read only, by design"];
  else verbs = entry.verbs.map((v) => v.name);

  return (
    <div
      style={{
        background: "var(--card)",
        border: entry.custom
          ? "1px dashed var(--line-dashed)"
          : "1px solid var(--line)",
        borderRadius: 16,
        padding: 24,
        animation: `arrive 0.5s ease-out ${index * 0.06}s both`,
      }}
    >
      <div className="serif" style={{ fontSize: 22, color: "var(--ink)" }}>
        {name}
        {entry.custom && (
          <span className="tag" style={{ marginLeft: 8, verticalAlign: 4 }}>
            yours
          </span>
        )}
      </div>
      <div style={{ display: "flex", gap: 6, marginTop: 10, flexWrap: "wrap" }}>
        {verbs.map((v) => (
          <Chip key={v}>{v}</Chip>
        ))}
      </div>
      <div style={{ fontSize: 13, color: "var(--ink-body)", marginTop: 14 }}>
        {status}
      </div>
    </div>
  );
}

/* ---- toggleable verb chip for the define card ---- */
function VerbChip({
  on,
  onClick,
  children,
}: {
  on: boolean;
  onClick: () => void;
  children: ReactNode;
}) {
  return (
    <button
      type="button"
      aria-pressed={on}
      onClick={onClick}
      style={{
        border: on ? "1px solid var(--ink)" : "1px solid var(--line-pill)",
        background: on ? "var(--ink)" : "transparent",
        color: on ? "var(--dark-text)" : "var(--ink)",
        borderRadius: 999,
        padding: "4px 11px",
        whiteSpace: "nowrap",
        fontSize: 12.5,
        fontWeight: 600,
      }}
    >
      {children}
      {on ? " ✓" : ""}
    </button>
  );
}

const BUILTIN_VERBS = ["read", "edit"];

function DefineKind({ index }: { index: number }) {
  const qc = useQueryClient();
  const [name, setName] = useState("");
  const [verbs, setVerbs] = useState<string[]>(["read"]);
  const [custom, setCustom] = useState("");

  const create = useMutation({
    mutationFn: () => createResourceType({ name: name.trim(), verbs }),
    onSuccess: () => {
      toast(`“${name.trim()}” is a kind now — yours to share.`, "ok");
      qc.invalidateQueries({ queryKey: ["resources"] });
      setName("");
      setVerbs(["read"]);
      setCustom("");
    },
    onError: (err) => {
      if (isPending(err)) {
        toast("Defining kinds lands shortly — the backend stub is being wired.", "warn");
      } else {
        toast(errText(err), "err");
      }
    },
  });

  const toggle = (v: string) =>
    setVerbs((prev) =>
      prev.includes(v) ? prev.filter((x) => x !== v) : [...prev, v],
    );

  function addCustomVerb() {
    const v = custom.trim().toLowerCase();
    if (!v) return;
    setVerbs((prev) => (prev.includes(v) ? prev : [...prev, v]));
    setCustom("");
  }

  const customVerbs = verbs.filter((v) => !BUILTIN_VERBS.includes(v));

  return (
    <div
      className="card-band"
      style={{ padding: 24, animation: `arrive 0.5s ease-out ${index * 0.06}s both` }}
    >
      <div
        className="serif"
        style={{ fontStyle: "italic", fontSize: 22, color: "var(--ink)" }}
      >
        Define a kind
      </div>
      <div
        style={{
          fontSize: 13.5,
          color: "var(--ink-body)",
          marginTop: 8,
          lineHeight: 1.5,
        }}
      >
        A kind is just a name and its verbs; your agent decides what it means.
      </div>
      <input
        className="input"
        value={name}
        onChange={(e) => setName(e.target.value)}
        placeholder="Plants"
        aria-label="Name of the kind"
        style={{
          fontFamily: "var(--serif)",
          fontSize: 16,
          borderRadius: 10,
          padding: "9px 14px",
          marginTop: 12,
          caretColor: "var(--terra)",
        }}
      />
      <div
        style={{
          display: "flex",
          gap: 6,
          marginTop: 10,
          flexWrap: "wrap",
          alignItems: "center",
        }}
      >
        {BUILTIN_VERBS.map((v) => (
          <VerbChip key={v} on={verbs.includes(v)} onClick={() => toggle(v)}>
            {v}
          </VerbChip>
        ))}
        {customVerbs.map((v) => (
          <VerbChip key={v} on onClick={() => toggle(v)}>
            {v}
          </VerbChip>
        ))}
        <input
          value={custom}
          onChange={(e) => setCustom(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              addCustomVerb();
            }
          }}
          onBlur={addCustomVerb}
          placeholder="+ verb"
          aria-label="Add a custom verb"
          style={{
            border: "1px dashed var(--line-dashed)",
            background: "transparent",
            borderRadius: 999,
            padding: "4px 11px",
            fontSize: 12.5,
            fontWeight: 600,
            color: "var(--ink-body)",
            width: 82,
          }}
        />
      </div>
      <Pill
        variant="dark"
        size="sm"
        style={{ marginTop: 14 }}
        disabled={!name.trim() || verbs.length === 0 || create.isPending}
        onClick={() => create.mutate()}
      >
        {create.isPending ? "Defining…" : "Define it"}
      </Pill>
    </div>
  );
}

export function Sharing() {
  const { catalog } = useCatalog();
  const grantsQ = useQuery({
    queryKey: ["grants"],
    queryFn: getGrants,
    refetchInterval: POLL_MS,
  });
  const requestsQ = useQuery({
    queryKey: ["requests"],
    queryFn: getRequests,
    refetchInterval: POLL_MS,
  });
  const grants = grantsQ.data?.grants ?? [];
  const grantsLoaded = grantsQ.data !== undefined;
  const requests = requestsQ.data?.pending ?? [];

  // canvas order: builtins, then your own kinds
  const kinds = [...catalog].sort((a, b) => Number(a.custom) - Number(b.custom));

  return (
    <div>
      <div className="h-room">What you can share.</div>
      <div className="sub-room">
        Kinds of things, not tools. How each one is actually backed is your
        business; hop never connects to anything.
      </div>
      <div
        style={{
          display: "grid",
          gridTemplateColumns: "repeat(auto-fit, minmax(240px, 1fr))",
          gap: 18,
          marginTop: 32,
        }}
      >
        {kinds.map((entry, i) => (
          <KindCard
            key={entry.type_id}
            entry={entry}
            index={i}
            status={statusLine(entry, grants, grantsLoaded, requests)}
          />
        ))}
        <DefineKind index={kinds.length} />
      </div>
    </div>
  );
}
