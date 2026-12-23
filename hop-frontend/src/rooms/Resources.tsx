// Resources (hop-design.md 6.3, 02-resources.md): what the owner shares, and
// what could be shared, at a glance. Tabs On, Off and All, one search, "Add
// resource", and "Add a custom resource", a pop-up (design: CustomAdd) that
// /resources?add=custom opens: it says what to tell Claude Code, which sets the
// resource up. Grouped by device, the current device first; custom
// resources first, then one "Files" row per device that opens and closes,
// four files at a time. No switches in the list: a row opens the resource.
// In the Hop app "Add resource" offers two ways (linked folders contract 4):
// copy a folder into the hop folder, or link one where it is.
import { useEffect, useRef, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { api } from "../api";
import { errorText } from "../api/http";
import type { Resource } from "../api/types";
import { addFolder, useChange, useDevices, useLocal, useResources } from "../lib/queries";
import { hasDoor, hasShell, useMode } from "../lib/mode";
import { filesRow, groupByDevice, hasMore, isLinked, isOn, placeOf, shownFiles, tabCounts, type View } from "../lib/resources";
import { folderName, homeWords } from "../lib/server";
import { ago } from "../lib/time";
import { useNow } from "../lib/useTick";
import { deviceState, reachable, setUpSentence, upperFirst } from "../lib/words";
import { toast } from "../components/Toast";
import { Dot, Icon, Thing } from "../ui/marks";
import { Empty, Failed, Heading, LinkButton, MainButton, SecondButton } from "../ui/parts";

const TABS: [View, string][] = [["on", "On"], ["off", "Off"], ["all", "All"]];

const People = ({ n }: { n: number }) => (
  <span role="img" aria-label={`Shared with ${n} ${n === 1 ? "person" : "people"}`} className="people">
    {Icon.people()}{n}
  </span>
);

/** place: where a linked folder is, when this Mac's door says so */
function Row({ r, view, now, inner, place }: { r: Resource; view: View; now: number; inner?: boolean; place: string }) {
  const on = r.actions.filter((a) => a.on);
  const live = isOn(r);
  const name = (
    <div className={"c1" + (inner ? " in" : "")}>
      <Thing r={r} />
      <Link className={"row-name" + (live || view === "off" ? "" : " off")} to={`/resources/${r.id}`}>{r.name}</Link>
      {isLinked(r) && <span className="pill down tag">Linked</span>}
      {/* The column is narrow: a linked folder says the folder it sits in ("in ~/code"); the whole place is on its page. */}
      <span className="row-meta" title={place ? `Shared from ${place}` : undefined}>{place ? `in ${place.slice(0, place.lastIndexOf("/")) || "/"}` : r.about}</span>
    </div>
  );
  if (view === "off")
    return (
      <div className="row off">
        {name}
        <div className="c2">{r.actions.map((a) => upperFirst(a.name)).join(", ")}</div>
        <span className="c3" />
        <span className="c4" />
        {Icon.right()}
      </div>
    );
  return (
    <div className="row">
      {name}
      <div className="c2">
        {!live && <span style={{ color: "var(--meta)" }}>Nothing is accessible</span>}
        {on.map((a) => (
          <span key={a.name} className="act-on">
            <span aria-hidden="true" className={"dot s7" + (a.held ? "" : " can")} />
            {upperFirst(a.name)}
          </span>
        ))}
        {live && on.length < r.actions.length && <span className="small-meta">+{r.actions.length - on.length} off</span>}
      </div>
      <span className="c3">{r.shared > 0 && <People n={r.shared} />}</span>
      <span className="c4" style={r.last_accessed_at ? undefined : { color: "var(--meta)" }}>
        {r.last_accessed_at ? ago(r.last_accessed_at, now) : live ? "Not yet" : ""}
      </span>
      {Icon.right()}
    </div>
  );
}

const IDEAS: [string, string][] = [
  ["Calendar", "My calendar, so people can find a free slot"],
  ["Reminders", "My reminders, so people can see what is due today"],
  ["Cab status", "My cab app, so people can see where my ride is"],
];

/** Add a custom resource: a real dialog, and a pointer (decision D-11 of the
    custom resources build). It starts no run and sends nothing: it says the
    sentence to tell Claude Code, which sets the resource up and sends it to
    Requests. The ideas fill the field. Escape and Close close it, and focus
    goes back. What Copy did is said inside the dialog: a toast would sit under
    its backdrop, where a screen reader does not reach while it is open.
    claudeOff: this Mac's door says Claude Code is not connected. */
function CustomAdd({ onClose, claudeOff }: { onClose: () => void; claudeOff: boolean }) {
  const ref = useRef<HTMLDialogElement>(null);
  const [what, setWhat] = useState("");
  const [copied, setCopied] = useState("");
  const put = (text: string) => {
    setWhat(text);
    setCopied(""); // what was copied is no longer the sentence shown
  };
  useEffect(() => {
    const d = ref.current;
    if (d && !d.open) d.showModal();
  }, []);
  const say = setUpSentence(what, IDEAS[0][1]);
  const byHand = () => setCopied("Copy it by hand: select the sentence above.");
  const copy = () => navigator.clipboard?.writeText(say).then(() => setCopied("Copied. Paste it in Claude Code."), byHand) ?? byHand();
  return (
    <dialog ref={ref} className="pop" aria-labelledby="pop-h" onClose={onClose}>
      <div className="step-top">
        <h2 id="pop-h">Add a custom resource.</h2>
        <p className="lede">A resource can be anything, go wild.<br />Claude Code sets it up, and you approve it.</p>
      </div>
      <div className="pop-field">
        <label className="field-label" htmlFor="pop-what">What do you want to share?</label>
        <textarea id="pop-what" className="input" rows={2} placeholder={IDEAS[0][1]} value={what} onChange={(e) => put(e.target.value)} />
        <div className="chips">
          {IDEAS.map(([idea, text]) => <SecondButton key={idea} className="small-btn" onClick={() => put(text)}>{idea}</SecondButton>)}
        </div>
      </div>
      <div className="pop-field">
        <span className="field-label">Say this in Claude Code</span>
        <p className="say-quote">“{say}”</p>
        <p className="lede">When it is ready, it waits in Requests for you to approve.</p>
      </div>
      {claudeOff && <p className="say-amber">Claude Code is not connected to hop on this Mac. Connect it first, on this Mac’s page in Devices.</p>}
      <div className="step-acts">
        <MainButton onClick={copy}>Copy</MainButton>
        <button type="button" className="btn-quiet big" onClick={() => ref.current?.close()}>Close</button>
        <span role="status" className="small-meta">{copied}</span>
        <Link to="/learn/custom" className="link small end">{Icon.info(17)}How it works</Link>
      </div>
    </dialog>
  );
}

/** Add resource in the Hop app (design: linked folders, board 1): a card over
    the page, as Add a custom resource is, with the two ways as two real
    buttons, each opening the Mac's folder panel, and the door's sentence
    under them when it refuses. Escape and Close close it. hop is the hop
    folder's name. */
export function AddWays({ hop, busy, err, choose, onClose }: { hop: string; busy: boolean; err: string; choose: (how: "copy" | "link") => void; onClose: () => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const d = ref.current;
    if (d && !d.open) d.showModal();
  }, []);
  return (
    <dialog ref={ref} className="pop ways-pop" aria-labelledby="ways-h" onClose={onClose}>
      <h2 id="ways-h">Add a resource.</h2>
      <div role="group" aria-labelledby="ways-h" className="ways">
        <button type="button" className="way" disabled={busy} onClick={() => choose("copy")}>
          <span className="way-name">{Icon.copy()}Copy it into {hop}</span>
          <span className="way-line">hop clones the folder.</span>
          <span className="way-gives">Read, ask and write</span>
        </button>
        <button type="button" className="way" disabled={busy} onClick={() => choose("link")}>
          <span className="way-name">{Icon.link()}Link a folder where it is</span>
          <span className="way-line">It stays where it is.</span>
          <span className="way-gives">Read and ask. Never write</span>
        </button>
      </div>
      {err && <div className="say-red" role="alert">{err}</div>}
      <div className="step-acts">
        <button type="button" className="btn-quiet big" onClick={() => ref.current?.close()}>Close</button>
      </div>
    </dialog>
  );
}

