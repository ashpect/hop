// The text box for Claude Code (hop-design.md 5.14), the one of Custom and of
// each card: say it, written out, hand it over, wait. lib/claudeBox.ts moves
// it. With no door (the web) the text can only be copied. onCancel: inside a
// card, where the box can be closed again.
import { useQueryClient } from "@tanstack/react-query";
import { FITS, copyText, openClaude, rowsOf, setBox, useBox, writeOut } from "../lib/claudeBox";
import { hasDoor, useMode } from "../lib/mode";
import { useWaiting } from "../lib/queries";
import { useFocusKept } from "../lib/useFocusKept";
import { MainButton, SecondButton } from "./parts";

export function ClaudeBox({ id, ask, hint, about, frame, shows, onCancel }: {
  id: string; ask: string; hint: string;
  about: string;                       // one line of context for the run that writes the words out
  frame: (words: string) => string;    // the text around them
  shows: string;                       // what happens here when it is ready
  onCancel?: () => void;
}) {
  const qc = useQueryClient();
  const door = hasDoor(useMode());
  const b = useBox(id);
  const seen = (useWaiting().data?.proposals ?? []).map((p) => p.id);
  const ref = useFocusKept<HTMLDivElement>(b.at);
  const long = b.prompt.length > FITS;
  const next = () => {
    if (b.text.trim()) void writeOut(qc, id, door, about, frame);
    else ref.current?.querySelector("textarea")?.focus();
  };
  return (
    <div ref={ref} role="group" aria-label={ask} tabIndex={-1} className="cbox">
      {b.at === "write" && (
        <div className="cbox-step">
          <label>
            <span>{ask}</span>
            <textarea data-focus rows={2} className="input" maxLength={1000} value={b.text} placeholder={hint} onChange={(e) => setBox(qc, id, { text: e.target.value })} />
          </label>
          <div className="cbox-acts">
            <MainButton onClick={next}>Continue</MainButton>
            {onCancel && <button type="button" className="btn-quiet" onClick={onCancel}>Cancel</button>}
          </div>
        </div>
      )}
      {b.at === "ready" && (
        <div className="cbox-step">
          <label>
            <span>This is what Claude Code gets. Change it if you like.</span>
            <textarea data-focus rows={rowsOf(b.prompt)} className="input quiet-fill" value={b.prompt} onChange={(e) => setBox(qc, id, { prompt: e.target.value, copied: false, problem: "" })} />
          </label>
          <div className="cbox-acts">
            {door && !long && <MainButton onClick={() => void openClaude(qc, id, seen)}>Open Claude Code</MainButton>}
            <SecondButton onClick={() => void copyText(qc, id, seen)}>{b.copied ? "Copied" : "Copy the text"}</SecondButton>
            <button type="button" className="btn-quiet" onClick={() => setBox(qc, id, { at: "write", copied: false, problem: "" })}>Back</button>
            {b.problem ? <span role="alert" className="amber">{b.problem}</span> : (
              <span role="status">
                {b.copied ? "Copied. Paste it in your agent." : !door ? "Paste it in Claude Code on your Mac." : long ? "Too long to open with it. Copy it." : "It opens with this text in it. Press Return there."}
              </span>
            )}
          </div>
        </div>
      )}
      {/* always there, so that each step is said once */}
      <div role="status">
        {b.at === "busy" && <><strong>Writing it out for Claude Code…</strong> <span>A few seconds.</span></>}
        {b.at === "waits" && <><strong className="big">Waiting for Claude Code.</strong><br /><span>Press Return in Claude Code, and answer what it asks. {shows}</span></>}
      </div>
      {b.at === "waits" && (
        <div className="cbox-acts">
          <button type="button" className="link" onClick={() => setBox(qc, id, { at: "ready", copied: false })}>Nothing opened?</button>
          <button type="button" className="btn-quiet" onClick={onCancel ?? (() => setBox(qc, id, { at: "write", copied: false }))}>Stop waiting</button>
        </div>
      )}
    </div>
  );
}
