// Add resources (hop-design.md 6.12, design: AddResources and the five Add*
// after it): Import and Custom, each state of a card and of the page, whose
// place a proposal takes, and what each button sends. A page rendered to
// markup has no clicks (as in Pressed.test.tsx): the pill buttons keep their
// onClick by their words.
import type { ReactElement, ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { api } from "../api";
import { makeWorld } from "../api/fixtures";
import { ApiError } from "../api/http";
import type { Integration, LocalStatus, Proposal, ProposalCard, Resource } from "../api/types";
import { CUSTOM, appBox, proposalBox, rowsOf, type Box } from "../lib/claudeBox";
import type { Mode } from "../lib/mode";
import { appsEvery } from "../lib/queries";
import { renderPage } from "../lib/testPage";
import { changeText, customText } from "../lib/words";
import { AddResources } from "./AddResources";

const pressed = vi.hoisted(() => ({ on: new Map<string, () => unknown>() }));
vi.mock("../ui/parts", async (orig) => {
  const parts = await orig<typeof import("../ui/parts")>();
  const keep = <P extends { children?: ReactNode; onClick?: (e: never) => unknown; "aria-label"?: string }>(Button: (p: P) => ReactElement) => (p: P) => {
    pressed.on.set(p["aria-label"] ?? String(p.children), () => p.onClick?.(undefined as never));
    return Button(p);
  };
  return { ...parts, MainButton: keep(parts.MainButton), SecondButton: keep(parts.SecondButton) };
});
afterEach(() => {
  pressed.on.clear();
  vi.restoreAllMocks();
});

const first = makeWorld(); // Maya's first day
await first.api.welcomeDone();
const apps = (await first.api.integrations()).integrations;
const local = await first.api.localStatus();
const { devices } = await first.api.devices();
const day = makeWorld().api;
const { resources } = await day.resources();
const [notion, uber] = (await day.waiting()).proposals!;
const full: Record<string, Proposal> = { [notion.id]: await day.proposal(notion.id), [uber.id]: await day.proposal(uber.id) };
const launch: ProposalCard = { ...notion, id: "p-launch", key: ".custom-launch", name: "Launch list", created_at: new Date().toISOString() };
full[launch.id] = { ...full[notion.id], ...launch };

type Seed = [unknown[], unknown];
function page(o: { mode?: Mode; apps?: Integration[] | Error | null; proposals?: ProposalCard[]; resources?: Resource[]; local?: LocalStatus; more?: Seed[] } = {}) {
  const mode = o.mode ?? { kind: "fixtures" };
  const seeds: Seed[] = [[["requests"], { requests: [], connections: [], proposals: o.proposals ?? [] }], [["devices"], { devices }], [["resources"], { resources: o.resources ?? [] }]];
  if (mode.kind !== "standalone") seeds.push([["local"], o.local ?? local]);
  if (o.apps !== null && mode.kind !== "standalone") seeds.push([["apps"], o.apps instanceof Error ? o.apps : { integrations: o.apps ?? apps }]);
  for (const p of Object.values(full)) seeds.push([["proposal", p.id], p]);
  return renderPage(<AddResources />, mode, [...seeds, ...(o.more ?? [])], "/resources/add");
}
const article = (html: string, name: string) => html.match(new RegExp(`<article[^>]*aria-label="${name}".*?</article>`, "s"))?.[0] ?? "";
const text = (html: string) => html.replace(/<[^>]+>/g, " ").replace(/\s+/g, " ").trim();
const card = (name: string, o: Parameters<typeof page>[0] = {}) => {
  const html = article(page(o).html, name);
  return { html, words: text(html) };
};
const app = (id: string, o: Partial<Integration>) => apps.map((a) => (a.id === id ? { ...a, ...o } : a));
const box = (o: Partial<Box>): Box => ({ open: false, add: false, at: "write", text: "", prompt: "", copied: false, problem: "", seen: [], changed: "", own: {}, of: "", came: [], ...o });

const HEAD = "Resources Add resources. A resource is something you share, such as your calendar, with the actions people can request. Import From the apps your Claude Code uses.";
const OWN = "Custom Your own idea, anything your Claude can do can be a resource, action pair.";

describe("the page", () => {
  it("has a card for each app, hop's own two ready, then Custom's box", () => {
    const { words, html } = page();
    expect(words).toBe(`${HEAD} ` +
      "C Google Calendar Ready to add Add 2 actions Find a free slot Read event titles Add an event Add an action Your calendar What it does Change " +
      "D Google Drive Ready to add Add 1 action List recent files Ask about a file Add an action What it does Change " +
      "N Notion hop has nothing ready for it yet Suggest actions S Slack hop has nothing ready for it yet Suggest actions " +
      `${OWN} What do you want to share? Continue`);
    expect(html).toContain('placeholder="My launch list in Notion, so my client sees what is done"');
    expect(html).toContain('<a class="back" href="/resources"');
  });
  it("says that it looks, and never shows a blank screen", () => {
    const { html, words } = page({ apps: null });
    expect(html).toContain('<div class="acard-note" role="status"><div><strong>Looking at which apps Claude Code uses…</strong><span>A few seconds. Nothing in the apps is opened.</span></div></div>');
    expect(words).toContain(`${OWN} What do you want to share? Continue`); // Custom does not wait for it
  });
  it("on the web: one line for Import, and a Custom that can only be copied", () => {
    const { words } = page({ mode: { kind: "standalone" }, more: [[["box", CUSTOM], box({ at: "ready", prompt: "Set up." })]] });
    expect(words).toBe(`${HEAD} Open Hop on your Mac to import. Only Hop on your Mac can see which apps Claude Code uses. ` +
      `${OWN} This is what Claude Code gets. Change it if you like. Set up. Copy the text Back Paste it in Claude Code on your Mac.`);
  });
  it("Claude Code not connected: the way to connect it, on this Mac's page", () => {
    const { words, html } = page({ apps: new ApiError("Claude Code is not connected on this device.", 409) });
    expect(words).toContain("Claude Code is not connected to hop. hop imports from the apps it uses. Connect it Custom");
    expect(html).toContain('<a class="btn btn-main" href="/devices/dev-macbook" data-discover="true">Connect it</a>');
    expect(words).toContain("Claude Code is not connected to hop on this Mac. Connect it first, and it can send what it sets up.");
  });
  it("no answer: says so, with Try again; any other failure in the door's own words", () => {
    expect(page({ apps: new ApiError("Claude Code could not list its connectors.", 502) }).words).toContain("Claude Code did not answer. Nothing was changed. Try again Custom");
    expect(page({ apps: new ApiError("This Mac's custom resources cannot be read.", 500) }).words).toContain("This Mac’s custom resources cannot be read. Nothing was changed. Try again");
  });
  it("asks the apps again every 2 seconds only while one is added or looked at", () => {
    expect(appsEvery(undefined)).toBe(false);
    expect(appsEvery({ integrations: apps })).toBe(false);
    for (const state of ["failed", "waiting", "added"] as const) expect(appsEvery({ integrations: app("slack", { state }) })).toBe(false);
    for (const state of ["adding", "looking"] as const) expect(appsEvery({ integrations: app("slack", { state }) })).toBe(2000);
  });
});

describe("a card of Import", () => {
  it("has a real checkbox for each action, the field, and What it does closed", () => {
    const { html } = card("Google Calendar");
    expect(html).toMatch(/<button type="button" role="checkbox" aria-checked="true" class="act-chip"><svg[^>]*>.*?<\/svg>Find a free slot<\/button>/);
    expect(html).toContain('<button type="button" role="checkbox" aria-checked="false" class="act-chip"><span aria-hidden="true" class="act-box"></span>Add an event</button>');
    expect(html).toContain('<div role="group" aria-label="Actions to add" class="acts">');
    expect(html).toMatch(/Your calendar<input class="input" placeholder="you@gmail.com" value="maya@example.com"\/>/);
    expect(html).toMatch(/aria-expanded="false">What it does/);
    expect(html).not.toMatch(/Prompt|title="Reject"/);
  });
  it("what Claude Code suggested opens What it does by itself, each prompt closed", () => {
    const acts = apps[0].actions!.slice(0, 1);
    const { html, words } = card("Notion", { apps: app("notion", { state: "offer", by: "claude", actions: acts }) });
    expect(words).toBe("N Notion Suggested by your Claude Code Add 1 action Find a free slot Add an action What it does Change " +
      "Find a free slot Returns available time slots for a given date and duration. Prompt");
    expect(html).toContain('aria-expanded="false" aria-label="Prompt of find a free slot"');
    expect(html).not.toContain(acts[0].prompt.slice(0, 20));
  });
  it("Suggest actions, then Looking with Stop", () => {
    expect(card("Notion").html).toContain('aria-label="Suggest actions for Notion">Suggest actions</button>');
    const { words, html } = card("Notion", { apps: app("notion", { state: "looking" }) });
    expect(words).toBe("N Notion Your Claude Code is looking at what fits Looking… Stop");
    expect(html).toContain('<span role="status" class="meta">Looking…</span>');
  });
  it("Setting up, then Added with what is on and its page", () => {
    expect(card("Google Drive", { apps: app("google-drive", { state: "adding" }) }).words).toBe("D Google Drive About half a minute. You can leave this page. Setting up…");
    // its resource is called Calendar, and the card is still the app's
    const added = card("Google Calendar", { apps: app("google-calendar", { state: "added", resource_id: "res-calendar" }), resources });
    expect(added.words).toBe("C Google Calendar Read event titles, find a free slot Added Open");
    expect(added.html).toContain('<a class="link" aria-label="Open Google Calendar" href="/resources/res-calendar"');
  });
  it("one that could not be set up says why, and keeps its picks to try again", () => {
    const problem = "hop could not set up Google Drive. Check that it is connected in Claude Code, then try again.";
    const actions = apps[1].actions!.map((a) => ({ ...a, picked: a.name === "ask about a file" }));
    const { words, html } = card("Google Drive", { apps: app("google-drive", { state: "failed", problem, actions, field: { ...apps[1].field!, value: "https://drive.google.com/file/d/abc" } }) });
    expect(words).toContain(`${problem} Add 1 action List recent files Ask about a file Add an action Link of the file What it does Change`);
    expect(html).toContain(`<span role="alert" class="amber">${problem}</span>`);
    expect(html).toContain('value="https://drive.google.com/file/d/abc"');
  });
  it("one nobody signed in to at claude.ai: the way there, on a card to add and on an added one", () => {
    const problem = "Google Drive needs to be connected at claude.ai.";
    for (const state of ["failed", "added"] as const)
      expect(card("Google Drive", { apps: app("google-drive", { state, problem, resource_id: "res-drive" }) }).html)
        .toContain(`<span role="alert" class="amber">${problem} <a href="https://claude.ai/customize/connectors" target="_blank" rel="noreferrer">Open claude.ai</a></span>`);
    const tried = `${problem} Connect it there, then add it again.`;
    expect(card("Google Drive", { apps: app("google-drive", { state: "failed", problem: tried }) }).words).toContain(`${tried} Open claude.ai`);
  });
  it("Claude Code signed in to another account: no way to claude.ai's connectors, which cannot change that", () => {
    const problem = "Claude Code is signed in to another claude.ai account than when this was set up.";
    const { html, words } = card("Google Drive", { apps: app("google-drive", { state: "added", problem, resource_id: "res-drive" }) });
    expect(words).toBe(`D Google Drive ${problem} Added`);
    expect(html).not.toContain("claude.ai/customize");
  });
  it("no app connected: where to connect one", () => {
    const { words, html } = page({ apps: [] });
    expect(words).toContain("Claude Code has no apps connected. Connect one at claude.ai, such as Google Calendar. It shows here when you come back. Open claude.ai Custom");
    expect(html).toContain('href="https://claude.ai/customize/connectors"');
  });
  it("one that waits: See it on Home", () => {
    const { words, html } = card("Google Drive", { apps: app("google-drive", { state: "waiting" }) });
    expect(words).toBe("D Google Drive It waits on Home. See it on Home");
    expect(html).toContain('href="/?waiting=agents"');
  });
  it("with nothing picked: Pick an action in place of the button", () => {
    const actions = apps[1].actions!.map((a) => ({ ...a, picked: false }));
    const { words, html } = card("Google Drive", { apps: app("google-drive", { actions }) });
    expect(words).toContain("Ready to add Pick an action List recent files");
    expect(html).not.toContain("btn-main");
  });
});

describe("what a card sends", () => {
  it("Add sends the picks and what the field has, trimmed; an empty one as it is", async () => {
    const add = vi.spyOn(api, "addIntegration").mockResolvedValue({ status: "adding" });
    const actions = apps[0].actions!.map((a) => ({ ...a, picked: true }));
    page({ apps: app("google-calendar", { actions, field: { ...apps[0].field!, value: " maya@example.com " } }) });
    pressed.on.get("Add 3 actions of Google Calendar")!();
    pressed.on.get("Add 1 action of Google Drive")!();
    expect(add.mock.calls).toEqual([
      ["google-calendar", ["find a free slot", "read event titles", "add an event"], "maya@example.com"], ["google-drive", ["list recent files"], ""]]);
  });
  it("Add sends what the field has though nothing picked needs it: the others are added switched off", () => {
    const add = vi.spyOn(api, "addIntegration").mockResolvedValue({ status: "adding" });
    const { html } = card("Google Calendar", { more: [[["box", appBox("Google Calendar")], box({ own: { "find a free slot": false }, of: "google-calendar" })]] });
    expect(html).not.toContain("Your calendar");
    pressed.on.get("Add 1 action of Google Calendar")!();
    expect(add).toHaveBeenCalledWith("google-calendar", ["read event titles"], "maya@example.com");
  });
  it("Add with an empty field sends nothing", () => {
    const add = vi.spyOn(api, "addIntegration").mockResolvedValue({ status: "adding" });
    page({ apps: app("google-calendar", { field: { ...apps[0].field!, value: "" } }) });
    pressed.on.get("Add 2 actions of Google Calendar")!();
    expect(add).not.toHaveBeenCalled();
  });
  it("Suggest actions asks this Mac's Claude Code", () => {
    const suggest = vi.spyOn(api, "suggestActions").mockResolvedValue({ status: "looking" });
    page();
    pressed.on.get("Suggest actions for Slack")!();
    expect(suggest).toHaveBeenCalledWith("slack");
  });
  it("Add on a proposal approves it with its picks", () => {
    const decide = vi.spyOn(api, "decideProposal").mockResolvedValue({ proposal: full[uber.id] });
    page({ proposals: [uber], resources });
    pressed.on.get("Add 1 action of Uber")!();
    expect(decide).toHaveBeenCalledWith("p-hermes-uber", "approve", ["get ride status"]);
  });
});

describe("a proposal", () => {
  it("is a card of Custom, the newest next to the box, which asks for more", () => {
    const { words, html } = page({ proposals: [launch, uber], resources });
    expect(words.slice(words.indexOf("Custom"))).toBe(`${OWN} ` +
      "U Uber From Uber. Change proposed by Hermes, 4 days ago Add 1 action " +
      "Uber keeps working as it is until you approve. Every grant and rule on get ride status stays. " +
      "book a cab does something else now. Every grant on it ends, and every rule that allows it. A rule that blocks it stays. Get ride status Book a cab Add an action What it does Change " +
      "Get ride status Returns the status of the current ride, and how far it is. Prompt Book a cab Books a ride between two of the owner’s places. Prompt " +
      "In the call, stop_at is &quot;confirmation&quot;. Before: not there. Gone from the prompt: “Report the fare and driver.” New in the prompt: “Stop at the confirmation screen and report the fare and driver.” " +
      "L Launch list From Notion. Proposed by Claude Code, just now Add 1 action Read my project page Add an action What it does Change " +
      "Read my project page Returns a short summary of the project page. Prompt Anything more to share? Continue");
    expect(html).toContain('title="Reject" aria-label="Reject Launch list"');
    expect(html).toContain('placeholder="One Slack channel, so my client can follow the launch"');
  });
  it("with an app's name on that app stands in the app's place, and only on this Mac", () => {
    const { words, html } = page({ proposals: [notion] });
    expect(html.match(/<article[^>]*aria-label="Notion"/g)).toHaveLength(1);
    expect(words.slice(0, words.indexOf("Custom"))).toContain("N Notion From Notion. Proposed by Claude Code, 2h ago Add 1 action");
    expect(words).toContain("What do you want to share?"); // nothing in Custom
    const other = page({ proposals: [{ ...notion, device: { id: "dev-home", name: "Home server" } }] });
    expect(other.html.match(/<article[^>]*aria-label="Notion"/g)).toHaveLength(2);
    expect(other.words).toContain("Anything more to share?");
  });
  it("says what a change takes away, above its actions", () => {
    const gone = "This change takes away see what is due, and every grant on it.";
    const { words } = card("Uber", { proposals: [uber], resources, more: [[["proposal", uber.id], { ...full[uber.id], notes: [gone] }]] });
    expect(words).toContain(`Add 1 action ${gone} Get ride status Book a cab`);
  });
  it("is in the app's place already while the apps are looked for, and only on this Mac", () => {
    const parts = (o: Parameters<typeof page>[0]) => page({ apps: null, ...o }).words.split(" Custom ");
    const [there, custom] = parts({ proposals: [notion, launch] });
    expect(there).toContain("Nothing in the apps is opened. N Notion From Notion.");
    expect(custom).toMatch(/L Launch list .*Anything more to share\?/);
    expect(custom).not.toContain("N Notion");
    expect(parts({ proposals: [{ ...notion, device: { id: "dev-home", name: "Home server" } }] })[1]).toContain("N Notion From Notion.");
  });
  it("of hop's own, while hop adds the app, does not take the place of its card", () => {
    const { words, html } = page({ proposals: [notion], apps: app("notion", { state: "adding" }) });
    expect(html.match(/<article[^>]*aria-label="Notion"/g)).toHaveLength(1);
    expect(words).toContain("N Notion About half a minute. You can leave this page. Setting up…");
    expect(words).toContain("What do you want to share?"); // nor is it in Custom
  });
  it("that Custom asked for stays in Custom, though it has the app's name", () => {
    const { words } = page({ proposals: [notion], apps: app("notion", { state: "waiting" }), more: [[["box", CUSTOM], box({ came: [proposalBox(notion)] })]] });
    const [there, custom] = words.split(" Custom ");
    expect(there).toContain("N Notion It waits on Home. See it on Home");
    expect(custom).toMatch(/N Notion From Notion\. .*Anything more to share\?/);
  });
  it("that Change brought keeps what the owner crossed out, and not a pick of what changes something", () => {
    const both = { "get ride status": false, "book a cab": true };
    const at = (o: Partial<Box>) => card("Uber", { proposals: [uber], resources, more: [[["box", proposalBox(uber)], box({ own: both, ...o })]] }).words;
    expect(at({ of: "p-before", changed: uber.id })).toContain("Changed by Hermes, 4 days ago Pick an action");
    expect(at({ of: uber.id, changed: uber.id })).toContain("Add 1 action Uber keeps"); // picked again on this one
    pressed.on.clear();
    at({ of: uber.id });
    const decide = vi.spyOn(api, "decideProposal").mockResolvedValue({ proposal: full[uber.id] });
    pressed.on.get("Add 1 action of Uber")!();
    expect(decide).toHaveBeenCalledWith("p-hermes-uber", "approve", ["book a cab"]);
  });
  it("that came from a card's own box says so", () => {
    const { words } = card("Notion", { proposals: [notion], more: [[["box", proposalBox(notion)], box({ changed: notion.id })]] });
    expect(words).toContain("N Notion Changed by Claude Code, 2h ago Add 1 action");
  });
  it("rejected: its name, Rejected and Undo, which goes once the deny is sent", () => {
    const at = (v: string) => card("Launch list", { proposals: [launch], more: [[["rejected"], { [launch.id]: v }]] }).words;
    expect(at("undo")).toBe("L Launch list Rejected Undo");
    expect(at("sent")).toBe("L Launch list Rejected");
  });
  it("added here stays while its device sets it up, though it no longer waits", () => {
    expect(card("Launch list", { more: [[["approved"], [launch]]] }).words).toBe("L Launch list About half a minute. You can leave this page. Setting up…");
    const there = [{ ...resources.find((r) => r.id === "res-uber")!, id: "res-l", name: "Launch list (Home server)", setup: { ...resources.find((r) => r.setup)!.setup!, proposal_id: launch.id } }];
    expect(card("Launch list \\(Home server\\)", { resources: there, more: [[["approved"], [launch]]] }).words).toBe("L Launch list (Home server) Get ride status Added Open");
  });
  it("is there with its name while its actions are read, and says when they cannot be", () => {
    const slow = { ...launch, id: "p-slow", name: "Slow list" };
    expect(card("Slow list", { proposals: [slow] }).words).toBe("S Slow list From Notion. Proposed by Claude Code, just now");
    expect(card("Slow list", { proposals: [slow], more: [[["proposal", slow.id], new ApiError("hop cannot reach the server right now.", 0)]] }).words).toBe("S Slow list hop cannot reach the server right now.");
  });
});

describe("the text box for Claude Code", () => {
  const custom = (o: Partial<Box>) => {
    const { html } = page({ more: [[["box", CUSTOM], box(o)]] });
    const part = html.slice(html.indexOf('<div role="group" aria-label="What do you want'));
    return { html: part, words: text(part) };
  };
  it("writes out, with the wait said", () => {
    const { words, html } = custom({ at: "busy", text: "my list" });
    expect(words).toBe("Writing it out for Claude Code… A few seconds.");
    expect(html).toContain('<div role="status"><strong>Writing it out for Claude Code…</strong>');
  });
  it("hands over: the text to edit, Open Claude Code, Copy the text and Back", () => {
    const { words, html } = custom({ at: "ready", prompt: customText("my list") });
    expect(words).toBe("This is what Claude Code gets. Change it if you like. Set up a custom resource in hop: my list. Suggest two to four narrow actions, and say which ones change something. " +
      "Ask me if something is not clear. Then send it to hop. Open Claude Code Copy the text Back It opens with this text in it. Press Return there.");
    expect(html).toContain('rows="4"');
  });
  it("a text too long to open with can only be copied", () => {
    const { words } = custom({ at: "ready", prompt: "x".repeat(501) });
    expect(words).toContain("Copy the text Back Too long to open with it. Copy it.");
    expect(words).not.toContain("Open Claude Code");
    expect(custom({ at: "ready", prompt: "x".repeat(500) }).words).toContain("Open Claude Code");
  });
  it("says that it copied, and why nothing opened", () => {
    expect(custom({ at: "ready", prompt: "x", copied: true }).words).toContain("Open Claude Code Copied Back Copied. Paste it in your agent.");
    const { html } = custom({ at: "ready", prompt: "x", problem: "Claude Code did not open. Copy the text and paste it there." });
    expect(html).toContain('<span role="alert" class="amber">Claude Code did not open. Copy the text and paste it there.</span>');
  });
  it("waits, with a way back and a way out", () => {
    expect(custom({ at: "waits" }).words).toBe("Waiting for Claude Code. Press Return in Claude Code, and answer what it asks. The card shows here when it is ready. Nothing opened? Stop waiting");
  });
  it("inside a card: Change and Add an action ask their own question, and can be closed", () => {
    const open = (o: Partial<Box>) => card("Google Calendar", { more: [[["box", appBox("Google Calendar")], box({ open: true, ...o })]] });
    const change = open({});
    expect(change.words).toMatch(/What it does What should be different\? Continue Cancel$/); // Change is what is open
    expect(change.html).toContain('placeholder="Also let them see a busy week"');
    const more = open({ add: true });
    expect(more.words).toMatch(/What it does Change What else should people be able to request\? Continue Cancel$/);
    expect(more.html).toContain('placeholder="See how busy my week is"');
    expect(open({ at: "waits" }).words).toContain("answer what it asks. This card changes when it is ready. Nothing opened? Stop waiting");
  });
  it("frames the words: an app of Import is set up anew from the picks, a proposal is changed", () => {
    const end = "Ask me if something is not clear. Then send it to hop.";
    expect(changeText("Google Calendar", false, ["find a free slot", "read event titles"], "Also let them see a busy week."))
      .toBe(`Set up a custom resource in hop called “Google Calendar”: find a free slot, read event titles. And: Also let them see a busy week.\n\n${end}`);
    expect(changeText("Google Calendar", false, [], "let them see a busy week")).toBe(`Set up a custom resource in hop called “Google Calendar”: let them see a busy week.\n\n${end}`);
    expect(changeText("Launch list", true, ["see what is done"], "no names")).toBe(`Change my hop resource “Launch list”: no names.\n\nKeep the other actions as they are. ${end}`);
  });
  it("is as high as its text, to 12 lines", () => {
    expect([rowsOf("a"), rowsOf("a\n\nb"), rowsOf("x".repeat(89)), rowsOf("a\n".repeat(30))]).toEqual([1, 3, 2, 12]);
  });
});
