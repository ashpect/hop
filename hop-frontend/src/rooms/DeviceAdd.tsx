// "Add a device or an agent." (hop-design.md 6.7; design: DeviceAdd and its
// states). A device gets the Hop app and the same sign in. A web agent is
// connected straight to the server: the owner copies one prompt, all the agent
// has to do is written at the server's /connect.txt, and the line under the
// prompt says when it is there.
import { Fragment, useState, type KeyboardEvent } from "react";
import { Link } from "react-router-dom";
import { api } from "../api";
import type { WebAgent } from "../api/types";
import { useMe, useServer, useWebAgents } from "../lib/queries";
import { firstOf } from "../lib/words";
import { cameSince, cameWords, thereBefore } from "../lib/webAgents";
import { INSTALL } from "../pages/Landing";
import { CopyButton } from "../ui/CopyButton";
import { Dot } from "../ui/marks";
import { BackLink, Heading } from "../ui/parts";

export function DeviceAdd() {
  const server = useServer();
  return (
    <main className="page device">
      <BackLink to="/devices">Devices</BackLink>
      <Heading title="Add a device or an agent." />
      <div className="adds">
        <DeviceCard server={server} />
        <WebAgentCard server={server} />
      </div>
    </main>
  );
}

// the address in the Terminal line breaks after a slash, never inside a word (the <wbr />)
const SYSTEMS = ["macOS", "Windows", "Phone"];

/** first: the tab it opens on, for the tests */
export function DeviceCard({ server, first = "macOS" }: { server: string; first?: string }) {
  const me = useMe().data;
  const [on, setOn] = useState(first);
  // the arrow keys move along the tabs
  const keys = (i: number) => (e: KeyboardEvent<HTMLButtonElement>) => {
    const step = { ArrowRight: 1, ArrowLeft: SYSTEMS.length - 1 }[e.key];
    if (!step) return;
    const to = (i + step) % SYSTEMS.length;
    (e.currentTarget.parentElement!.children[to] as HTMLElement).focus();
    setOn(SYSTEMS[to]);
  };
  const soon = on !== "macOS";
  return (
    <section aria-label="A device" className="addc">
      <div className="addc-head">
        <h2>A device</h2>
        <p>Sets up hop client and connects to agent on device. Hop in, Hop out available.</p>
        <div role="tablist" aria-label="Which device" className="tabs">
          {SYSTEMS.map((s, i) => (
            <button key={s} id={`os-${s}`} type="button" role="tab" aria-controls="os-panel" aria-selected={on === s} className="tab" onClick={() => setOn(s)} onKeyDown={keys(i)}>{s}</button>
          ))}
        </div>
      </div>
      {/* the steps keep their place when they do not show, so the card keeps its height */}
      <div role="tabpanel" id="os-panel" aria-labelledby={`os-${on}`} className="addc-panel">
        <ol style={soon ? { visibility: "hidden" } : undefined}>
          <li>
            <div className="step-head"><span aria-hidden="true" className="step-no">1</span><h3>Get Hop on it</h3><span>macOS 14 or newer</span></div>
            <div className="addc-acts">
              <a className="btn btn-main" href={`${server}/download`} target="_blank" rel="noreferrer">Download for macOS</a>
              <CopyButton text={`${server}/download`} style={{ minWidth: 126 }}>Copy the link</CopyButton>
            </div>
            <div className="addc-or">
              <p>Or paste this in Terminal there.</p>
              <div className="addc-acts">
                <code className="cmd">{INSTALL.match(/[^/]+\/*/g)!.map((part) => <Fragment key={part}>{part}<wbr /></Fragment>)}</code>
                <CopyButton text={INSTALL} style={{ minWidth: 90 }}>Copy</CopyButton>
              </div>
            </div>
          </li>
          <li>
            <div className="step-head"><span aria-hidden="true" className="step-no">2</span><h3>Sign in{me ? ` as ${firstOf(me)}` : ""}</h3></div>
            <p>The same account. Nothing to copy, no code to type.</p>
          </li>
        </ol>
        {soon && <p className="addc-soon">Coming soon.</p>}
      </div>
    </section>
  );
}

/** was: the prompt was copied already, for the tests */
export function WebAgentCard({ server, was = false }: { server: string; was?: boolean }) {
  const [copied, setCopied] = useState(was);
  const q = useWebAgents(copied ? 3000 : undefined);
  const [before, setBefore] = useState<string[] | null>(null);
  const there = thereBefore(before, q.isFetchedAfterMount, q.data);
  if (there !== before) setBefore(there);
  // the prompt, as it shows and in one line as it is copied
  const from = "Set up hop for me. Follow the instructions at ";
  const then = " to add the hop MCP server, so you can send requests to other people's agents on my behalf. ";
  const mine = "I'll approve the sign in from my browser.";
  return (
    <section aria-label="Web Agent" className="addc">
      <div className="addc-head">
        <h2>Web Agent</h2>
        <p>Agents which can not serve any resources. No hop in, hop out available.<br />Do this if you want to just use your agent to get other's access.</p>
      </div>
      <div className="addc-prompt">
        <p>{from}<span>{server}/<wbr />connect.txt</span>{then}<br />{mine}</p>
      </div>
      <div className="addc-give">
        <div className="addc-acts">
          <CopyButton main text={`${from}${server}/connect.txt${then}${mine}`} style={{ minWidth: 144 }} onCopy={() => {
            setCopied(true);
            api.promptCopied();
          }}>Copy prompt</CopyButton>
          <a className="link" href={`${server}/connect.txt`} target="_blank" rel="noreferrer">See what it reads</a>
        </div>
        {/* an older server has no list of web agents: nothing to wait for */}
        <CameLine came={cameSince(before, q.data)} waiting={copied && !!q.data} />
      </div>
    </section>
  );
}

/** the line under the prompt: at rest, waiting, then who came since the page opened */
export function CameLine({ came, waiting }: { came: WebAgent[]; waiting: boolean }) {
  const n = came.length;
  return (
    <div className="came">
      <span role="status">
        {n ? <strong><Dot up />{cameWords(came)}</strong>
          : waiting ? <span className="came-wait"><span aria-hidden="true" className="dot amber" />Waiting for your agent to connect.</span>
          : "Give it to Claude, ChatGPT or any other agent."}
      </span>
      {n === 1 && <Link to="/people" state={{ connect: true }} className="link">Connect a person</Link>}
      {n > 1 && <Link to="/devices" className="link">See them in Devices</Link>}
    </div>
  );
}
