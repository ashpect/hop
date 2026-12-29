// The resource card's rules (hop-design.md 5.13): what each adapter makes of an
// app of Claude Code and of a proposal, what is picked at first, the field, the
// amber line and the button that counts.
import { describe, expect, it } from "vitest";
import { makeWorld } from "../api/fixtures";
import type { Integration, IntegrationState, Proposal } from "../api/types";
import { ADDING, addWords, cardNow, firstPicks, fromApp, fromProposal, isOfApp, justAdded, proposedBy } from "./card";

const NOW = Date.parse("2026-12-10T11:43:00Z");
const world = makeWorld({ now: () => NOW });
await world.api.welcomeDone(); // Maya's first day
const apps = (await world.api.integrations()).integrations;
const cal = apps.find((a) => a.id === "google-calendar")!;
const drive = apps.find((a) => a.id === "google-drive")!;
const day = makeWorld({ now: () => NOW }).api;
const { resources } = await day.resources();
const uber = await day.proposal("p-hermes-uber");
const notion = await day.proposal("p-claude-notion");
const as = (state: IntegrationState, o: Partial<Integration> = {}) => fromApp({ ...cal, state, ...o });

describe("an app of Claude Code", () => {
  it("each state has its words", () => {
    expect(as("offer")).toMatchObject({ state: "pick", sub: "Ready to add", byAgent: false });
    expect(as("offer", { by: "claude" })).toMatchObject({ state: "pick", sub: "Suggested by your Claude Code", byAgent: true });
    expect(as("unknown")).toMatchObject({ state: "unknown", sub: "hop has nothing ready for it yet", problem: false });
    expect(as("looking")).toMatchObject({ state: "looking", sub: "Your Claude Code is looking at what fits" });
    expect(as("adding")).toMatchObject({ state: "adding", sub: "About half a minute. You can leave this page." });
    expect(as("waiting")).toMatchObject({ state: "waits", sub: "It waits on Home." });
  });
  it("a problem stands in place of where the card comes from", () => {
    const problem = "hop could not set up Google Calendar. Check that it is connected in Claude Code, then try again.";
    expect(as("failed", { problem })).toMatchObject({ state: "pick", sub: problem, problem: true });
    const none = "Your Claude Code found nothing that fits. Say what you want under Custom.";
    expect(as("unknown", { problem: none })).toMatchObject({ state: "unknown", sub: none, problem: true });
    expect(as("added", { problem })).toMatchObject({ state: "added", sub: problem, problem: true });
  });
  it("added: what is on, and its page once the server's id is known", () => {
    const r = resources.find((x) => x.id === "res-uber")!; // get ride status on, book a cab off
    expect(fromApp({ ...cal, state: "added" }, r)).toMatchObject({ state: "added", sub: "Get ride status", open: "/resources/res-uber" });
    expect(fromApp({ ...cal, state: "added" }, { ...r, actions: r.actions.map((a) => ({ ...a, on: false })) }).sub).toBe("Every action is off");
    expect(fromApp({ ...cal, state: "added" })).toMatchObject({ name: "Google Calendar", sub: "", open: undefined });
  });
  it("added: by the name its resource really has", () => {
    const r = { ...resources.find((x) => x.id === "res-calendar")!, name: "Google Calendar (2)" };
    expect(fromApp({ ...cal, state: "added" }, r).name).toBe("Google Calendar (2)");
    expect(fromApp(cal, r).name).toBe("Google Calendar");
    // one Claude Code set up on the app, under a name of its own: this is still the app's card
    expect(fromApp({ ...cal, state: "added" }, { ...r, name: "Client meetings" })).toMatchObject({ name: "Google Calendar", open: "/resources/res-calendar" });
    expect(fromApp({ ...cal, state: "added" }, { ...r, name: "Google Calendar (Priya)" }).name).toBe("Google Calendar");
    expect(fromApp({ ...cal, state: "added" }, { ...r, name: "Google Calendar 2" }).name).toBe("Google Calendar");
  });
  it("takes what is picked at first from the door: nothing that changes something, nor one that waits for an empty field", () => {
    expect(cardNow(fromApp(cal), {}, null).on).toEqual(["find a free slot", "read event titles"]);
    expect(cardNow(fromApp(drive), {}, null).on).toEqual(["list recent files"]);
  });
});

