// Home: Waiting on you in its two tabs, From people and From your agents,
// the first two of each and Show all, ?waiting=agents, Live grants, and the
// count on Home in the top menu. The first Home (design: OnbHome) and when
// Home is it: nothing waits, nothing is live, nothing happened lately, and
// nobody is connected or nothing is on. Both end with the three info rows.
// While setting up is not done, Home is /welcome.
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { makeWorld } from "../api/fixtures";
import type { ActivityItem, ConnectionRow, Device, Grant, JoinedDevice, LocalStatus, Proposal, ProposalCard, Resource, WaitingRequest, WaitingResponse } from "../api/types";
import type { Mode } from "../lib/mode";
import { openTab } from "../lib/queries";
import { renderPage } from "../lib/testPage";
import { proposalSentence } from "../lib/words";
import css from "../ui/hop.css?raw";
import { Menu } from "../ui/Menu";
import { Home } from "./Home";

// A page rendered to markup has no clicks (as in Pressed.test.tsx): Show all
// keeps its onClick by its words, and what a press writes to the address is kept.
const pressed = vi.hoisted(() => ({ on: new Map<string, () => unknown>(), wrote: [] as unknown[] }));
vi.mock("../ui/parts", async (orig) => {
  const parts = await orig<typeof import("../ui/parts")>();
  const LinkButton = (p: Parameters<typeof parts.LinkButton>[0] & { children?: ReactNode }) => {
    pressed.on.set(String(p.children), () => p.onClick?.(undefined as never));
    return parts.LinkButton(p);
  };
  return { ...parts, LinkButton };
});
vi.mock("react-router-dom", async (orig) => {
  const router = await orig<typeof import("react-router-dom")>();
  return { ...router, useSearchParams: () => [router.useSearchParams()[0], (...a: unknown[]) => pressed.wrote.push(a)] };
});
afterEach(() => {
  pressed.on.clear();
  pressed.wrote.length = 0;
});

const me = { id: "u-maya", username: "maya", name: "Maya Iyer", email: "maya@example.com", timezone: "UTC" };
const mac = (agents: Device["agents"]): Device => ({
  id: "d1", ident: "hop@maya-macbook", name: "MacBook", online: true, last_seen: new Date().toISOString(), answer_requests: true,
  agents, resources: 0, resources_on: 0, last_request_at: null, created_at: "2026-12-01T10:00:00Z",
});
/** Studio, which joined that many minutes ago */
const studio = (min: number): Device => ({ ...mac([]), id: "d2", ident: "hop@maya-studio", name: "Studio", created_at: new Date(Date.now() - min * 60_000).toISOString() });
const local: LocalStatus = {
  server: "https://hop.ashpect.me", username: "maya", device: { id: "d1", ident: "hop@maya-macbook", name: "MacBook" },
  hop_folder: "/Users/maya/Desktop/hop-shared", agents: [], app: true,
};
const world = makeWorld().api;
const notes = (await world.resources()).resources.find((r) => r.id === "res-notes")!; // ask is on
const offNotes: Resource = { ...notes, actions: notes.actions.map((a) => ({ ...a, on: false })) };
const dev: ConnectionRow = { username: "dev", name: "Dev Mehta", state: "connected", created_at: "2026-12-01T10:00:00Z", accepted_at: "2026-12-01T10:00:00Z", last_asked_at: null };
const details = await Promise.all((await world.waiting()).proposals!.map((p) => world.proposal(p.id)));
const LATELY = { side: "all", state: "allowed,denied,lapsed,ran,failed", limit: 4 };

function home(o: { mode?: Mode; local?: LocalStatus; waiting?: WaitingRequest[]; proposals?: ProposalCard[]; grants?: Grant[]; lately?: ActivityItem[];
  people?: ConnectionRow[]; resources?: Resource[]; devices?: Device[]; joined?: JoinedDevice[]; full?: Proposal[]; at?: Parameters<typeof renderPage>[3] } = {}) {
  const mode = o.mode ?? { kind: "client", status: o.local ?? local };
  return renderPage(<Home />, mode, [
    [["me"], me], ...(mode.kind === "standalone" ? [] : [[["local"], o.local ?? local] as [unknown[], unknown]]), [["requests"], { requests: o.waiting ?? [], connections: [], proposals: o.proposals }],
    [["grants", {}], { grants: o.grants ?? [] }], [["activity", LATELY], { items: o.lately ?? [] }],
    [["connections"], { connections: o.people ?? [] }], [["resources"], { resources: o.resources ?? [] }],
    [["devices"], { devices: o.devices ?? [mac([{ name: "Claude Code", state: "connected" }])], joined: o.joined }],
    ...(o.full ?? details).map((p): [unknown[], unknown] => [["proposal", p.id], p]),
  ], o.at);
}

