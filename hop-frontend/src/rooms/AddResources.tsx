// Add resources (hop-design.md 6.12): one screen with two parts, both made of
// the one resource card (ui/ResourceCard.tsx). Import: the apps this Mac's
// Claude Code uses, from the client's door, so only there. Custom: the text box
// for Claude Code, and above it what the owner's agents proposed. A proposal on
// an app with the app's name stands in that app's place in Import. Adding gives
// nobody anything: an action picked can be requested, any other is switched off.
import { useEffect, type ReactNode } from "react";
import { Link } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { api } from "../api";
import { ApiError, errorText } from "../api/http";
import type { Integration, ProposalCard } from "../api/types";
import { approve, reject, undoReject, useApproved, useLeaving, useRejected } from "../lib/answered";
import { CONNECTORS, fromApp, fromProposal, isOfApp, proposedBy } from "../lib/card";
import { CUSTOM, appBox, proposalBox, useBox } from "../lib/claudeBox";
import { hasDoor, useMode } from "../lib/mode";
import { useApps, useDevices, useLocal, useProposal, useResources, useWaiting } from "../lib/queries";
import { useFocusKept } from "../lib/useFocusKept";
import { useNow } from "../lib/useTick";
import { WISHES, customText } from "../lib/words";
import { ClaudeBox } from "../ui/ClaudeBox";
import { BackLink, Heading, MainButton } from "../ui/parts";
import { ResourceCard } from "../ui/ResourceCard";
import { Words } from "../ui/Sentence";

/** an app of Import: hop's own actions, or what Claude Code suggested */
function AppCard({ i }: { i: Integration }) {
  const qc = useQueryClient();
  const r = useResources().data?.resources.find((x) => x.id === i.resource_id);
  const fresh = !!i.resource_id && !r; // added just now: the list of resources is older than that
  useEffect(() => {
    if (fresh) void qc.invalidateQueries({ queryKey: ["resources"] });
  }, [fresh, qc]);
  // each press is seen on the card once the list is read again
  const then = async (sent: Promise<unknown>) => {
    await sent;
    await qc.invalidateQueries();
  };
  return (
    <ResourceCard c={fromApp(i, r)} box={appBox(i.name)} draft={i.id}
      onAdd={(on, value) => then(api.addIntegration(i.id, on, value))}
      onSuggest={() => then(api.suggestActions(i.id))}
      onStop={() => then(api.stopSuggesting(i.id))} />
  );
}

/** an agent's proposal, here and on its own page (Review) */
export function AgentProposal({ p }: { p: ProposalCard }) {
  const qc = useQueryClient();
  const now = useNow();
  const q = useProposal(p.id);
  const resources = useResources().data?.resources;
  const device = useDevices().data?.devices.find((d) => d.id === p.device.id);
  const box = proposalBox(p);
  const changed = useBox(box).changed === p.id;
  const approved = useApproved().some((x) => x.id === p.id);
  const rejected = useRejected()[p.id];
  // a change starts from the switches of the resource as it is, so it waits for them
  const c = q.data && (q.data.kind === "add" || resources)
    ? fromProposal(q.data, { now, resources, online: device?.online ?? true, changed, approved, rejected: !!rejected })
    : { name: p.name, state: "answered" as const, sub: q.error ? errorText(q.error) : proposedBy(p, changed, now), problem: !!q.error, actions: [] };
  return (
    <ResourceCard c={c} box={box} draft={p.id}
      onAdd={(on) => approve(qc, p, on)}
      onReject={() => reject(qc, p.id)}
      onUndo={rejected === "undo" ? () => undoReject(qc, p.id) : undefined} />
  );
}

/** in place of the cards of Import: a line, what it means, and what to do */
const Note = ({ title, line, status, children }: { title: string; line: string; status?: boolean; children?: ReactNode }) => (
  <div className="acard-note" role={status ? "status" : undefined}>
    <div><strong><Words text={title} /></strong><span>{line}</span></div>
    {children}
  </div>
);

