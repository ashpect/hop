// Settings (design: Settings, SettingsFolder). With a door: the hop folder,
// Open, and in the Hop app's window Change (the system's folder picker, then
// a question in place, then the door moves it); and This Mac, Open Hop when
// you log in and the way to this device's page. Always: the account with Sign
// out, how many requests one person can have waiting, and running, at once, and
// the server, which through the client can change (Change server).
// The version line only in the Hop app.
import { useEffect, useState, type FormEvent } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { api } from "../api";
import type { FolderPick, LocalStatus, Me, ServerChange } from "../api/types";
import { toast } from "../components/Toast";
import { askShell, hasDoor, hasShell, useMode } from "../lib/mode";
import { useChange, useLocal, useLoginItem, useMe, useResources, useServerChange, useSignOut } from "../lib/queries";
import { isLinked, isOn } from "../lib/resources";
import { caution, folderName, homeWords } from "../lib/server";
import { LoginRow } from "../ui/LoginRow";
import { Icon } from "../ui/marks";
import { SignOutAsk } from "../ui/Menu";
import { Failed, FolderLine, Heading, LinkButton, MainButton, SecondButton } from "../ui/parts";

/** the hop folder; n is how many files and folders of this device are in it */
function FolderPart({ local, n, on }: { local: LocalStatus; n: number | null; on: number }) {
  const qc = useQueryClient();
  // undefined until a place is chosen; null once the question is put away, so Change takes the focus back
  const [to, setTo] = useState<string | null>();
  const open = useChange((_: void) => api.openFolder());
  const pick = useChange((_: void) => askShell<FolderPick>({ ask: "folder" })!, (r) => setTo(r.path));
  const move = useChange((dest: string) => api.moveFolder(dest), (s) => {
    qc.setQueryData(["local"], s);
    setTo(null);
  });
  const name = folderName(local.hop_folder);
  const from = homeWords(local.hop_folder.slice(0, -name.length - 1));
  const along = n === null ? "What is in it moves along." : n === 0 ? "It is empty." : n === 1 ? "The one thing in it moves along." : `The ${n} things in it move along.`;
  return (
    <section aria-label="Hop folder" className="dbox">
      <h2 className="label">Hop folder</h2>
      <FolderLine path={local.hop_folder}>
        <div className="folder-acts">
          <SecondButton className="small-btn" disabled={open.isPending} onClick={() => open.mutate()}>Open</SecondButton>
          {!to && hasShell() && <SecondButton className="small-btn" autoFocus={to === null} disabled={pick.isPending} onClick={() => pick.mutate()}>Change</SecondButton>}
        </div>
      </FolderLine>
      {!to ? (
        n !== null && <p className="meta-line">{n ? `${n} ${n === 1 ? "thing" : "things"} in it, ${on} on` : "Nothing in it yet"}</p>
      ) : (
        <div className="ask-box" role="group" aria-label={`Move ${name} to ${homeWords(to)}?`}>
          <div>
            <p className="ask-q">Move <strong>{name}</strong> to <strong>{homeWords(to)}</strong>?</p>
            <p>{along} Who can reach what stays the same.</p>
          </div>
          <div className="step-acts">
            <MainButton disabled={move.isPending} onClick={() => move.mutate(to)}>Move it</MainButton>
            <LinkButton autoFocus onClick={() => setTo(null)}>{from === "~/Desktop" ? "Keep it on the Desktop" : "Keep it where it is"}</LinkButton>
          </div>
        </div>
      )}
    </section>
  );
}

/** name, username, email, and Sign out, asked about first in the Hop app */
function AccountPart({ me }: { me: Me }) {
  const out = useSignOut();
  // null until asked; false after Stay, so Sign out takes the focus back
  const [asking, setAsking] = useState<boolean | null>(null);
  return (
    <section aria-label="Account" className="dbox">
      <h2 className="label">Account</h2>
      <div>
        <dl className="set-dl">
          {me.name && <div><dt>Name</dt><dd>{me.name}</dd></div>}
          <div><dt>Username</dt><dd>{me.username}</dd></div>
          {me.email && <div><dt>Email</dt><dd>{me.email}</dd></div>}
        </dl>
        {out && (asking ? (
          <SignOutAsk out={out} onStay={() => setAsking(false)} className="set-out" />
        ) : (
          <div><SecondButton className="small-btn" autoFocus={asking === false} onClick={() => (out.ask ? setAsking(true) : out.go())}>Sign out</SecondButton></div>
        ))}
      </div>
    </section>
  );
}