const ROWS = "Concept of resource sharing you share, others request, you decide See how a hop works request an action, get an answer back Learn about custom resources such as your calendar";

const FIRST = "The people you connect to can request access to an action on a resource. Access requests are shown here.";
const IMPORT = "Import from the apps your agent controls, such as your calendar or projects. Add resources";

describe("the first Home", () => {
  it("has the way to add resources, a person to connect, the info rows, and the device with its agent", () => {
    const { words, html } = home({ resources: [notes] });
    expect(words).toContain(`Maya. ${FIRST} Add more resources. ${IMPORT} Open hop-shared ` +
      "Connect a person. Your connections see only available resources and actions, and can request access. Connect a person " + ROWS);
    expect(words).toContain("Your devices Devices MacBook online · Claude Code");
    expect(html).toContain('<a class="btn btn-main" href="/resources/add" data-discover="true">Add resources</a>');
  });
  it("says when no agent is connected", () => {
    expect(home({ devices: [mac([])] }).words).toContain("MacBook online · no agent connected");
  });
  it("has no folder button with no door", () => {
    const { words } = home({ mode: { kind: "standalone" } });
    expect(words).toContain(`${IMPORT} Connect a person.`);
    expect(words).not.toContain("Open hop");
  });
  it("stays while nobody is connected, or nothing is on, and asks to share something while nothing is", () => {
    expect(home().words).toContain(`${FIRST} Share something. ${IMPORT}`);
    expect(home({ people: [dev], resources: [offNotes] }).words).toContain(`${FIRST} Share something. ${IMPORT}`);
  });
  it("once, after setting up, hop in six lines stands over it, a real dialog with one button", () => {
    const { html } = home({ at: { pathname: "/", state: { six: true } } });
    const six = html.match(/<dialog.*?<\/dialog>/s)![0];
    expect(six).toMatch(/^<dialog class="pop six" aria-labelledby="six-h"><h2 id="six-h">hop in six lines\.<\/h2><ol>/);
    expect(six.match(/<li>/g)).toHaveLength(6);
    expect(six.replace(/<[^>]+>/g, " ").replace(/\s+/g, " ").trim()).toBe("hop in six lines. A resource is a thing you share: a file, a folder, your calendar. Each one has actions , such as read , ask or write . " +
      "Anything in hop-shared is a resource already. The people you connect to can request an action. Nothing is given until you allow it, or set a rule that does. " +
      "Whatever your agent can do can be a resource, action pair. Let your imagination run free. OK");
    expect(six.match(/<button/g)).toHaveLength(1);
    expect(home().html).not.toContain("<dialog"); // OK takes the state out of the address
  });
  it("who had hop before has no first Home, so never sees the six lines", () => {
    expect(home({ people: [dev], resources: [notes], at: { pathname: "/", state: { six: true } } }).html).not.toContain("<dialog");
  });
  it("leaves once someone is connected and something is on, something waits, is live, or happened", async () => {
    const w = makeWorld().api;
    const [req] = (await w.waiting()).requests;
    const grant = (await w.grants()).grants.find((g) => !g.ends_at || Date.parse(g.ends_at) > Date.now())!;
    const [item] = (await w.activity({ side: "all", state: "ran" })).items;
    for (const o of [{ people: [dev], resources: [notes] }, { waiting: [req] }, { grants: [grant] }, { lately: [item] }]) {
      const { words } = home(o);
      expect(words, JSON.stringify(Object.keys(o))).not.toMatch(/Share something\.|Add more resources\./);
      expect(words).toContain("Waiting on you");
      expect(words).toContain(ROWS); // Home ends its main column with the same rows
    }
  });
  it("stays when all that happened is that a device joined", () => {
    const { words } = home({ devices: [studio(2)] });
    expect(words).toContain(`${FIRST} Share something. ${IMPORT}`);
    expect(words).not.toContain("joined your devices");
  });
  it("is /welcome while setting up is not done", () => {
    expect(home({ local: { ...local, welcome: true } }).html).toBe("");
  });
});

