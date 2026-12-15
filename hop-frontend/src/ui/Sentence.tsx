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

interface Opts { ruleId?: number; noLink?: boolean; cannot?: boolean }

function PartView({ p, o }: { p: Part; o: Opts }) {
  if (p.m === "act") return <em className="m-act"><Words text={p.t} /></em>;
  if (p.m === "rule")
    return o.noLink ? (
      <span className="m-rule"><Words text={p.t} /></span>
    ) : (
      <Link className="m-rule" to={o.ruleId ? `/rules?rule=${o.ruleId}` : "/rules"}>
        <Words text={p.t} />
      </Link>
    );
  if (p.m) return <span className={CLASS[p.m]}><Words text={p.t} /></span>;
  // the card a deny rule is saved from says "cannot" in red (the Rules canvas)
  if (o.cannot && p.t.includes(" cannot "))
    return p.t.split(" cannot ").map((x, i) => (i ? <span key={i}> <span className="m-no">cannot</span> <Words text={x} /></span> : <Words key={i} text={x} />));
  return <Words text={p.t} />;
}

/** a server sentence. quiet: the lists' style, bold and italic without the
    underline. noLink: "Your rule" as words, for a sentence inside a link */
export function Sentence({ s, quiet, className, ...o }: { s: S; quiet?: boolean; className?: string } & Opts) {
  return (
    <span className={[quiet ? "quiet" : "", className ?? ""].join(" ").trim() || undefined}>
      {s.parts.map((p, i) => (
        <PartView key={i} p={p} o={o} />
      ))}
    </span>
  );
}
