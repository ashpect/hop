// Devices (hop-design.md 6.7, 03-client-execution.md "Devices",
// 05-onboarding.md "Adding another device"): where resources live and whether
// each place can be reached. The list; a device's page with its agents, what
// lives there, the "Answer requests" switch, Rename and Remove; and "Add a
// device" in two steps: install the Hop app there, sign in (decision 40). No device
// waits to join: signing in sets it up. "Server" says which server the app is
// on, and through the client the device the app runs on can change it.
import { useEffect, useState, type FormEvent } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useParams } from "react-router-dom";
import { api } from "../api";
import type { Device, Resource, ServerChange } from "../api/types";
import { toast } from "../components/Toast";
import { hasDoor, useMode } from "../lib/mode";
import { isOn } from "../lib/resources";
import { caution } from "../lib/server";
import { useChange, useDevices, useLocal, useMe, useResources, useServerChange } from "../lib/queries";
import { ago } from "../lib/time";
import { useNow } from "../lib/useTick";
import { deviceState, firstOf, reachable, upperFirst } from "../lib/words";
import { AgentMark, DeviceIcon, Dot, Icon } from "../ui/marks";
import { BackLink, Empty, Failed, Heading, LinkButton, MainButton, SecondButton, StopButton, Switch } from "../ui/parts";

/** "online" in green, or "last seen 8h ago · requests halted" by a hollow ring */
const State = ({ d, now }: { d: Device; now: number }) => (
  <span className={"dstate" + (reachable(d) ? " up" : "")}>
    <Dot up={reachable(d)} />
    {deviceState(d, now)}
  </span>
);

export function Devices() {
  const now = useNow();
  const devQ = useDevices();
  if (devQ.error) return <Failed error={devQ.error} />;
  if (!devQ.data) return null;
  const ds = devQ.data.devices;
  return (
    <main className="page devices">
      <Heading title="Your devices.">{ds.length ? "Click a device to open it." : "No device has joined yet."}</Heading>
      {ds.length > 0 && (
        <section aria-label="Your devices" className="dlist">
          <div aria-hidden="true" className="dlist-cols">
            <span className="dc1">Device</span>
            <span className="dc2">Agents</span>
            <span className="dc3">Resources</span>
            <span className="dc3">Last request</span>
            <span style={{ flex: "none", width: 16 }} />
          </div>
          {ds.map((d) => {
            const agents = d.agents.filter((a) => a.state === "connected").map((a) => a.name);
            return (
              <Link key={d.id} to={`/devices/${d.id}`} className="drow">
                <span aria-hidden="true" className="dtile"><DeviceIcon name={d.name} /></span>
                <span className="dc1">
                  <span className="dname">{d.name}</span>
                  <State d={d} now={now} />
                </span>
                <span className="dc2">{agents.length ? agents.join(", ") : <span className="faint">None</span>}</span>
                <span className="dc3">{d.resources ? <><strong>{d.resources}</strong> <span className="small-meta">· {d.resources_on} on</span></> : <span className="faint">None</span>}</span>
                <span className="dc3">{d.last_request_at ? ago(d.last_request_at, now) : <span className="faint">None yet</span>}</span>
                {Icon.right()}
              </Link>
            );
          })}
        </section>
      )}
      <Link to="/devices/add" className="dadd">
        <span aria-hidden="true" className="dtile white">{Icon.plus()}</span>
        <span><strong>Add a device</strong><span>Install hop and sign in.</span></span>
      </Link>
    </main>
  );
}