describe("the card as the owner has it", () => {
  const c = fromApp(cal);
  it("counts what is picked, in the order of the chips", () => {
    expect(cardNow(c, { "read event titles": false }, null).on).toEqual(["find a free slot"]);
    expect(cardNow(c, { "add an event": true, "find a free slot": false }, null).on).toEqual(["read event titles", "add an event"]);
    expect([addWords(1), addWords(2)]).toEqual(["Add 1 action", "Add 2 actions"]);
  });
  it("warns only while an action that changes something is picked, in its own words or in general ones", () => {
    expect(cardNow(c, {}, null).warn).toBe("");
    expect(cardNow(c, { "add an event": true }, null).warn).toBe("With “Add an event”, people you allow can put events in your calendar.");
    const plain = fromApp({ ...cal, actions: cal.actions!.map((a) => ({ ...a, effect: undefined })) });
    expect(cardNow(plain, { "add an event": true }, null).warn).toBe("With “Add an event”, people you allow can change something in Google Calendar.");
  });
  it("has the field only while a picked action needs it, and says what is missing", () => {
    expect(cardNow(c, {}, null)).toMatchObject({ asks: true, value: "maya@example.com", missing: "" });
    expect(cardNow(c, {}, " ")).toMatchObject({ asks: true, missing: "Type the Google address of your calendar first." });
    expect(cardNow(c, { "find a free slot": false }, "")).toMatchObject({ asks: false, missing: "" });
    const file = fromApp(drive);
    expect(cardNow(file, {}, null).asks).toBe(false);
    expect(cardNow(file, { "ask about a file": true }, null)).toMatchObject({ asks: true, value: "", missing: "Paste the link of the file first." });
  });
  it("says what an action gives when an older draft has no line for it", () => {
    const [a] = cal.actions!;
    expect(fromApp({ ...cal, actions: [{ ...a, does: undefined }] }).actions[0].does).toBe("slots: a list of start and end times");
    expect(c.actions[0].does).toBe("Returns available time slots for a given date and duration.");
  });
});