export function Resources() {
  const now = useNow();
  const mode = useMode();
  const resources = useResources();
  const list = resources.data?.resources;
  const devices = useDevices().data?.devices ?? [];
  const local = useLocal(hasDoor(mode)).data;
  const [view, setView] = useState<View>("on");
  const [q, setQ] = useState("");
  const [more, setMore] = useState<Record<string, boolean>>({});
  const [closed, setClosed] = useState<Record<string, boolean>>({});
  const [params, setParams] = useSearchParams();
  // "Add resource" opens the hop folder and says where it is (02 open point 5).
  const add = useChange(
    async () => (hasDoor(mode) ? api.openFolder() : null),
    () => toast(`Drop a file or a folder into ${local ? homeWords(local.hop_folder) : "the hop folder on your Mac"}. It shows here with every action on.`, "ok"),
  );
  const open = useChange((_: void) => api.openFolder());
  // In the Hop app, Add resource opens the two ways instead; closed by default.
  const qc = useQueryClient();
  const shellHere = hasShell();
  const addBtn = useRef<HTMLButtonElement>(null);
  const [adding, setAdding] = useState(false);
  const [busy, setBusy] = useState(false);
  const [addErr, setAddErr] = useState("");
  const close = () => {
    setAdding(false);
    setAddErr("");
    addBtn.current?.focus();
  };
  const openWays = () => {
    setAddErr(""); // a refusal that came after the chooser was closed is not shown at the next opening
    setAdding(true);
  };
  const choose = async (how: "copy" | "link", hop: string) => {
    setBusy(true);
    setAddErr("");
    try {
      const said = await addFolder(how, hop);
      if (said) {
        close();
        toast(said, "ok");
        void qc.invalidateQueries();
      }
    } catch (e) {
      setAddErr(errorText(e)); // the door's own sentence
    }
    setBusy(false);
  };
  if (resources.error) return <Failed error={resources.error} />;
  if (!list) return null;

  const counts = tabCounts(list, q);
  const current = mode.kind === "client" ? mode.status.device.id : local?.device.id;
  const groups = groupByDevice(list, view, q, current);
  const shown = groups.filter((g) => g.custom.length + g.files.length > 0);
  const searching = !!q.trim();
  const folder = local ? folderName(local.hop_folder) : "";
  const hop = folder || "hop-shared";

  return (
    <main className="page wide">
      <Heading title="Your resources." size="room-h">
        The things you can share with your network. Others see only what a resource is and what they may do with it.
      </Heading>

      <div className="section" style={{ gap: 2 }}>
        <div className="tabs-bar">
          <div role="tablist" aria-label="Show" className="tabs">
            {TABS.map(([v, label]) => (
              <button key={v} type="button" role="tab" aria-selected={view === v} className="tab" onClick={() => setView(v)}>
                {label}<span className="tab-count">{counts[v]}</span>
              </button>
            ))}
          </div>
          <div className="tools">
            <label className="search">
              {Icon.search()}
              <input type="search" aria-label="Find a resource or a file" placeholder="Find a resource or a file" value={q} onChange={(e) => setQ(e.target.value)} />
            </label>
            <MainButton ref={addBtn} style={{ padding: "0 20px 0 16px", gap: 8 }} disabled={add.isPending}
              aria-haspopup={shellHere ? "dialog" : undefined}
              onClick={() => (shellHere ? openWays() : add.mutate(undefined))}>
              {Icon.plus()}Add resource
            </MainButton>
            <SecondButton onClick={() => setParams({ add: "custom" })}>Add a custom resource</SecondButton>
          </div>
        </div>
        {groups.length > 0 && (
          <nav aria-label="Your devices" className="jump">
            <span>Your devices:</span>
            {groups.map((g) => (
              <a key={g.id} href={`#dev-${g.id}`}>
                <Dot up={reachable(devices.find((d) => d.id === g.id))} />
                {g.name}<span>{g.custom.length + g.files.length}</span>
                {Icon.down("#756A5C", 14)}
              </a>
            ))}
          </nav>
        )}
      </div>

      {shown.map((g) => {
        const d = devices.find((x) => x.id === g.id);
        const up = reachable(d);
        const open = !closed[g.id] || searching;
        const flip = () => setClosed({ ...closed, [g.id]: open });
        const row = filesRow(g, view, q);
        const all = !!more[g.id];
        return (
          <section key={g.id} id={`dev-${g.id}`} aria-label={g.name} className="group">
            <div className="group-head">
              <h2 className="h2">{g.name}</h2>
              {d && <span className={"pill" + (up ? "" : " down")}><Dot up={up} />{deviceState(d, now)}</span>}
            </div>
            <div className={"glance" + (up ? "" : " dashed")}>
              <div className="glance-cols">
                <span style={{ flex: "1 1 300px" }}>Resource</span>
                <span style={{ flex: "2 1 360px" }}>{view === "off" ? "Actions available" : "Actions enabled"}</span>
                <span style={{ flex: "0 0 72px" }}>{view === "off" ? "" : "Shared"}</span>
                <span style={{ flex: "0 0 110px" }}>{view === "off" ? "" : "Last accessed"}</span>
                <span style={{ flex: "0 0 20px" }} />
              </div>
              {g.custom.map((r) => <Row key={r.id} r={r} view={view} now={now} place="" />)}
              {g.files.length > 0 && (
                <>
                  <div className={"row" + (open ? " open-band" : "")}>
                    <div className="c1">
                      <span aria-hidden="true" className="thing" style={open ? { background: "var(--card)" } : undefined}>{Icon.files()}</span>
                      <button type="button" className="row-name" aria-expanded={open} onClick={flip}>Files</button>
                      <span className="row-meta" style={{ color: "var(--body)" }}>{row.items}</span>
                    </div>
                    <div className="c2">
                      {row.text && <span>{row.text}</span>}
                      {!open && view !== "off" && row.peek && <span style={{ color: "var(--meta)" }}>{row.peek}</span>}
                    </div>
                    <span className="c3">{row.people > 0 && <People n={row.people} />}</span>
                    <span className="c4">{row.lastUsed ? ago(row.lastUsed, now) : ""}</span>
                    <button type="button" className="fold" aria-label={`${open ? "Close" : "Open"} Files on ${g.name}`} onClick={flip}>
                      {open ? Icon.down("#27211A") : Icon.right("#27211A")}
                    </button>
                  </div>
                  {open && shownFiles(g, all, q).map((r) => <Row key={r.id} r={r} view={view} now={now} inner place={placeOf(r, local?.links)} />)}
                  {open && hasMore(g, q) && (
                    <div className="more-row">
                      <LinkButton className="small" aria-expanded={all} onClick={() => setMore({ ...more, [g.id]: !all })}>
                        {all ? "Show fewer" : "Show all"}
                      </LinkButton>
                    </div>
                  )}
                </>
              )}
            </div>
          </section>
        );
      })}

      {!shown.length &&
        (searching ? (
          <div className="nothing">
            <span>Nothing here by that name.</span>
            {view !== "all" && <LinkButton className="small" onClick={() => setView("all")}>Look in All</LinkButton>}
          </div>
        ) : !list.length ? (
          <p className="empty line">
            <span>Nothing here yet. Put a file or a folder in {folder || "the hop folder on your Mac"}, and it shows here.</span>
            {folder && <LinkButton disabled={open.isPending} onClick={() => open.mutate()}>Open {folder}</LinkButton>}
          </p>
        ) : (
          <Empty>{view === "on" ? "Nothing is shared yet." : view === "off" ? "Nothing is off." : "Nothing is here yet."}</Empty>
        ))}

      {adding && <AddWays hop={hop} busy={busy} err={addErr} choose={(how) => void choose(how, hop)} onClose={close} />}
      {params.get("add") === "custom" && (
        <CustomAdd onClose={() => setParams({}, { replace: true })} claudeOff={!!local && !local.agents.some((a) => a.id === "claude-code" && a.connected)} />
      )}

      <p className="legend">
        <span><span aria-hidden="true" className="dot s7" />Actively shared</span>
        <span><span aria-hidden="true" className="dot s7 can" />Can be requested</span>
        <span>Click on a resource to modify it.</span>
      </p>
    </main>
  );
}
