// The first run (hop-design.md 6.8, 05-onboarding.md step 4): connect your
// agent with one click. Version 1 connects Claude Code through the client;
// the other agents show as coming later. In the words of 05 open point 2:
// "connections" and "requests", not "friends" and "asks".
import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import { api } from "../api";
import { useChange, useConnections, useLocal, useMe, useResources } from "../lib/queries";
import { hasDoor, useMode } from "../lib/mode";
import { isOn } from "../lib/resources";
import { greeting } from "../lib/time";
import { useNow } from "../lib/useTick";
import { firstOf } from "../lib/words";
import { Icon } from "../ui/marks";
import { MainButton } from "../ui/parts";

function AgentRow({ icon, name, about, later, children }: { icon: ReactNode; name: string; about: string; later?: boolean; children?: ReactNode }) {
  return (
    <div className={"agent" + (later ? " later" : "")}>
      <span aria-hidden="true" className="agent-icon">{icon}</span>
      <div className="agent-text">
        <strong>{name}</strong>
        <span>{about}</span>
      </div>
      {children}
    </div>
  );
}

export function FirstRun() {
  const now = useNow();
  const mode = useMode();
  const me = useMe().data;
  const local = useLocal(hasDoor(mode)).data;
  const people = useConnections().data?.connections;
  const resources = useResources().data?.resources;
  const connect = useChange((id: string) => api.connectAgent(id));
  const disconnect = useChange((id: string) => api.disconnectAgent(id));
  if (!me) return null;

  const cc = local?.agents.find((a) => a.id === "claude-code");
  const nobody = !!people && !people.some((c) => c.state === "connected");
  const nothingOn = !!resources && !resources.some(isOn);
  const where = !hasDoor(mode) ? "install the Hop app on this Mac to connect it" : cc?.found ? "found on this Mac" : "not found on this Mac";
  const busy = connect.isPending || disconnect.isPending;

  return (
    <main className="page first">
      <div className="head">
        <h1 className="h1 first">{greeting(now)}, {firstOf(me)}.</h1>
        <p className="lede big">Your world is empty right now. No one can reach your stuff, and nothing can, until you say otherwise.</p>
      </div>

      <div className="first-cards">
        <section aria-label="Connect your agent" className="first-card" style={{ flex: "3 1 520px" }}>
          <div className="section" style={{ gap: 10 }}>
            <h2>Connect your agent.</h2>
            <p>One connection does both jobs: sending your requests, and answering your connections’. One click. Nothing to copy, nothing to install.</p>
          </div>
          <div className="agents">
            <AgentRow icon={Icon.terminal()} name="Claude Code" about={`Lives in your terminal · ${where}`}>
              {cc?.connected ? (
                <span style={{ display: "inline-flex", alignItems: "center", gap: 12 }}>
                  <span role="status" className="connected"><span aria-hidden="true" className="dot" />Connected</span>
                  <button type="button" className="btn-quiet" disabled={busy} onClick={() => disconnect.mutate("claude-code")}>Disconnect</button>
                </span>
              ) : (
                cc?.found && <MainButton disabled={busy} onClick={() => connect.mutate("claude-code")}>Connect</MainButton>
              )}
            </AgentRow>
            <AgentRow icon={Icon.loop()} name="Hermes" about="Runs on its own · coming later" later />
            <AgentRow icon={Icon.terminal()} name="Codex" about="Lives in your terminal · coming later" later />
            <AgentRow icon={Icon.loop()} name="OpenClaw" about="Runs on its own · coming later" later />
          </div>
          {cc?.connected ? (
            <div role="status" className="done-strip">
              <span>
                <strong>That’s it.</strong> Say <em className="say">“hop over to Ashish”</em> in your agent to ask.
                {nothingOn && " Nothing of yours is shared yet."}
              </span>
              <Link to="/resources">Choose what to share →</Link>
            </div>
          ) : (
            <p className="note" style={{ fontSize: 13.5, lineHeight: 1.55, maxWidth: 620 }}>
              Connecting shares nothing. Your agent can ask through hop, and it can answer for you only inside what you switch on later.
            </p>
          )}
        </section>

        {nobody && (
          <section aria-label="Connect a person" className="first-card" style={{ flex: "2 1 320px", gap: 12 }}>
            <h2>No one’s here yet.</h2>
            <p>hop is for your circle. Connect a person by their username. You’ll see only what they choose to offer, and they see nothing of yours until you grant it.</p>
            <Link to="/people" state={{ connect: true }} className="btn btn-main" style={{ marginTop: "auto", alignSelf: "flex-start" }}>Connect a person</Link>
          </section>
        )}
      </div>

      {nothingOn && (
        <div className="strip">
          <span>Nothing is shared yet.</span>
          <Link className="link" to="/resources" style={{ color: "var(--accent)" }}>Drop in a file or a folder when you’re ready →</Link>
        </div>
      )}
    </main>
  );
}