export function AddResources() {
  const door = hasDoor(useMode());
  const local = useLocal(door).data;
  const apps = useApps(door);
  const waiting = useWaiting();
  const approved = useApproved();
  const { came } = useBox(CUSTOM);
  useLeaving();

  const here = local?.device.id;
  // the newest last, next to the box it came from
  const cards = [...(waiting.data?.proposals ?? []).filter((p) => !approved.some((x) => x.id === p.id)), ...approved]
    .sort((a, b) => (a.created_at < b.created_at ? -1 : a.created_at > b.created_at ? 1 : 0));
  const off = apps.error instanceof ApiError && apps.error.status === 409; // Claude Code is not connected on this Mac
  const show = !door ? "web" : off ? "off" : apps.data ? "apps" : apps.error ? "failed" : "looking";
  // what Custom asked for shows there, whatever its name
  const stands = (p: ProposalCard, app: string) => p.device.id === here && isOfApp(p, app) && !came.includes(proposalBox(p));
  // one list, so that a proposal's card is in its place already while the apps are looked for
  const list: { i?: Integration; p?: ProposalCard }[] =
    show === "apps" ? apps.data!.integrations.map((i) => ({ i, p: cards.findLast((p) => stands(p, i.name)) }))
    : show === "looking" ? cards.filter((p) => stands(p, p.name)).map((p) => ({ p })) : [];
  const customs = cards.filter((p) => !list.some((x) => x.p === p));

  // a card that leaves with the focus in it gives it to its part of the page
  const importRef = useFocusKept<HTMLElement>(show + list.map((x) => x.p?.id).join(), true);
  const customRef = useFocusKept<HTMLElement>(customs.map((p) => p.id).join(), true);
  return (
    <main className="page add">
      <BackLink to="/resources">Resources</BackLink>
      <Heading title="Add resources." size="room-h">A resource is something you share, such as your calendar, with the actions people can request.</Heading>

      <section ref={importRef} tabIndex={-1} aria-label="Import" className="add-part">
        <div className="add-head"><h2 className="label">Import</h2><span>From the apps your Claude Code uses.</span></div>
        {show === "web" && <Note title="Open Hop on your Mac to import." line="Only Hop on your Mac can see which apps Claude Code uses." />}
        {show === "looking" && <Note status title="Looking at which apps Claude Code uses…" line="A few seconds. Nothing in the apps is opened." />}
        {show === "off" && (
          <Note title="Claude Code is not connected to hop." line="hop imports from the apps it uses.">
            <Link className="btn btn-main" to={here ? `/devices/${here}` : "/devices"}>Connect it</Link>
          </Note>
        )}
        {show === "failed" && (
          <Note title={apps.error instanceof ApiError && apps.error.status === 502 ? "Claude Code did not answer." : errorText(apps.error)} line="Nothing was changed.">
            <MainButton onClick={() => void apps.refetch()}>Try again</MainButton>
          </Note>
        )}
        {show === "apps" && list.length === 0 && (
          <Note title="Claude Code has no apps connected." line="Connect one at claude.ai, such as Google Calendar. It shows here when you come back.">
            <a className="btn btn-main" href={CONNECTORS} target="_blank" rel="noreferrer">Open claude.ai</a>
          </Note>
        )}
        {/* an app hop is adding has a proposal of its own for a moment: that is not one to answer */}
        {list.length > 0 && <div className="acards">{list.map(({ i, p }) => (p && i?.state !== "adding" ? <AgentProposal key={p.id} p={p} /> : <AppCard key={i!.id} i={i!} />))}</div>}
      </section>

      <section ref={customRef} tabIndex={-1} aria-label="Custom" className="add-part">
        <div className="add-head"><h2 className="label">Custom</h2><span>Your own idea, anything your Claude can do can be a resource, action pair.</span></div>
        {customs.length > 0 && <div className="acards">{customs.map((p) => <AgentProposal key={p.id} p={p} />)}</div>}
        {off && <div className="say-amber">Claude Code is not connected to hop on this Mac. Connect it first, and it can send what it sets up.</div>}
        <div className="acard">
          <ClaudeBox id={CUSTOM} ask={customs.length ? "Anything more to share?" : "What do you want to share?"} hint={WISHES[customs.length ? 1 : 0]} about=""
            frame={customText} shows="The card shows here when it is ready." />
        </div>
      </section>
    </main>
  );
}
