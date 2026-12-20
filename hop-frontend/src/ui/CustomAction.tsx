// One action of a custom resource (custom resources contract 7.6), on the
// proposal's page and on the resource's page. With the action of a setup (s):
// the prompt, read only and visible only to the owner; what the asker sends;
// what comes back; the tool in hop's words; whether it changes something; and
// the exact call. The call, not the prompt, decides what is read or changed,
// so the proposal's page shows it open (callOpen). Without a setup: what the
// server has, what it needs and gives.
import type { ProposalAction, ResourceAction } from "../api/types";
import { paramWords } from "../lib/words";

const eyeOff = (
  <svg aria-hidden="true" width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="#8C8171" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round">
    <path d="M3 12c2.2-3.6 5.3-5.5 9-5.5s6.8 1.9 9 5.5c-2.2 3.6-5.3 5.5-9 5.5S5.2 15.6 3 12z" />
    <circle cx="12" cy="12" r="2.6" />
    <path d="M5 4.5l14 15" />
  </svg>
);

type Half = Pick<ResourceAction, "needs" | "gives" | "gives_words">;

export function CustomAction({ a, s, server, callOpen }: { a: Half; s?: ProposalAction; server?: string; callOpen: boolean }) {
  const fields = (s ?? a).gives;
  const call = (
    <>
      <p>
        This is what is sent to {server} each time.
        {s?.param_words.length ? <> hop puts the request’s values where {"{name}"} stands.</> : null}
      </p>
      <pre className="call">{JSON.stringify(s?.arguments, null, 2)}</pre>
    </>
  );
  return (
    <>
      {s && (
        <div className="field-group">
          <span className="prompt-head">
            <span>Agent’s internal prompt</span>
            <span>{eyeOff}visible only to you</span>
          </span>
          <span className="prompt">{s.prompt}</span>
        </div>
      )}
      <div className="field-group">
        <span className="field-head">Required parameters for agent</span>
        {s ? (
          s.param_words.map((p) => <span key={p.name} className="field"><code>{p.name}</code>{p.words}</span>)
        ) : a.needs.kind === "params" ? (
          a.needs.params?.map((p) => <span key={p.name} className="field"><code>{p.name}</code>{paramWords(p)}</span>)
        ) : null}
        {(s ? !s.param_words.length : a.needs.kind !== "params") && <span className="field">None. It takes no input.</span>}
      </div>
      <div className="field-group">
        <span className="field-head">Agent responds with</span>
        {fields.kind === "fields" ? (
          fields.fields?.map((f) => <span key={f.name} className="field"><code>{f.name}</code>{f.about}</span>)
        ) : (
          <span className="field">{a.gives_words}</span>
        )}
      </div>
      {s && <p className="note">{s.tool_words}</p>}
      {s?.changes_words && <p className="act-changes">{s.changes_words}</p>}
      {s &&
        (callOpen ? (
          <div className="field-group">
            <span className="field-head">The exact call</span>
            {call}
          </div>
        ) : (
          <details className="call-fold">
            <summary className="field-head">The exact call</summary>
            <div className="field-group">{call}</div>
          </details>
        ))}
    </>
  );
}
