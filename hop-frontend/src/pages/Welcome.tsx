// Steps 3 and 4 of setting up the Hop app (05-onboarding.md; design: OnbAgent,
// OnbReady), on one page with no rooms menu. The client already runs and the
// hop folder is made, so there is no way back to step 2. Version 1 connects
// Claude Code through the client; the other agents come later. "Open hop"
// tells the client setting up is done, which it keeps, then goes home, where
// "hop in six lines" shows this once (ui/SixLines.tsx).
import { useState, type ReactNode } from "react";
import { Navigate, useNavigate } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { api } from "../api";
import type { LocalStatus } from "../api/types";
import { errorText } from "../api/http";
import { AuthLayout, StepCard } from "../components/AuthLayout";
import { hasDoor, useMode } from "../lib/mode";
import { useChange, useLocal } from "../lib/queries";
import { folderName } from "../lib/server";
import { LoginRow } from "../ui/LoginRow";
import { Icon } from "../ui/marks";
import { Empty, MainButton } from "../ui/parts";

export function Welcome() {
  const mode = useMode();
  const localQ = useLocal(hasDoor(mode));
  const local = localQ.data;
  const [ready, setReady] = useState(false);
  if (!hasDoor(mode)) return <Navigate to="/" replace />;
  if (localQ.error) return <AuthLayout><Empty>{errorText(localQ.error)}</Empty></AuthLayout>;
  if (!local) return null;
  return ready ? <ReadyStep local={local} /> : <AgentStep local={local} onNext={() => setReady(true)} />;
}

function Agent({ icon, name, about, children }: { icon: ReactNode; name: string; about: string; children?: ReactNode }) {
  return (
    <div className="agent">
      <span aria-hidden="true" className="agent-icon">{icon}</span>
      <div className="agent-text">
        <strong>{name}</strong>
        <span>{about}</span>
      </div>
      {children}
    </div>
  );
}

/** step 3: connect your agent. Undo disconnects it again. Each swaps its
    button for the next one, which takes the focus. */
export function AgentStep({ local, onNext }: { local: LocalStatus; onNext: () => void }) {
  const qc = useQueryClient();
  const answered = (s: LocalStatus) => qc.setQueryData(["local"], s);
  const connect = useChange((id: string) => api.connectAgent(id), answered);
  const undo = useChange((id: string) => api.disconnectAgent(id), answered);
  const cc = local.agents.find((a) => a.id === "claude-code");
  const busy = connect.isPending || undo.isPending;
  return (
    <StepCard step={3} title="Connect your agent." line="It sends your requests, and answers the ones you allow.">
      <div className="agents">
        <Agent icon={Icon.terminal()} name="Claude Code" about={cc?.found || cc?.connected ? "found on this Mac" : "not found on this Mac"}>
          {cc?.connected ? (
            <>
              <span role="status" className="connected"><span aria-hidden="true" className="dot" />Connected</span>
              <button type="button" className="btn-quiet" disabled={busy} onClick={() => undo.mutate("claude-code")}>Undo</button>
            </>
          ) : (
            cc?.found && <MainButton className="small-btn" autoFocus={!undo.isIdle} disabled={busy} onClick={() => connect.mutate("claude-code")}>Connect</MainButton>
          )}
        </Agent>
        <Agent icon={Icon.loop()} name="Hermes" about="coming later" />
        <Agent icon={Icon.terminal()} name="Codex" about="coming later" />
        <Agent icon={Icon.loop()} name="OpenClaw" about="coming later" />
      </div>
      <div className="step-acts">
        {cc?.connected ? <MainButton autoFocus onClick={onNext}>Continue</MainButton> : <button type="button" className="btn-quiet big" onClick={onNext}>Not now</button>}
      </div>
    </StepCard>
  );
}

const Tick = ({ label, value, hint }: { label: string; value: string; hint?: string }) => (
  <li>
    {hint ? <span className="no-tick" /> : Icon.check()}
    <span className="tick-label">{label}{hint && <span>{hint}</span>}</span>
    <span className="tick-value">{value}</span>
  </li>
);

/** step 4: what is set, and Open Hop when you log in */
export function ReadyStep({ local }: { local: LocalStatus }) {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const done = useChange((_: void) => api.welcomeDone(), (s) => {
    qc.setQueryData(["local"], s);
    navigate("/", { state: { six: true } });
  });
  const agent = local.agents.find((a) => a.id === "claude-code" && a.connected);
  return (
    <StepCard step={4} title="You’re set." line="hop stays in your menu bar, also when you close the window.">
      <div>
        <ul className="ticks">
          <Tick label="Signed in" value={local.username} />
          <Tick label="Your hop folder" value={folderName(local.hop_folder)} />
          {agent ? <Tick label="Your agent" value={agent.name} /> : <Tick label="Your agent" value="Not connected" hint="connect it later on your device’s page" />}
        </ul>
        <LoginRow className="sep" />
      </div>
      <div className="step-acts">
        <MainButton autoFocus disabled={done.isPending} onClick={() => done.mutate()}>Open hop</MainButton>
      </div>
    </StepCard>
  );
}
