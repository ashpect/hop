// ui.tsx — small shared atoms: pills, TTL chooser, verdict badges, section
// labels, modal, and the two rule-aware text bits (the refused log line and a
// grant's "approved" / "by your rule"). All skins come from theme.css.
import type { ButtonHTMLAttributes, CSSProperties, ReactNode } from "react";
import { Link } from "react-router-dom";
import { apiErrorMessage } from "../lib/api";
import { rtPhrase } from "../lib/format";
import type { Grant, HopView } from "../types";

/* ---- Pill button ---- */
type PillVariant =
  | "dark"
  | "outline"
  | "outline-ink"
  | "danger"
  | "danger-solid"
  | "ghost"
  | "link";

export function Pill({
  variant = "outline",
  size,
  className,
  children,
  ...rest
}: ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: PillVariant;
  size?: "sm" | "lg";
}) {
  const cls = ["pill", variant, size ?? "", className ?? ""].filter(Boolean).join(" ");
  return (
    <button className={cls} {...rest}>
      {children}
    </button>
  );
}

/* ---- TTL chooser: 1h · 24h · 7d · forever ---- */
export const TTL_CHOICES: { hours: number; label: string }[] = [
  { hours: 1, label: "1h" },
  { hours: 24, label: "24h" },
  { hours: 168, label: "7d" },
  { hours: -1, label: "forever" },
];

export function TTLPills({
  value,
  onChange,
  disabled,
  size = "sm",
}: {
  value: number;
  onChange: (hours: number) => void;
  disabled?: boolean;
  size?: "sm" | "lg";
}) {
  return (
    <>
      {TTL_CHOICES.map((c) => (
        <Pill
          key={c.hours}
          size={size === "sm" ? "sm" : undefined}
          variant={value === c.hours ? "dark" : "outline"}
          disabled={disabled}
          onClick={() => onChange(c.hours)}
          aria-pressed={value === c.hours}
        >
          {c.label}
        </Pill>
      ))}
    </>
  );
}

/* ---- verdict badge: ✓ ⚠ ✗ ---- */
export function Badge({ kind }: { kind: "ok" | "warn" | "no" }) {
  const glyph = kind === "ok" ? "✓" : kind === "warn" ? "⚠" : "✗";
  return (
    <span className={"badge " + kind} aria-hidden="true">
      {glyph}
    </span>
  );
}

/* ---- section label (uppercase eyebrow above a card) ---- */
export function Section({
  label,
  side,
  tone,
  children,
}: {
  label: ReactNode;
  side?: ReactNode;
  tone?: "amber" | "terra" | "body";
  children?: ReactNode;
}) {
  return (
    <div>
      <div
        style={{
          display: "flex",
          alignItems: "baseline",
          justifyContent: "space-between",
          marginBottom: 12,
        }}
      >
        <div className={"eyebrow " + (tone ?? "body")}>{label}</div>
        {side}
      </div>
      {children}
    </div>
  );
}

/* ---- the word "rule", linked to the rule's page ---- */
function RuleLink({ id }: { id?: number | null }) {
  if (id == null) return <>rule</>;
  return (
    // stopPropagation: an Activity row opens on click
    <Link
      to={`/rules/${id}`}
      onClick={(e) => e.stopPropagation()}
      style={{ color: "var(--terra)", fontWeight: 600 }}
    >
      rule
    </Link>
  );
}

/* ---- the owner's log line for a request your rule or you refused (13-requests-and-grants.md) ---- */
export function RefusedLine({ h }: { h: HopView }) {
  const name = <span style={{ fontWeight: 600 }}>{h.counterparty}</span>;
  const what = `${h.action} your ${rtPhrase(h.resource_type)}`;
  if (h.denied_by === "rule")
    return (
      <>
        {name} tried to {what} but was denied by your <RuleLink id={h.rule_id} />.
      </>
    );
  return (
    <>
      You denied {name}’s request to {what}
    </>
  );
}

/* ---- a first load that failed: the error and a retry, never an empty state that says "nothing" ---- */
export function LoadError({
  q,
  style,
}: {
  q: { error: unknown; refetch: () => unknown };
  style?: CSSProperties;
}) {
  return (
    <div className="empty-note" role="alert" style={style}>
      Couldn’t load this: {apiErrorMessage(q.error)}
      <div style={{ marginTop: 12 }}>
        <Pill size="sm" onClick={() => void q.refetch()}>
          Try again
        </Pill>
      </div>
    </div>
  );
}

/* ---- how a grant was made: "approved", or "by your rule" (03-grants.md) ---- */
export function MadeBy({ g }: { g: Grant }) {
  if (g.made_by !== "rule") return <>approved</>;
  return (
    <>
      by your <RuleLink id={g.rule_id} />
    </>
  );
}

/* ---- modal ---- */
export function Modal({
  onClose,
  children,
  width,
}: {
  onClose: () => void;
  children: ReactNode;
  width?: number;
}) {
  return (
    <div
      className="modal-backdrop"
      onClick={onClose}
      role="dialog"
      aria-modal="true"
    >
      <div
        className="modal"
        style={width ? { width } : undefined}
        onClick={(e) => e.stopPropagation()}
      >
        {children}
      </div>
    </div>
  );
}
