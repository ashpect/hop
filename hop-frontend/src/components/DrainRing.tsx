// DrainRing — the app's signature: a tiny ring that empties as a grant drains.
// Always rendered next to the number and the word (three channels agree —
// never color alone). Spec from the canvas: r=9, stroke 3.5, rotated -90°.
import type { Drain } from "../lib/format";

const CIRC = 2 * Math.PI * 9; // ≈56.55

export function DrainRing({ d, size = 22 }: { d: Drain; size?: number }) {
  if (d.state === "forever") {
    return (
      <span
        className="serif"
        style={{ fontSize: Math.round(size * 0.86), color: "var(--ink-body)", width: size, textAlign: "center", flex: "none" }}
        aria-label="forever"
      >
        ∞
      </span>
    );
  }
  const dash = Math.max(0.01, d.fraction) * CIRC;
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      style={{ transform: "rotate(-90deg)", flex: "none" }}
      role="img"
      aria-label={d.label}
    >
      <circle cx="12" cy="12" r="9" fill="none" stroke="var(--line-soft)" strokeWidth="3.5" />
      {d.state !== "expired" && (
        <circle
          cx="12"
          cy="12"
          r="9"
          fill="none"
          stroke={d.color}
          strokeWidth="3.5"
          strokeLinecap="round"
          strokeDasharray={`${dash} ${CIRC}`}
        />
      )}
    </svg>
  );
}

/** Ring + number + word, the full three-channel readout. */
export function DrainReadout({ d, width = 96 }: { d: Drain; width?: number }) {
  const fading = d.state === "fading";
  return (
    <span style={{ display: "inline-flex", alignItems: "center", gap: 9, flex: "none" }}>
      <DrainRing d={d} />
      <span
        style={{
          fontSize: 14,
          fontWeight: fading ? 700 : 600,
          color: fading ? "var(--terra-deep)" : "var(--ink)",
          width,
        }}
      >
        {d.label}
      </span>
    </span>
  );
}
