// The request card (hop-design.md 5.4, decision 32): the asker's mark, the
// sentence the server wrote, the asker's username (two people may share a
// name), the device and when it was asked, the typed values of a custom action
// (decision D-12 of the custom resources build), the question of an ask, then
// Allow with what it gives, Deny, and "Set a rule". No time picker, no levels.
// Answering makes the card leave.
import { Link } from "react-router-dom";
import type { WaitingRequest } from "../api/types";
import { useDecide } from "../lib/queries";
import { ago } from "../lib/time";
import { setRuleText } from "../lib/words";
import { Avatar } from "./marks";
import { AllowButton, StopButton } from "./parts";
import { Sentence, Words } from "./Sentence";

export function RequestCard({ r, now }: { r: WaitingRequest; now: number }) {
  const decide = useDecide();
  const busy = decide.isPending;
  const params = Object.entries(r.inputs.params ?? {});
  return (
    <div className="req">
      <div className="req-top">
        <Avatar p={r.person} />
        <div style={{ minWidth: 0 }}>
          <div className="sentence"><Sentence s={r.sentence} /></div>
          <div className="req-meta">@{r.person.username} · {r.device.name} · asked {ago(r.created_at, now)}</div>
          {params.length > 0 && (
            <div className="req-params">
              {params.map(([k, v], i) => <span key={k}>{i ? " · " : ""}<code>{k}</code> {v}</span>)}
            </div>
          )}
        </div>
      </div>
      {r.inputs.question && (
        <div className="req-q">“<Words text={r.inputs.question} />”</div>
      )}
      <div className="req-row">
        <AllowButton words={r.allow_words} disabled={busy} onClick={() => decide.mutate({ id: r.id, answer: "allow" })} />
        <StopButton disabled={busy} onClick={() => decide.mutate({ id: r.id, answer: "deny" })}>Deny</StopButton>
        <Link className="link" to="/rules" state={{ say: setRuleText(r.person, r.act_phrase, r.resource.name) }}>
          Set a rule
        </Link>
      </div>
    </div>
  );
}