/** what lives on a device: the ones that are on first, four, then Show all */
function LivesHere({ list }: { list: Resource[] }) {
  const [all, setAll] = useState(false);
  const on = list.filter(isOn);
  const off = list.filter((r) => !isOn(r));
  const shown = all ? [...on, ...off] : on.slice(0, 4);
  const hidden = list.length - Math.min(on.length, 4);
  const are = (n: number) => (n === 1 ? "is" : "are");
  const rest = all
    ? `${on.length} on, ${off.length} off`
    : [on.length > 4 ? `${on.length - 4} more ${are(on.length - 4)} on` : "", off.length ? `${off.length} ${are(off.length)} off` : ""].filter(Boolean).join(", ");
  if (!list.length) return <Empty>Nothing lives here. It can still allow and deny.</Empty>;
  return (
    <div className="dlines">
      {shown.map((r) => (
        <Link key={r.id} to={`/resources/${r.id}`} className={"dline" + (isOn(r) ? "" : " off")}>
          <span aria-hidden="true" className="tile-sm">{r.name.charAt(0).toUpperCase()}</span>
          <span className="dline-name">{r.name}</span>
          <span className="dline-meta">{isOn(r) ? r.actions.filter((a) => a.on).map((a) => upperFirst(a.name)).join(", ") : "off"}</span>
          {Icon.right()}
        </Link>
      ))}
      {hidden > 0 && (
        <div className="dline-foot">
          <span>{rest}</span>
          <LinkButton aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : "Show all"}</LinkButton>
        </div>
      )}
    </div>
  );
}

/** Server, through the client on the device the app runs on: the server this
    device is on, and Change server. The door starts the sign in of hop init at
    the other server and opens its page; the app waits for the owner's yes there. */
function ServerPart({ server, change }: { server: string; change?: ServerChange }) {
  const qc = useQueryClient();
  const [typed, setTyped] = useState<string | null>(null);
  const [left, setLeft] = useState("");
  const answered = (c: ServerChange) => {
    qc.setQueryData(["server-change"], c);
    setTyped(null);
  };
  const start = useChange((address: string) => api.changeServer(address), answered);
  const stop = useChange((_: void) => api.stopServerChange(), answered);
  const c: ServerChange = change ?? { state: "none" };
  // After the change, on this device's page at the new server: said once, then forgotten.
  const moved = c.state === "done" && c.server === server ? c.old_server ?? "" : "";
  const forget = stop.mutate;
  useEffect(() => {
    if (!moved) return;
    setLeft(moved);
    forget();
  }, [moved, forget]);
  const note = left || moved;
  const address = typed ?? (c.state === "failed" ? c.server ?? "" : null);
  const send = (e: FormEvent) => {
    e.preventDefault();
    if (address?.trim()) start.mutate(address.trim());
  };

  return (
    <section aria-label="Server" className="dbox">
      <h2 className="label">Server</h2>
      <p className="dserver">This device is on <strong>{server}</strong>.</p>
      {note && <p className="note">This device is still listed on {note}. Remove it there if you no longer use that server.</p>}
      {c.state === "waiting" ? (
        <>
          <p className="dserver">Waiting for you to approve this device on <strong>{c.server}</strong>.</p>
          <div className="dacts">
            {c.verify_url && <a className="link small" href={c.verify_url} target="_blank" rel="noreferrer">Open the sign in page</a>}
            <LinkButton className="small" disabled={stop.isPending} onClick={() => stop.mutate()}>Stop waiting</LinkButton>
          </div>
        </>
      ) : address !== null ? (
        <>
          {c.state === "failed" && <div className="say-amber" role="status">{c.message}</div>}
          <form className="rename" onSubmit={send}>
            <input className="input" aria-label="Address of the other server" placeholder="http://192.168.1.20:3931" autoFocus={typed !== null}
              autoComplete="off" spellCheck={false} value={address} onChange={(e) => setTyped(e.target.value)} />
            <MainButton type="submit" disabled={start.isPending || !address.trim()}>{start.isPending ? "…" : "Sign in there"}</MainButton>
            <LinkButton className="small" onClick={() => (c.state === "failed" ? stop.mutate() : setTyped(null))}>Keep this server</LinkButton>
          </form>
          {caution(address) && <p className="note">{caution(address)}</p>}
        </>
      ) : (
        <div className="dacts">
          <SecondButton className="small-btn" onClick={() => setTyped("")}>Change server</SecondButton>
        </div>
      )}
    </section>
  );
}