const W = await world.waiting();
const reqs = W.requests; // Dev, Sana, Priya, Aditya: newest first
const agents = W.proposals!.slice(0, 2); // Claude Code, Hermes: the newest first
const codex: ProposalCard = { ...agents[1], id: "p-codex-linear", agent: "Codex", kind: "add", name: "Linear", sentence: proposalSentence("Codex", "add", "Linear"),
  created_at: new Date(Date.now() - 5 * 864e5).toISOString() };
const live = (await world.grants()).grants.find((g) => g.ends_at && Date.parse(g.ends_at) > Date.now())!;
const DEV = "D Dev Mehta ’s agent is requesting to read project-atlas for 1 hour @dev · Home server · asked 2m ago Allow 1 hour Deny Set a rule";
const SANA = "S Sana Kapoor ’s agent is requesting to get ride status on Uber for 2 hours @sana · MacBook · asked 14m ago Allow 2 hours Deny Set a rule";
const CLAUDE = "C Claude Code is requesting to add Notion MacBook · 2h ago Read my project page Returns a short summary of the project page. Approve Review";
const HERMES = "H Hermes is requesting to change Uber MacBook · 4 days ago Get ride status Returns the status of the current ride, and how far it is. " +
  "Book a cab Books a ride between two of the owner’s places. Off until you switch it on. In the call, stop_at is &quot;confirmation&quot;. Before: not there. " +
  "Gone from the prompt: “Report the fare and driver.” New in the prompt: “Stop at the confirmation screen and report the fare and driver.” " +
  "Uber keeps working as it is until you approve. Every grant and rule on get ride status stays. " +
  "book a cab does something else now. Every grant on it ends, and every rule that allows it. A rule that blocks it stays. Approve Review";
/** Waiting on you, from its label to the next section */
const waitingPart = (words: string) => words.slice(words.indexOf("Waiting on you ·"), words.indexOf("Live grants ·")).trim();
const tab = (k: string, label: string, n: number, on: boolean) =>
  `<button id="waiting-${k}" type="button" role="tab" aria-selected="${on}" class="tab">${label}<span class="tab-count">${n}</span></button>`;

