// One action of a custom resource, on the resource's page (custom resources
// contract 7.6, hop-design.md 6.3). With the action of a setup (s): one line for
// what it does, whether it changes something, and behind a closed "Prompt" the
// prompt, visible only to the owner, what the asker sends, what comes back, the
// tool in hop's words and the exact call, which decides what is read or
// changed. Without a setup: what the server has, what it needs and gives.
import type { ProposalAction, ResourceAction } from "../api/types";
import { paramWords } from "../lib/words";
import { Words } from "./Sentence";

const eyeOff = (
  <svg aria-hidden="true" width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="#8C8171" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round">
    <path d="M3 12c2.2-3.6 5.3-5.5 9-5.5s6.8 1.9 9 5.5c-2.2 3.6-5.3 5.5-9 5.5S5.2 15.6 3 12z" />
    <circle cx="12" cy="12" r="2.6" />
    <path d="M5 4.5l14 15" />
  </svg>
);

/** the call as it goes out: in the template {{ and }} write one brace. With
    params it stays the template, so that {day} is a value and nothing else */
const callOf = (s: ProposalAction): string =>
  JSON.stringify(s.arguments, (_, v) => (typeof v === "string" && !s.param_words.length ? v.replace(/{{|}}/g, (b) => b[0]) : v), 2);

type Half = Pick<ResourceAction, "needs" | "gives" | "needs_words" | "gives_words">;

export function CustomAction({ a, s, server }: { a: Half; s?: ProposalAction; server?: string }) {
  const { needs, gives } = s ?? a;
  const params = s?.param_words ?? needs.params?.map((p) => ({ name: p.name, words: paramWords(p) })) ?? [];
  const sendsAndGets = (
    <>
      <div className="field-group">
        <span className="field-head">Required parameters for agent</span>
        {params.map((p) => <span key={p.name} className="field"><code>{p.name}</code>{p.words}</span>)}
        {!params.length && <span className="field">{needs.kind === "question" ? a.needs_words : "None. It takes no input."}</span>}
      </div>
      <div className="field-group">
        <span className="field-head">Agent responds with</span>
        {gives.kind === "fields" ? (
          gives.fields?.map((f) => <span key={f.name} className="field"><code>{f.name}</code>{f.about}</span>)
        ) : (
          <span className="field">{a.gives_words}</span>
        )}
      </div>
    </>
  );
  if (!s) return sendsAndGets;
  return (
    <>
      <p><Words text={s.does || a.gives_words} /></p>
      {s.changes_words && <p className="act-changes">{s.changes_words}</p>}
      <details className="call-fold">
        <summary className="field-head">Prompt</summary>
        <div className="fold-in">
          <div className="field-group">
            <span className="prompt-head">
              <span>Agent’s internal prompt</span>
              <span>{eyeOff}visible only to you</span>
            </span>
            <span className="prompt">{s.prompt}</span>
          </div>
          {sendsAndGets}
          <p className="note">{s.tool_words}</p>
          <div className="field-group">
            <span className="field-head">The exact call</span>
            <p>
              This is what is sent to {server} each time.
              {s.param_words.length ? <> hop puts the request’s values where {"{name}"} stands{/{{|}}/.test(callOf(s)) ? <>, and one brace for {"{{"} or {"}}"}</> : null}.</> : null}
            </p>
            <pre className="call">{callOf(s)}</pre>
          </div>
        </div>
      </details>
    </>
  );
}