export function DevicePage() {
  const { id = "" } = useParams();
  const now = useNow();
  const mode = useMode();
  const navigate = useNavigate();
  const devQ = useDevices();
  const resources = useResources().data?.resources ?? [];
  const local = useLocal(hasDoor(mode)).data;
  const change = useServerChange(hasDoor(mode)).data;
  // The change went through after this page was loaded: load the app again,
  // on this device's page at the new server.
  useEffect(() => {
    if (change?.state === "done" && mode.kind === "client" && change.server !== mode.status.server)
      window.location.assign(`/devices/${change.device_id}`);
  }, [change, mode]);
  const [naming, setNaming] = useState<string | null>(null);
  const [confirm, setConfirm] = useState(false);
  const flip = useChange((on: boolean) => api.switchDevice(id, on));
  const rename = useChange((name: string) => api.renameDevice(id, name), () => setNaming(null));
  const remove = useChange((_name: string) => api.removeDevice(id), (_r, name) => {
    toast(`${name} was removed. Nothing on it was deleted.`, "ok");
    navigate("/devices");
  });
  const connect = useChange((agent: string) => api.connectAgent(agent));
  const disconnect = useChange((agent: string) => api.disconnectAgent(agent));
  if (devQ.error) return <Failed error={devQ.error} />;
  if (!devQ.data) return null;
  const d = devQ.data.devices.find((x) => x.id === id);
  if (!d)
    return (
      <main className="page">
        <BackLink to="/devices">Devices</BackLink>
        <Empty>This device is not here any more.</Empty>
      </main>
    );

  // The agents of the device the app runs on can be connected here, through the client.
  const here = !!local && local.device.id === d.id;
  const agents = d.agents.map((a) => ({ name: a.name, connected: a.state === "connected", id: "", found: true }));
  for (const a of here ? local!.agents : []) {
    const row = agents.find((x) => x.name === a.name);
    if (row) Object.assign(row, { id: a.id, connected: a.connected, found: a.found });
    else agents.push({ name: a.name, connected: a.connected, id: a.id, found: a.found });
  }
  const busy = connect.isPending || disconnect.isPending;
  const save = (e: FormEvent) => {
    e.preventDefault();
    if (naming?.trim()) rename.mutate(naming.trim());
  };

  return (
    <main className="page device">
      <BackLink to="/devices">Devices</BackLink>
      <div className="detail-head">
        <span aria-hidden="true" className="dtile big"><DeviceIcon name={d.name} size={28} /></span>
        <div className="detail-title">
          <h1 className="h1 room-h">{d.name}</h1>
          <State d={d} now={now} />
        </div>
      </div>

      <div className="dcols">
        <div className="dcol-main">
          <section aria-label="Agents on this device" className="dbox">
            <h2 className="label">Agents on this device</h2>
            {agents.length ? (
              <div className="dlines">
                {agents.map((a) => (
                  <div key={a.name} className="dagent">
                    <AgentMark name={a.name} size={36} />
                    <span className="dagent-text">
                      <strong>{a.name}</strong>
                      <span><span className={a.connected ? "on" : ""}>{a.connected ? "connected" : "not connected"}</span>{a.id && !a.connected && !a.found ? " · not found on this Mac" : ""}</span>
                    </span>
                    {a.id && (a.connected || a.found) && (
                      <SecondButton className="small-btn" disabled={busy} onClick={() => (a.connected ? disconnect : connect).mutate(a.id)}>
                        {a.connected ? "Disconnect" : "Connect"}
                      </SecondButton>
                    )}
                  </div>
                ))}
              </div>
            ) : (
              <Empty>No agent is connected here.</Empty>
            )}
            {!here && agents.length > 0 && <p className="note">Connect or disconnect them on {d.name} itself.</p>}
          </section>

          <section aria-label="Lives here" className="dbox">
            <h2 className="label">Lives here · {resources.filter((r) => r.device.id === d.id).length}</h2>
            <LivesHere list={resources.filter((r) => r.device.id === d.id)} />
          </section>
        </div>

        <div className="dcol-side">
          <section aria-label="Requests" className="dbox">
            <h2 className="label">Requests</h2>
            <div className="dswitch">
              <Switch on={d.answer_requests} label="Answer requests" disabled={flip.isPending} onFlip={() => flip.mutate(!d.answer_requests)} />
              <span>
                <strong>Answer requests</strong>
                <span>{d.answer_requests ? "On. Requests for this device run." : "Off. Everything on this device is halted."}</span>
              </span>
            </div>
          </section>

          <section aria-label="This device" className="dbox">
            <h2 className="label">This device</h2>
            {naming !== null ? (
              <form className="rename" onSubmit={save}>
                <input className="input" aria-label="Name of this device" autoFocus maxLength={60} value={naming} onFocus={(e) => e.target.select()} onChange={(e) => setNaming(e.target.value)} />
                <MainButton type="submit" disabled={rename.isPending || !naming.trim()}>Save</MainButton>
                <LinkButton className="small" onClick={() => setNaming(null)}>Keep the name</LinkButton>
              </form>
            ) : confirm ? (
              <div className="confirm">
                <span>
                  Remove {d.name}?{here ? " This is the device you are on: hop stops working here until you sign in on it again." : ""}
                </span>
                <StopButton disabled={remove.isPending} onClick={() => remove.mutate(d.name)}>Remove</StopButton>
                <SecondButton className="small-btn" onClick={() => setConfirm(false)}>Keep it</SecondButton>
              </div>
            ) : (
              <div className="dacts">
                <SecondButton className="small-btn" onClick={() => setNaming(d.name)}>Rename</SecondButton>
                <StopButton small onClick={() => setConfirm(true)}>Remove this device</StopButton>
              </div>
            )}
            <p className="note">Removing takes its resources off your list, and the ones its agents serve. Nothing on the device is deleted.</p>
            <p className="note mono">{d.ident}</p>
          </section>

          {here && <ServerPart server={local!.server} change={change} />}
          {mode.kind === "standalone" && (
            <section aria-label="Server" className="dbox">
              <h2 className="label">Server</h2>
              <p className="dserver">You are on <strong>{window.location.origin}</strong>.</p>
            </section>
          )}
        </div>
      </div>
    </main>
  );
}