describe("Waiting on you", () => {
  it("nothing waits: one line, and no tabs", () => {
    const { words, html } = home({ grants: [live] });
    expect(words).toContain("Maya. Nothing waits on you. 1 live grant. Waiting on you · 0 Nothing waits on you. Live grants · 1 People");
    expect(html).not.toContain('role="tablist"');
  });
  it("only people's: From people is open, the agents' tab says 0, as from a server that sends no proposals", () => {
    const { words, html } = home({ waiting: reqs.slice(0, 1) });
    expect(words).toContain("Maya. 1 request waits on you. No live grants.");
    expect(waitingPart(words)).toBe(`Waiting on you · 1 From people 1 From your agents 0 ${DEV}`);
    expect(html).toContain('<div role="tablist" aria-label="Who is asking" class="tabs waiting-tabs">' +
      tab("people", "From people", 1, true) + tab("agents", "From your agents", 0, false) + "</div>");
    expect(html).toContain('<div role="tabpanel" aria-labelledby="waiting-people" class="section">');
    expect(words).toContain("Live grants · 0 People No live grants.");
  });
  it("only agents': From your agents is open at the start, and it is not the first Home", () => {
    const { words, html } = home({ proposals: agents, resources: [notes] });
    expect(words).toContain("Maya. 2 requests wait on you. No live grants.");
    expect(waitingPart(words)).toBe(`Waiting on you · 2 From people 0 From your agents 2 ${CLAUDE} ${HERMES}`);
    expect(html).toContain(tab("agents", "From your agents", 2, true));
    expect(html).toContain('<div role="tabpanel" aria-labelledby="waiting-agents" class="section">');
    expect(html).toContain('<button type="button" class="btn btn-main " aria-label="Approve Claude Code’s request to add Notion">Approve</button>');
    expect(html).toContain('<a class="btn btn-second" aria-label="Review Hermes’s request to change Uber" href="/proposals/p-hermes-uber" data-discover="true">Review</a>');
    expect(words).not.toContain("Share something.");
  });
  it("the tab that opened by itself stays while it has cards, and moves once it has none", () => {
    expect(openTab(null, 0, 1)).toBe("agents");
    expect(openTab("agents", 1, 1)).toBe("agents"); // a person's request arrives: Approve does not turn into Allow
    expect(openTab("agents", 1, 0)).toBe("people");
    expect(openTab("people", 0, 2)).toBe("agents");
    expect(openTab("people", 3, 2)).toBe("people");
    expect(openTab(null, 0, 0)).toBe("people");
  });
  it("both: From people is open, and the count counts both", () => {
    const { words, html } = home({ waiting: reqs.slice(0, 2), proposals: agents });
    expect(words).toContain("Maya. 4 requests wait on you.");
    expect(waitingPart(words)).toBe(`Waiting on you · 4 From people 2 From your agents 2 ${DEV} ${SANA}`);
    expect(html).toContain(tab("people", "From people", 2, true));
    expect(html).not.toContain("Show all");
  });
  it("more than two of each: the first two, the marks of the rest, how many more, and Show all", () => {
    const { words, html } = home({ waiting: reqs, proposals: [...agents, codex] });
    expect(waitingPart(words)).toBe(`Waiting on you · 7 From people 4 From your agents 3 ${DEV} ${SANA} P A 2 more Show all`);
    expect(html).toContain('<div class="more"><span aria-hidden="true" class="more-marks"><span aria-hidden="true" class="av s28" style="background:#E9E0CE;color:#6B5636">P</span>' +
      '<span aria-hidden="true" class="av s28" style="background:#E4D3B8;color:#6B5636">A</span></span><span class="more-n">2 more</span>' +
      '<button type="button" class="link small" aria-expanded="false" aria-label="Show all 4 requests from people">Show all</button></div>');
    const theirs = home({ waiting: reqs, proposals: [...agents, codex], at: "/?waiting=agents" });
    expect(waitingPart(theirs.words)).toBe(`Waiting on you · 7 From people 4 From your agents 3 ${CLAUDE} ${HERMES} 1 more Show all`);
    expect(theirs.html).toContain('<div class="more"><span class="more-n">1 more</span>' +
      '<button type="button" class="link small" aria-expanded="false" aria-label="Show all 3 requests from your agents">Show all</button></div>');
  });
  it("after Show all: every card, newest first, then Show fewer", () => {
    const { words, html } = home({ waiting: reqs, proposals: agents, at: "/?waiting=people&all=1" });
    expect(waitingPart(words)).toBe(`Waiting on you · 6 From people 4 From your agents 2 ${DEV} ${SANA} ` +
      `P Priya Nair ’s agent is requesting to read event titles on Calendar once @priya · MacBook · asked 31m ago day ${reqs[2].inputs.params!.day} Allow once Deny Set a rule ` +
      "A Aditya Rao ’s agent is requesting to ask about client-notes.md once @aditya · MacBook · asked 40m ago “What is client A’s timeline?” Allow once Deny Set a rule Show fewer");
    expect(html).toContain('<div class="more" style="margin-left:-4px"><button type="button" class="link small" aria-expanded="true">Show fewer</button></div>');
    const theirs = home({ proposals: [...agents, codex], at: "/?waiting=agents&all=1" }).words;
    expect(waitingPart(theirs)).toBe(`Waiting on you · 3 From people 0 From your agents 3 ${CLAUDE} ${HERMES} C Codex is requesting to add Linear MacBook · 5 days ago Approve Review Show fewer`);
  });
  it("Show all and Show fewer keep the tab and the press in the address", () => {
    home({ waiting: reqs });
    pressed.on.get("Show all")!();
    home({ proposals: [...agents, codex], at: "/?waiting=agents&all=1" });
    pressed.on.get("Show fewer")!();
    expect(pressed.wrote).toEqual([[{ waiting: "people", all: "1" }, { replace: true }], [{ waiting: "agents" }, { replace: true }]]);
  });
  it("a tab picked stays, with its own line when it has nothing", () => {
    const picked = home({ waiting: reqs.slice(0, 1), proposals: agents, at: "/?waiting=agents" });
    expect(waitingPart(picked.words)).toBe(`Waiting on you · 3 From people 1 From your agents 2 ${CLAUDE} ${HERMES}`);
    expect(waitingPart(home({ proposals: agents, at: "/?waiting=people" }).words)).toBe(`Waiting on you · 2 From people 0 From your agents 2 No one is waiting.`);
    expect(waitingPart(home({ waiting: reqs.slice(0, 1), at: "/?waiting=agents" }).words)).toBe(`Waiting on you · 1 From people 1 From your agents 0 Nothing from your agents.`);
  });
  it("an agent's card says what a change takes away, and warns of an action that changes something, before Approve", async () => {
    const [uber] = (await world.resources()).resources.filter((r) => r.id === "res-uber");
    const both = { ...uber, actions: uber.actions.map((a) => ({ ...a, on: true })) };
    const p = details.find((d) => d.id === "p-hermes-uber")!;
    const gone = "This change takes away share my ride, and every grant and rule on it.";
    const { words } = home({ proposals: [agents[1]], resources: [both], full: [{ ...p, notes: [gone], actions: p.actions.map(({ changed: _, anew: __, ...a }) => a) }] });
    expect(words).toContain(`Books a ride between two of the owner’s places. With “Book a cab”, people you allow can book a cab with your account. ${gone} Approve Review`);
  });
  it("an action that starts off says so on a line of its own, whatever its own line ends with, and a long word stays in the card", () => {
    const p = details.find((d) => d.id === "p-hermes-uber")!;
    const { html } = home({ proposals: [agents[1]], full: [{ ...p, kind: "add", actions: [{ ...p.actions[1], does: "Books a ride" }] }] });
    expect(html).toContain('<strong>Book a cab</strong><span>Books a ride</span><span class="note">Off until you switch it on.</span>');
    expect(css).toMatch(/\.acard-does \{.* overflow-wrap: anywhere; \}/);
  });
  it("two people with one display name give two different cards", () => {
    const { words } = home({ waiting: [reqs[0], { ...reqs[0], id: "r-eve", person: { username: "eve", name: "Dev Mehta" } }] });
    expect(waitingPart(words)).toBe(`Waiting on you · 2 From people 2 From your agents 0 ${DEV} ${DEV.replace("@dev", "@eve")}`);
  });
  it("a request card shows the typed values of a custom action, in the order sent", () => {
    const typed = { ...reqs[2], inputs: { params: { day: "2026-12-21", length: "30" } } };
    const { html, words } = home({ waiting: [typed] });
    expect(html).toContain('<div class="req-params"><span><code>day</code> 2026-12-21</span><span> · <code>length</code> 30</span></div>');
    expect(words).toContain("MacBook · asked 31m ago day 2026-12-21 · length 30 Allow");
  });
});