describe("a proposal", () => {
  const card = (p: Proposal, o: Partial<Parameters<typeof fromProposal>[1]> = {}) => fromProposal(p, { now: NOW, resources, online: true, ...o });
  it("picks a new action unless it changes something, and a kept one as its switch is now", () => {
    expect(firstPicks(notion)).toEqual(["read my project page"]);
    expect(firstPicks(uber)).toEqual(["get ride status"]);
    const r = resources.find((x) => x.id === "res-uber")!;
    const flipped = { ...r, actions: r.actions.map((a) => ({ ...a, on: !a.on })) };
    const same = uber.actions.map((a) => ({ ...a, anew: undefined }));
    expect(firstPicks({ actions: same }, flipped)).toEqual(["book a cab"]);
    expect(firstPicks({ actions: [{ ...uber.actions[0], name: "rate the driver" }, ...same] }, flipped)).toEqual(["rate the driver", "book a cab"]);
  });
  it("picks an action that starts anew as a new one: not when it changes something, though it did so before and is on", () => {
    const r = resources.find((x) => x.id === "res-uber")!; // the change makes book a cab call something else
    const on = { ...r, actions: r.actions.map((a) => ({ ...a, on: true })) };
    expect(uber.actions.map((a) => !!a.anew)).toEqual([false, true]);
    expect(firstPicks(uber, on)).toEqual(["get ride status"]);
    expect(firstPicks({ actions: [{ ...uber.actions[0], anew: true }] }, on)).toEqual(["get ride status"]); // it changes nothing
  });
  it("never picks an action the owner switched off, also when it starts anew", () => {
    const r = resources.find((x) => x.id === "res-uber")!;
    const off = { ...r, actions: r.actions.map((a) => ({ ...a, on: false })) };
    expect(firstPicks({ actions: uber.actions.map((a) => ({ ...a, anew: true })) }, off)).toEqual([]);
  });
  it("carries what changed in an action to its card", () => {
    expect(card(uber).actions.map((a) => a.changed)).toEqual([undefined, uber.actions[1].changed]);
  });
  it("does not pick a kept action that changes something only from now on, though it is on", () => {
    const r = resources.find((x) => x.id === "res-uber")!; // get ride status: on, and changes nothing yet
    const now = { actions: [{ ...uber.actions[0], changes: true }] };
    expect(firstPicks(now, r)).toEqual([]);
    expect(firstPicks(now, { ...r, setup: undefined })).toEqual([]); // nobody can say what it did before
    expect(firstPicks(now, { ...r, setup: { ...r.setup!, actions: now.actions } })).toEqual(["get ride status"]);
  });
  it("has the notes of a change while it waits, and none after", () => {
    expect(card(uber).notes).toEqual(uber.notes);
    expect(uber.notes).toHaveLength(3);
    expect(card(uber, { rejected: true }).notes).toBeUndefined();
    expect(card({ ...uber, state: "approved" }, { approved: true }).notes).toBeUndefined();
  });
  it("says where it comes from, and that a card's own box changed it", () => {
    expect(card(notion)).toMatchObject({ state: "pick", sub: "From Notion. Proposed by Claude Code, 2h ago", byAgent: true, known: true });
    expect(card(uber).sub).toBe("From Uber. Change proposed by Hermes, 4 days ago");
    expect(proposedBy({ ...notion, created_at: "2026-12-10T11:42:50Z" }, true, NOW)).toBe("Changed by Claude Code, just now");
    expect(proposedBy({ ...notion, server_words: undefined }, false, NOW)).toBe("Proposed by Claude Code, 2h ago"); // from an older server
  });
  it("added here: Setting up until its resource shows, then Added with its page", () => {
    const p: Proposal = { ...notion, state: "approved" };
    expect(card(p, { approved: true })).toMatchObject({ state: "adding", sub: ADDING });
    // by the name its resource really has: another resource was called Notion first
    const r = { ...resources[0], id: "res-new", name: "Notion (2)", setup: { ...resources.find((x) => x.setup)!.setup!, proposal_id: p.id } };
    expect(card(p, { approved: true, resources: [r] })).toMatchObject({ name: "Notion (2)", state: "added", open: "/resources/res-new" });
  });
  it("added here with its device away: says when it shows", () => {
    const c = card({ ...notion, state: "approved" }, { approved: true, online: false });
    expect(c).toMatchObject({ state: "added", sub: "It shows in Resources once MacBook is back." });
    expect(c.open).toBeUndefined();
  });
  it("added here and never set up: Setting up ends after two minutes, unless its device is away", () => {
    const p: Proposal = { ...notion, state: "approved", decided_at: "2026-12-10T11:41:30Z" };
    expect(card(p, { approved: true })).toMatchObject({ state: "adding", sub: ADDING });
    const old = { ...p, decided_at: "2026-12-10T11:41:00Z" };
    expect(card(old, { approved: true })).toMatchObject({ state: "answered", sub: "Approved." });
    expect(card(old, { approved: true, online: false }).sub).toBe("It shows in Resources once MacBook is back.");
    expect([justAdded(undefined, NOW), justAdded(notion, NOW), justAdded(p, NOW), justAdded(old, NOW)]).toEqual([true, true, true, false]);
  });
  it("rejected, and one that no longer waits", () => {
    expect(card(notion, { rejected: true })).toMatchObject({ state: "rejected", sub: "Rejected" });
    expect(card({ ...notion, state: "denied" })).toMatchObject({ state: "rejected", sub: "Rejected" });
    const lines: [Proposal["state"], string][] = [["approved", "Approved."], ["replaced", "A newer one from Claude Code took its place."], ["gone", "Its device was removed."]];
    for (const [state, sub] of lines) expect(card({ ...notion, state })).toMatchObject({ state: "answered", sub });
  });
  it("stands in an app's place only with the app's name on that app", () => {
    expect(isOfApp(notion, "Notion")).toBe(true);
    expect(isOfApp({ ...notion, name: "notion" }, "Notion")).toBe(true);
    expect(isOfApp({ ...notion, name: "Launch list" }, "Notion")).toBe(false);
    expect(isOfApp({ ...notion, server_words: "Slack" }, "Notion")).toBe(false);
    expect(isOfApp({ ...notion, server_words: undefined }, "Notion")).toBe(false); // from an older server
  });
});