export function DeviceAdd() {
  const mode = useMode();
  const me = useMe().data;
  const local = useLocal(hasDoor(mode)).data;
  // the address the other computer signs in against: the client's server, as
  // it is now (Change server moves it); on its own, the server the dev server
  // passes /api to, or this page's origin
  const server = local?.server ?? (mode.kind === "client" ? mode.status.server : import.meta.env.VITE_API_BASE || window.location.origin);
  const cmd = `hop init --server ${server}`;
  const copy = () =>
    navigator.clipboard?.writeText(cmd).then(() => toast("Copied.", "ok"), () => toast("Copy it by hand: " + cmd, "warn")) ??
    toast("Copy it by hand: " + cmd, "warn");
  return (
    <main className="page device">
      <BackLink to="/devices">Devices</BackLink>
      <Heading title="Add a device.">Install hop there and sign in. That sets it up.</Heading>
      <ol className="steps">
        <li>
          <div className="step-head"><span aria-hidden="true" className="step-no">1</span><span>Install the Hop app there</span></div>
          <p>On the other Mac. Then open it.</p>
          <p className="note">No app there? In a terminal:</p>
          <code className="cmd">{cmd}</code>
          <div><SecondButton className="small-btn" onClick={copy}>Copy</SecondButton></div>
        </li>
        <li>
          <div className="step-head"><span aria-hidden="true" className="step-no">2</span><span>Sign in{me ? ` as ${firstOf(me)}` : ""}</span></div>
          <p>The same account. Nothing to copy, no code to type.</p>
        </li>
      </ol>
    </main>
  );
}
