// The resource card (hop-design.md 5.13): one component for anything the owner
// may add, whoever wrote its actions (lib/card.ts fills it). The owner picks
// actions and adds them; a field for what only they know; one line for each
// action, with its prompt closed inside; and the text box for Change and Add
// an action, in the card. What a press does is the caller's: AppCard and
// AgentProposal in rooms/AddResources.tsx. A press that fails says why here.
import { useEffect, useId, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { errorText } from "../api/http";
import { ADDING, LOOKING, addWords, cardNow, type Card } from "../lib/card";
import { flips, setBox, useBox } from "../lib/claudeBox";
import { useFocusKept } from "../lib/useFocusKept";
import { changeAbout, changeText, upperFirst } from "../lib/words";
import { ClaudeBox } from "./ClaudeBox";
import { Icon, Thing } from "./marks";
import { MainButton, SecondButton } from "./parts";
import { Words } from "./Sentence";

/** where the owner connects an app of Claude Code */
const CONNECTORS = "https://claude.ai/customize/connectors";

export function ResourceCard({ c, box, draft, onAdd, onReject, onUndo, onSuggest, onStop, onLook }: {
  c: Card;
  box: string; // whose text box it has (lib/claudeBox.ts), which keeps the chips the owner flipped too
  draft: string; // on what: the proposal, or the app
  onAdd?: (on: string[], value: string) => Promise<unknown>;
  onReject?: () => void;
  onUndo?: () => void;
  onSuggest?: () => Promise<unknown>;
  onStop?: () => Promise<unknown>;
  onLook?: () => Promise<unknown>;
}) {
  const qc = useQueryClient();
  const b = useBox(box);
  const uid = useId();
  const [typed, setTyped] = useState<string | null>(null);
  const [said, setSaid] = useState(""); // why the last press did nothing
  const [doing, setDoing] = useState<"" | "adding" | "looking" | "again">(""); // a press on its way
  const [opened, setOpened] = useState<boolean | null>(null);
  const [prompts, setPrompts] = useState<string[]>([]); // the actions whose prompt is open
  const [undone, setUndone] = useState(false); // the x takes the focus only back from Undo
  const field = useRef<HTMLInputElement>(null);

  const state = doing === "adding" || doing === "looking" ? doing : c.state;
  const ref = useFocusKept<HTMLElement>(state + doing + !!onUndo);
  const own = flips(b, draft, c.actions);
  const { on, asks, value, missing, warn } = cardNow(c, own, typed);
  const open = opened ?? !!c.byAgent;
  const pick = state === "pick";
  const sub = doing === "adding" ? ADDING : doing === "looking" ? LOOKING : c.sub;

  const press = async (what: "adding" | "looking" | "again", go?: () => Promise<unknown>) => {
    setSaid("");
    setDoing(what);
    try {
      await go?.();
      if (what !== "again") setBox(qc, box, { own: {} }); // the next actions here start anew
    } catch (e) {
      setSaid(errorText(e));
    }
    setDoing("");
  };
  const add = () => {
    if (missing) {
      setSaid(missing);
      field.current?.focus();
    } else void press("adding", () => onAdd!(on, value.trim()));
  };

  // the box opens with the cursor in it, and gives the focus back to what opened it
  const moved = useRef(false);
  const openBox = (more: boolean) => {
    moved.current = true;
    setBox(qc, box, { open: true, add: more, own, of: draft }); // what comes of it starts from these picks
  };
  const closeBox = () => {
    moved.current = true;
    setBox(qc, box, { open: false, at: "write", copied: false, problem: "" });
  };
  useEffect(() => {
    if (moved.current) ref.current?.querySelector<HTMLElement>(b.open ? "textarea" : `[data-opens="${b.add}"]`)?.focus();
    moved.current = false;
  }, [b.open, b.add, ref]);
  // it took the place of the card whose box waited, and that one had the focus:
  // its part of the page holds it now
  const changed = !!b.changed;
  useEffect(() => {
    if (changed && document.activeElement?.matches(".add-part")) ref.current?.focus({ preventScroll: true });
  }, [changed, ref]);

  return (
    <article ref={ref} tabIndex={-1} aria-label={c.name} className="acard">
      <div className="acard-top">
        <Thing r={{ kind: "custom", name: c.name }} mid />
        <div className="acard-who">
          <strong>{c.name}</strong>
          {c.problem && !doing ? <span role="alert" className="amber"><Words text={c.sub} />{c.sub.includes("claude.ai") && <> <a href={CONNECTORS} target="_blank" rel="noreferrer">Open claude.ai</a></>}</span>
            : state === "missing" ? <span>Connect it at <a href={CONNECTORS} target="_blank" rel="noreferrer">claude.ai</a>, then look again.</span>
            : <span><Words text={sub} /></span>}
        </div>
        {state === "unknown" && <SecondButton data-focus aria-label={`Suggest actions for ${c.name}`} onClick={() => void press("looking", onSuggest)}>Suggest actions</SecondButton>}
        {pick && (on.length ? <MainButton aria-label={`${addWords(on.length)} of ${c.name}`} onClick={add}>{addWords(on.length)}</MainButton> : <span className="meta none">Pick an action</span>)}
        {pick && onReject && <button type="button" data-focus={undone || undefined} className="acard-x" title="Reject" aria-label={`Reject ${c.name}`} onClick={onReject}>{Icon.x("#756A5C", 15)}</button>}
        {state === "rejected" && onUndo && (
          <button type="button" data-focus className="link" aria-label={`Undo rejecting ${c.name}`} onClick={() => {
            setUndone(true);
            onUndo();
          }}>
            Undo
          </button>
        )}
        {/* always there, so that each state is said once */}
        <span role="status" className={state === "added" ? "added" : "meta"}>
          {state === "adding" ? "Setting up…" : state === "looking" ? "Looking…" : doing === "again" ? "Looking again…"
            : state === "added" ? <><span aria-hidden="true" className="dot" />Added</> : ""}
        </span>
        {state === "looking" && onStop && !doing && <button type="button" data-focus className="btn-quiet" onClick={() => void press("again", onStop)}>Stop</button>}
        {state === "missing" && doing !== "again" && <SecondButton data-focus aria-label={`Look again for ${c.name}`} onClick={() => void press("again", onLook)}>Look again</SecondButton>}
        {state === "waits" && <Link className="link" to="/?waiting=agents">See it on Home</Link>}
        {state === "added" && c.open && <Link className="link" aria-label={`Open ${c.name}`} to={c.open}>Open</Link>}
      </div>

      {said && !(pick && asks) && <div role="alert" className="acard-in amber"><Words text={said} /></div>}

      {(pick || ((state === "missing" || state === "answered") && c.actions.length > 0)) && (
        <div className="acard-in">
          {pick && c.notes?.map((n) => <p key={n} className="note"><Words text={n} /></p>)}
          {pick && (
            <div role="group" aria-label="Actions to add" className="acts">
              {c.actions.map((a) => {
                const is = on.includes(a.name);
                return (
                  <button key={a.name} type="button" role="checkbox" aria-checked={is} className="act-chip" onClick={() => {
                    setBox(qc, box, { own: { ...own, [a.name]: !is }, of: draft });
                    setSaid(""); // it may have been about the field, which can go with this chip
                  }}>
                    {is ? Icon.tick() : <span aria-hidden="true" className="act-box" />}{upperFirst(a.name)}
                  </button>
                );
              })}
              <button type="button" data-opens="true" className="act-chip act-own" onClick={() => openBox(true)}>{Icon.plus("#756A5C", 13)}Add an action</button>
            </div>
          )}
          {pick && <div aria-live="polite" className="amber">{warn}</div>}
          {pick && asks && (
            <>
              <label className="acard-field">
                {c.field!.label}
                <input ref={field} className={"input" + (said ? " miss" : "")} placeholder={c.field!.hint} value={value} aria-invalid={!!said || undefined} aria-describedby={said ? uid : undefined}
                  onChange={(e) => {
                    setTyped(e.target.value);
                    setSaid("");
                  }} />
              </label>
              {said && <div id={uid} role="alert" className="amber"><Words text={said} /></div>}
            </>
          )}
          <div className="acard-links">
            <button type="button" className="btn-quiet" aria-expanded={open} onClick={() => setOpened(!open)}>
              What it does{open ? Icon.up("#756A5C", 14) : Icon.down("#756A5C", 14)}
            </button>
            {pick && (!b.open || b.add) && <button type="button" data-opens="false" className="link" onClick={() => openBox(false)}>Change</button>}
          </div>
          {open && (
            <div className="acard-does">
              {c.actions.map((a) => (
                <div key={a.name}>
                  <strong>{upperFirst(a.name)}</strong>
                  <span><Words text={a.does} /></span>
                  <button type="button" className="btn-quiet" aria-expanded={prompts.includes(a.name)} aria-label={`Prompt of ${a.name}`}
                    onClick={() => setPrompts(prompts.includes(a.name) ? prompts.filter((x) => x !== a.name) : [...prompts, a.name])}>
                    Prompt
                  </button>
                  {prompts.includes(a.name) && <span className="prompt">{a.prompt}</span>}
                </div>
              ))}
            </div>
          )}
          {pick && b.open && (
            <div className="acard-box">
              <ClaudeBox id={box} ask={b.add ? "What else should people be able to request?" : "What should be different?"}
                hint={b.add ? "See how busy my week is" : "Also let them see a busy week"}
                about={changeAbout(c.name, b.add, c.actions.map((a) => a.name))} frame={(words) => changeText(c.name, !!c.known, on, words)}
                shows="This card changes when it is ready." onCancel={closeBox} />
            </div>
          )}
        </div>
      )}
    </article>
  );
}
