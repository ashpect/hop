// The open access line (hop-design.md 5.5, decisions 25 and 36): "Aditya Rao
// can read event titles on your Calendar", the pie and the time left, Revoke.
// One line per action a person holds. A revoked line dims and says so.
import type { Grant } from "../api/types";
import { pie, timeLeft } from "../lib/time";
import { openSentence } from "../lib/words";
import { Pie } from "./marks";
import { StopButton } from "./parts";
import { Sentence } from "./Sentence";

export function OpenLine({ g, now, gone, onRevoke }: { g: Grant; now: number; gone: boolean; onRevoke: () => void }) {
  const line = g.line ?? openSentence(g.person, g.action, g.resource.name);
  return (
    <article className={"open" + (gone ? " dim" : "")}>
      <span className="open-text"><Sentence s={line} ruleId={g.rule?.id} /></span>
      <span className="open-left">
        {gone ? <span className="revoked">Revoked</span> : <><Pie background={g.period === "once" ? null : pie(g.created_at, g.ends_at, now)} />{timeLeft(g, now)}</>}
      </span>
      <span className="open-end">
        {!gone && (
          <StopButton aria-label={`Revoke ${g.person.name || g.person.username} on ${g.resource.name}`} onClick={onRevoke}>
            Revoke
          </StopButton>
        )}
      </span>
    </article>
  );
}