describe("Live grants", () => {
  it("lists each live grant with People at its right", async () => {
    const { grants } = await world.grants();
    const { words } = home({ waiting: reqs.slice(0, 1), grants });
    expect(words).toContain("Maya. 1 request waits on you. 4 live grants.");
    expect(words).toMatch(/Live grants · 4 People Aditya Rao can read event titles on your Calendar \d+m remaining Revoke/);
    expect(home({ grants: [live] }).html).toContain('<section aria-label="Live grants" class="section"><div class="section-head"><h2 class="label">Live grants · 1</h2><a class="head-link" href="/people"');
  });
});

describe("Lately", () => {
  it("has the short lines, and each opens its exchange in Activity", async () => {
    const { items } = await world.activity({ side: "all" });
    const pick = (id: string) => items.find((i) => i.id === id)!;
    const { html, words } = home({ people: [dev], resources: [notes], lately: ["h-priya-uber", "o-ashish-design", "a-aditya-cal"].map(pick) });
    expect(words).toContain("Priya Nair got ride status on your Uber");
    expect(words).toContain("You asked about Ashish Gupta ’s design-notes.md");
    expect(words).toContain("Your rule allowed Aditya Rao to read event titles on Calendar");
    expect(words).not.toMatch(/agent asked|Claude Code asked/);
    expect(html).toContain('href="/activity?side=in&amp;open=h-priya-uber"');
    expect(html).toContain('href="/activity?side=out&amp;open=o-ashish-design"');
    expect(html).toContain('href="/rules?rule=7"'); // "Your rule" still opens the rule
  });
  /** the lines, top to bottom, without their times */
  const lines = (html: string) => [...html.matchAll(/<span class="line-text">(.*?)<\/span><a class="line-meta"/g)].map((m) => m[1].replace(/<[^>]+>/g, ""));
  it("says for 24 hours that a device joined, with no activity too, and the line opens the device's page", () => {
    const { html, words } = home({ people: [dev], resources: [notes], devices: [mac([]), studio(2)] });
    expect(lines(html)).toEqual(["Studio joined your devices"]);
    expect(html).toContain('<li class="opens"><span class="line-text"><span class="quiet"><span class="m-b m-who">Studio</span> joined your devices</span></span><a class="line-meta" href="/devices/d2"');
    expect(words).toContain("Maya. Nothing waits on you. No live grants. Waiting on you · 0 Nothing waits on you.");
    expect(home({ people: [dev], resources: [notes], devices: [mac([]), studio(25 * 60)] }).html).not.toContain("Lately</h2>");
  });
  it("says it of a device that was removed since too, and that line opens Devices", () => {
    const { id, name, created_at } = studio(2);
    const { html, words } = home({ people: [dev], resources: [notes], devices: [mac([])], joined: [{ id, name, created_at, removed: true }] });
    expect(lines(html)).toEqual(["Studio joined your devices"]);
    expect(html).toContain('<span class="m-b m-who">Studio</span> joined your devices</span></span><a class="line-meta" href="/devices"');
    expect(words).toMatch(/Your devices Devices MacBook online$/);
    // the server's list is the one that counts: nothing else is added to it
    expect(lines(home({ people: [dev], resources: [notes], devices: [studio(2)], joined: [] }).html)).toEqual([]);
    expect(home({ people: [dev], resources: [notes], devices: [studio(2)], joined: [{ id, name, created_at, removed: false }] }).html).toContain('href="/devices/d2"');
  });
  it("puts a device that joined among the four lines of activity by its time, and four newer ones do not push it out", async () => {
    const { items } = await world.activity(LATELY as Parameters<typeof world.activity>[0]);
    expect(items).toHaveLength(4);
    const at = (i: ActivityItem) => (Date.now() - Date.parse(i.decided_at ?? i.created_at)) / 60_000;
    const four = lines(home({ lately: items }).html);
    expect(lines(home({ lately: items, devices: [studio(at(items[3]) + 5)] }).html)).toEqual([...four, "Studio joined your devices"]);
    expect(lines(home({ lately: items, devices: [studio(at(items[0]) + 1)] }).html)).toEqual([four[0], "Studio joined your devices", ...four.slice(1)]);
  });
});

describe("the count on Home in the top menu", () => {
  const menu = (w: WaitingResponse, at = "/") => renderPage(<Menu />, { kind: "fixtures" }, [[["requests"], w]], at);
  it("counts the people's requests and the agents' own, and there is no Requests room", () => {
    const { words, html } = menu(W);
    expect(words).toContain("hop . Home 7 waiting Resources People Rules Activity Devices");
    expect(html).toContain('<a class="room" aria-current="page" href="/" data-discover="true">Home<span class="badge">7<span class="sr-only"> waiting</span></span></a>');
    expect(html).not.toContain("/requests");
    expect(menu({ requests: reqs, connections: [] }).words).toContain("Home 4 waiting Resources");
    expect(menu({ requests: [], connections: [] }).words).toContain("hop . Home Resources");
  });
  it("Home is the room of the learn pages and of an agent's request", () => {
    for (const at of ["/learn/hop", "/proposals/p-claude-notion"])
      expect(menu(W, at).html).toContain('<a class="room" aria-current="page" href="/" data-discover="true">Home');
    expect(menu(W, "/people").html).toContain('<a class="room" href="/" data-discover="true">Home');
  });
});