/** how many requests of one person may wait or run at once */
function OpenPart({ max }: { max: number }) {
  const qc = useQueryClient();
  const [typed, setTyped] = useState<string | null>(null);
  const save = useChange((n: number) => api.setMaxOpen(n), (me) => {
    qc.setQueryData(["me"], me);
    setTyped(null);
    toast("Saved.", "ok");
  });
  const send = (e: FormEvent) => {
    e.preventDefault();
    if (typed) save.mutate(Number(typed));
  };
  return (
    <section aria-label="Requests at once" className="dbox">
      <h2 className="label">Requests at once</h2>
      <p id="set-open" className="meta-line">How many requests one person can have waiting for you at once, and how many running.</p>
      <form className="rename" onSubmit={send}>
        <input className="input" type="number" min={1} max={300} required aria-label="Requests at once" aria-describedby="set-open"
          value={typed ?? max} onChange={(e) => setTyped(e.target.value)} />
        <MainButton type="submit" disabled={save.isPending || typed === null}>Save</MainButton>
      </form>
    </section>
  );
}

/** Server, through the client: the server this device is on, and Change
    server. The door starts the sign in of hop init at the other server and
    opens its page; the app waits for the owner's yes there. */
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
  // After the change, at the new server: said once, then forgotten.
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
      <div className="set-row">
        <strong className="set-server">{server.replace(/^https:\/\//, "")}</strong>
        {c.state !== "waiting" && address === null && <SecondButton className="small-btn" onClick={() => setTyped("")}>Change server</SecondButton>}
      </div>
      {note && <p className="note">This device is still listed on {note}. Remove it there if you no longer use that server.</p>}
      {c.state === "waiting" ? (
        <>
          <p className="dserver">Waiting for you to approve this device on <strong>{c.server}</strong>.</p>
          <div className="dacts">
            {c.verify_url && <a className="link small" href={c.verify_url} target="_blank" rel="noreferrer">Open the sign in page</a>}
            <LinkButton className="small" disabled={stop.isPending} onClick={() => stop.mutate()}>Stop waiting</LinkButton>
          </div>
        </>
      ) : (
        address !== null && (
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
        )
      )}
    </section>
  );
}

export function Settings() {
  const mode = useMode();
  const me = useMe().data;
  const door = hasDoor(mode);
  const localQ = useLocal(door);
  const local = localQ.data;
  const change = useServerChange(door).data;
  const version = useLoginItem().data?.version;
  const resources = useResources().data?.resources;
  // The change went through after this page was loaded: load the app again, at the new server.
  useEffect(() => {
    if (change?.state === "done" && mode.kind === "client" && change.server !== mode.status.server) window.location.assign("/settings");
  }, [change, mode]);
  if (localQ.error) return <Failed error={localQ.error} />;
  if (!me || (door && !local)) return null;
  const here = resources?.filter((r) => r.device.id === local?.device.id && r.kind !== "custom" && !isLinked(r)); // a linked folder is not in it

  return (
    <main className="page">
      <Heading title="Settings." size="room-h" />
      <div className="dcols set-cols">
        {local && (
          <div className="dcol-main">
            <FolderPart local={local} n={here ? here.length : null} on={here?.filter(isOn).length ?? 0} />
            <section aria-label="This Mac" className="dbox">
              <h2 className="label">This Mac</h2>
              <LoginRow settings />
              <Link to={`/devices/${local.device.id}`} className="set-link">
                <strong>{local.device.name}</strong>
                <span>its name, agents and requests</span>
                {Icon.right()}
              </Link>
            </section>
          </div>
        )}
        <div className="dcol-side">
          <AccountPart me={me} />
          {me.max_open && <OpenPart max={me.max_open} />}
          {local ? (
            <ServerPart server={local.server} change={change} />
          ) : (
            <section aria-label="Server" className="dbox">
              <h2 className="label">Server</h2>
              <p className="dserver">You are on <strong>{window.location.origin}</strong>.</p>
            </section>
          )}
          {version && <p className="set-version">hop {version}</p>}
        </div>
      </div>
    </main>
  );
}
