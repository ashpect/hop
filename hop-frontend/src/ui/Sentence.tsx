// The marked sentence (hop-design.md 5.2): who, resource and time bold with a
// thin underline, the action in serif italic, joining words plain. "Your rule"
// is a link to the rule (decision 20). Every "'" shows as "’", and every
// [[moment]] token in the viewer's own time (contract, conventions).
import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import type { Part, Sentence as S } from "../api/types";
import { localTime, momentWords, sentenceParts } from "../lib/time";

/** a text with its [[moments]] as <time> in local words, and curly apostrophes */
export function Words({ text }: { text: string }): ReactNode {
  return sentenceParts(text).map((p, i) => {
    if (i % 2 === 0) return p.replace(/'/g, "’");
    const words = momentWords(p);
    return words ? (
      <time key={i} dateTime={p} title={localTime(p)}>
        {words}
      </time>
    ) : (
      `[[${p}]]`
    );
  });
}

const CLASS: Record<string, string> = { who: "m-b m-who", res: "m-b m-res", time: "m-b m-time" };

function PartView({ p, ruleId }: { p: Part; ruleId?: number }) {
  if (p.m === "act") return <em className="m-act"><Words text={p.t} /></em>;
  if (p.m === "rule")
    return (
      <Link className="m-rule" to={ruleId ? `/rules?rule=${ruleId}` : "/rules"}>
        <Words text={p.t} />
      </Link>
    );
  if (p.m) return <span className={CLASS[p.m]}><Words text={p.t} /></span>;
  return <Words text={p.t} />;
}

/** a server sentence. quiet: the lists' style, bold and italic without the underline */
export function Sentence({ s, ruleId, quiet, className }: { s: S; ruleId?: number; quiet?: boolean; className?: string }) {
  return (
    <span className={[quiet ? "quiet" : "", className ?? ""].join(" ").trim() || undefined}>
      {s.parts.map((p, i) => (
        <PartView key={i} p={p} ruleId={ruleId} />
      ))}
    </span>
  );
}
