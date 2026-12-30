// The fixtures world changes on Allow, Deny, Revoke and a switch the way the
// server does (docs/internals.md parts 2 and 3), so every room can be
// looked at and tried with no server.
import { describe, expect, it, vi } from "vitest";
import { changeText, customText } from "../lib/words";
import { makeWorld, told } from "./fixtures";

const NOW = Date.parse("2026-12-10T11:43:00Z");
const world = () => makeWorld({ now: () => NOW }).api;

describe("the sample world (hop-design.md 9)", () => {
  it("has four requests waiting, newest first, as the owner sees them", async () => {
    const { requests, connections } = await world().waiting();
    expect(requests.map((r) => r.sentence.text)).toEqual([
      "Dev Mehta's agent is requesting to read project-atlas for 1 hour",
      "Sana Kapoor's agent is requesting to get ride status on Uber for 2 hours",
      "Priya Nair's agent is requesting to read event titles on Calendar once",
      "Aditya Rao's agent is requesting to ask about client-notes.md once",
    ]);
    expect(requests.map((r) => r.allow_words)).toEqual(["1 hour", "2 hours", "once", "once"]);
    expect(requests[0].device.name).toBe("Home server");
    expect(requests[3].inputs.question).toBe("What is client A's timeline?");
    expect(connections.map((c) => c.username)).toEqual(["zara"]); // a wish to connect (05 open point 4)
  });
  it("has four things open, soonest to end first, forever last", async () => {
    const { grants } = await world().grants();
    expect(grants.map((g) => g.line!.text)).toEqual([
      "Aditya Rao can read event titles on your Calendar",
      "Priya Nair can get ride status on your Uber",
      "Ashish Gupta can ask about your client-notes.md",
      "Aditya Rao can find a free slot on your Calendar",
    ]);
    expect(grants[0].made_by).toBe("rule");
    expect(grants[3].ends_at).toBeNull();
  });
  it("answers with the owner's and the rules' decisions since a moment", async () => {
    const { items } = await world().activity({ side: "in", basis: "owner,rule", since: "2026-12-10T00:00:00Z" });
    expect(items.map((i) => i.line.text)).toEqual([
      "You allowed Priya Nair to get ride status on Uber",
      "Your rule allowed Aditya Rao to read event titles on Calendar",
      "You denied Dev Mehta write on project-atlas",
    ]);
    expect(items[1].rule?.name).toBe("aditya-calendar-read-event-titles-allow-7");
  });
});

describe("the agents' own requests (custom resources contract 7.10)", () => {
  it("has 7 waiting: 4 from people and 3 from agents, newest first", async () => {
    const { requests, proposals } = await world().waiting();
    expect(requests).toHaveLength(4);
    expect(proposals!.map((p) => [p.sentence.text, p.device.name, p.created_at])).toEqual([
      ["Claude Code is requesting to add Notion", "MacBook", "2026-12-10T09:43:00Z"],
      ["Hermes is requesting to change Uber", "MacBook", "2026-12-06T11:43:00Z"],
      ["Claude Code is requesting to add Calendar", "Home server", "2026-12-05T11:43:00Z"],
    ]);
    expect(proposals![0].sentence.parts).toEqual([
      { t: "Claude Code", m: "who" }, { t: " is requesting to " }, { t: "add", m: "act" }, { t: " " }, { t: "Notion", m: "res" }]);
  });
  it("opens one, with its actions in hop's words", async () => {
    const api = world();
    const notion = await api.proposal("p-claude-notion");
    expect(notion).toMatchObject({ state: "waiting", resource: null, notes: [], server_words: "Notion",
      tried_words: "Tried on MacBook with sample values. Each call was stopped before it was sent." });
    expect(notion.actions[0]).toMatchObject({ name: "read my project page", tool: "notion-fetch", arguments: { id: "project-atlas" }, needs: { kind: "nothing" },
      needs_words: "Nothing", gives_words: "summary: a short summary of the page", tool_words: "Calls notion-fetch in Notion once, the same way each time.", changes_words: "" });
    const uber = await api.proposal("p-hermes-uber");
    expect(uber).toMatchObject({ kind: "change", resource: { id: "res-uber", name: "Uber" },
      notes: ["Uber keeps working as it is until you approve.", "Every grant and rule on get ride status stays.",
        "book a cab does something else now. Every grant on it ends, and every rule that allows it. A rule that blocks it stays."] });
    expect(uber.actions.map((a) => [!!a.anew, a.changed?.[0]])).toEqual([[false, undefined], [true, 'In the call, stop_at is "confirmation". Before: not there.']]);
    expect(uber.actions.map((a) => [a.name, a.changes_words])).toEqual([["get ride status", ""], ["book a cab", "This action changes something in Uber."]]);
    expect(uber.actions[1]).toMatchObject({ param_words: [{ name: "pickup", words: "one of Home, Office or Airport" }, { name: "drop", words: "one of Home, Office or Airport" }],
      tool_words: "Calls book_ride in Uber once. hop fills in pickup and drop from the request." });
    await expect(api.proposal("nope")).rejects.toMatchObject({ status: 404, message: "proposal not found" });
  });
  it("gives each custom resource its setup, and Uber the change that waits", async () => {
    const { resources } = await world().resources();
    const cal = resources.find((r) => r.name === "Calendar")!;
    expect(cal.setup).toMatchObject({ agent: "Claude Code", server_words: "Google Calendar", waiting: null });
    expect(cal.setup!.actions[1].param_words).toEqual([{ name: "day", words: "a date, from today to 60 days ahead" }, { name: "length", words: "one of 15, 30 or 60" }]);
    expect(cal.setup!.actions.map((a) => a.needs)).toEqual(cal.actions.map((a) => a.needs));
    expect(resources.find((r) => r.name === "Uber")!.setup!.waiting).toBe("p-hermes-uber");
    expect(resources.find((r) => r.name === "client-notes.md")!.setup).toBeNull();
  });
  it("approving an add puts the resource on its device with every action on", async () => {
    const api = world();
    const { proposal } = await api.decideProposal("p-claude-notion", "approve");
    expect(proposal).toMatchObject({ state: "approved", decided_at: "2026-12-10T11:43:00Z" });
    expect((await api.waiting()).proposals!.map((p) => p.id)).toEqual(["p-hermes-uber", "p-home-calendar"]);
    const notion = (await api.resources()).resources.find((r) => r.name === "Notion")!;
    expect(notion).toMatchObject({ kind: "custom", about: "Set up by Claude Code", device: { name: "MacBook" }, setup: { proposal_id: "p-claude-notion", waiting: null } });
    expect(notion.actions.map((a) => [a.name, a.on])).toEqual([["read my project page", true]]);
    await expect(api.decideProposal("p-claude-notion", "deny")).rejects.toMatchObject({ status: 409, message: "this proposal is no longer waiting" });
  });
  it("approving with picks switches on what is picked and nothing else, a kept action too", async () => {
    const api = world();
    await expect(api.decideProposal("p-hermes-uber", "deny", ["book a cab"])).rejects.toMatchObject({ status: 400, message: "on goes with approve" });
    await expect(api.decideProposal("p-hermes-uber", "approve", [])).rejects.toMatchObject({ status: 400, message: "pick at least one action" });
    await expect(api.decideProposal("p-hermes-uber", "approve", ["fly"])).rejects.toMatchObject({ status: 400, message: "on names an action this proposal does not have" });
    await api.decideProposal("p-hermes-uber", "approve", ["book a cab"]);
    expect((await api.resources()).resources.find((r) => r.id === "res-uber")!.actions.map((a) => [a.name, a.on])).toEqual([["get ride status", false], ["book a cab", true]]);
  });
  it("approving a change swaps the setup and keeps the switches; denying changes nothing", async () => {
    const api = world();
    const before = (await api.resources()).resources.find((r) => r.id === "res-uber")!;
    await api.decideProposal("p-hermes-uber", "deny");
    const denied = (await api.resources()).resources.find((r) => r.id === "res-uber")!;
    expect(denied).toEqual({ ...before, setup: { ...before.setup!, waiting: null } });
    const other = world();
    await other.decideProposal("p-hermes-uber", "approve");
    const uber = (await other.resources()).resources.find((r) => r.id === "res-uber")!;
    expect(uber.setup).toMatchObject({ proposal_id: "p-hermes-uber", waiting: null });
    expect(uber.setup!.actions[1].prompt).toContain("Stop at the confirmation screen");
    expect(uber.actions.map((a) => [a.name, a.on])).toEqual([["get ride status", true], ["book a cab", false]]);
    await expect(other.decideProposal("p-hermes-uber", "maybe" as "deny")).rejects.toMatchObject({ status: 400, message: "answer must be approve or deny" });
  });
  it("a removed device's waiting requests are gone", async () => {
    const api = world();
    await api.removeDevice("dev-macbook");
    expect((await api.waiting()).proposals!.map((p) => p.id)).toEqual(["p-home-calendar"]);
    expect((await api.proposal("p-claude-notion")).state).toBe("gone");
  });
  it("a device that joined in the last 24 hours stays in joined once it is removed, and older ones are not there", async () => {
    const { api, state } = makeWorld({ now: () => NOW });
    state.devices[2].created_at = new Date(NOW - 23 * 60 * 60_000).toISOString();
    await api.removeDevice("dev-iphone");
    const { devices, joined } = await api.devices();
    expect(devices.map((d) => d.name)).toEqual(["MacBook", "Home server"]);
    expect(joined).toEqual([{ id: "dev-iphone", name: "iPhone", created_at: state.devices[2].created_at, removed: true }]);
  });
  it("an add whose name is taken says the name it gets, and one of a device that is away does not show yet", async () => {
    const api = world();
    expect(await api.proposal("p-home-calendar")).toMatchObject({ kind: "add", resource: null, tried_words: "Tried on Home server with sample values. Each call was stopped before it was sent.",
      notes: ["You already have Calendar, so this one will be called Calendar (2)."] });
    await api.decideProposal("p-home-calendar", "approve");
    expect((await api.resources()).resources.filter((r) => r.name.startsWith("Calendar")).map((r) => r.id)).toEqual(["res-calendar"]);
  });
  it("approving a change ends what was given on an action that starts anew, and nothing else", async () => {
    const { api, state } = makeWorld({ now: () => NOW });
    const given = { holder: "dev", resource: "res-uber", period: "forever" as const, created_at: "2026-12-10T10:00:00Z", ends_at: null, used: false, ended: false, made_by: "rule" as const, rule: 90 };
    state.grants.push({ ...given, id: 90, action: "book a cab" }, { ...given, id: 91, action: "get ride status" });
    state.rules.push({ ...state.rules.find((r) => r.id === 14)!, id: 90, person: "dev", access: "allow" });
    state.requests.push({ ...state.requests.find((r) => r.id === "w-sana-uber")!, id: "w-dev-cab", person: "dev", action: "book a cab" });
    await api.decideProposal("p-hermes-uber", "approve", ["get ride status"]);
    expect([90, 91].map((id) => state.grants.find((g) => g.id === id)!.ended)).toEqual([true, false]);
    expect([90, 14].map((id) => !!state.rules.find((r) => r.id === id)!.revoked_at)).toEqual([true, false]); // the block stays
    const [asked] = (await api.activity({ id: "w-dev-cab" })).items;
    expect(asked).toMatchObject({ state: "denied", reason: "changed", told: "This action has changed since you asked. Look at hop_offers again, then send a new request." });
    expect((await api.activity({ id: "w-sana-uber" })).items[0].state).toBe("waiting");
    expect((await api.resources()).resources.find((r) => r.id === "res-uber")!.setup!.actions[1]).not.toHaveProperty("changed");
  });
});

describe("Maya's first day, and what her Claude Code adds (hop-design.md 9)", () => {
  const first = async (pace?: number) => {
    const api = makeWorld({ now: () => NOW, pace }).api;
    await api.welcomeDone();
    return api;
  };
  const item = async (api: Awaited<ReturnType<typeof first>>, id: string) => (await api.integrations()).integrations.find((i) => i.id === id)!;

  it("starts at the end of setting up: one device, nobody connected, two files of the hop folder", async () => {
    const api = await first();
    expect((await api.devices()).devices.map((d) => [d.name, d.agents.map((a) => a.name)])).toEqual([["MacBook", ["Claude Code"]]]);
    expect(await api.connections()).toEqual({ connections: [] });
    expect(await api.waiting()).toEqual({ requests: [], connections: [], proposals: [] });
    expect((await api.resources()).resources.map((r) => r.name)).toEqual(["client-notes.md", "design-drafts"]);
    expect((await api.integrations()).integrations.map((i) => [i.name, i.state, i.by, i.field?.value])).toEqual([
      ["Google Calendar", "offer", "hop", "maya@example.com"], ["Google Drive", "offer", "hop", ""], ["Notion", "unknown", undefined, undefined], ["Slack", "unknown", undefined, undefined]]);
  });
  it("on any other day an app stands as its resources and proposals do", async () => {
    const { integrations } = await world().integrations();
    expect(integrations.map((i) => [i.name, i.state, i.resource_id])).toEqual([
      ["Google Calendar", "added", "res-calendar"], ["Google Drive", "offer", undefined], ["Notion", "waiting", undefined], ["Slack", "unknown", undefined]]);
  });
  it("adds an app with the picks on and the rest off, leaving out what nobody gave a value for", async () => {
    const api = await first();
    await api.addIntegration("google-calendar", ["read event titles"], "maya@example.com");
    const cal = (await api.resources()).resources.find((r) => r.name === "Google Calendar")!;
    expect(cal.actions.map((a) => [a.name, a.on])).toEqual([["find a free slot", false], ["read event titles", true], ["add an event", false]]);
    expect(cal.setup!.actions[0].arguments).toMatchObject({ attendeeEmails: ["maya@example.com"] });
    expect(await item(api, "google-calendar")).toEqual({ id: "google-calendar", name: "Google Calendar", state: "added", resource_id: cal.id });
    await api.addIntegration("google-drive", ["list recent files"], "");
    expect((await api.resources()).resources.find((r) => r.name === "Google Drive")!.actions.map((a) => a.name)).toEqual(["list recent files"]);
  });
  it("refuses as the door does", async () => {
    const api = await first();
    const no = (go: Promise<unknown>, status: number, message: string) => expect(go).rejects.toMatchObject({ status, message });
    await no(api.addIntegration("trello", ["x"], ""), 400, "unknown integration");
    await no(api.addIntegration("google-drive", [], ""), 400, "Pick an action first.");
    await no(api.addIntegration("google-drive", ["fly"], ""), 400, "on names an action this app does not have");
    await no(api.addIntegration("google-drive", ["ask about a file"], ""), 400, "Paste the link of the file first.");
    await no(api.addIntegration("google-drive", ["ask about a file"], "my file"), 400, "That is not the link of a file in Google Drive.");
    await no(api.openClaude("x".repeat(501)), 400, "Too long to open with it. Copy it.");
    await api.disconnectAgent("claude-code");
    await no(api.integrations(), 409, "Claude Code is not connected on this device.");
  });
  it("suggests, adds and proposes in the canvas's time, and Stop stops", async () => {
    vi.useFakeTimers();
    const api = await first(1);
    await api.suggestActions("notion");
    await api.suggestActions("slack");
    await api.stopSuggesting("slack");
    expect([(await item(api, "notion")).state, (await item(api, "slack")).state]).toEqual(["looking", "unknown"]);
    await vi.advanceTimersByTimeAsync(1800);
    expect(await item(api, "notion")).toMatchObject({ state: "offer", by: "claude", field: { label: "Link of the Notion list to share" } });
    expect((await item(api, "notion")).actions!.map((a) => [a.name, a.picked, !!a.asks])).toEqual([["list what is in it", true, true], ["see what is due", true, true], ["add an item", false, true]]);
    expect((await item(api, "slack")).state).toBe("unknown");
    await api.addIntegration("google-drive", ["list recent files"], "");
    expect((await item(api, "google-drive")).state).toBe("adding");
    await vi.advanceTimersByTimeAsync(1800);
    expect((await item(api, "google-drive")).state).toBe("added");
    vi.useRealTimers();
  });
  it("proposes what a text asks for: an idea, the same one changed, an app with one action more", async () => {
    const api = await first();
    const open = async (text: string) => {
      await api.openClaude(text);
      return (await api.waiting()).proposals!;
    };
    const [list] = await open(customText("my launch list"));
    expect(list).toMatchObject({ name: "Launch list", server_words: "Notion", kind: "add", agent: "Claude Code" });
    const [changed, ...rest] = await open(changeText("Launch list", true, [], "no days"));
    expect(rest).toEqual([]); // it took the older one's place
    expect(changed).toMatchObject({ name: "Launch list", key: list.key });
    expect(changed.id).not.toBe(list.id);
    expect((await api.proposal(list.id)).state).toBe("replaced");
    const cal = (await open(changeText("Google Calendar", false, ["find a free slot"], "a busy week"))).find((p) => p.name === "Google Calendar")!;
    expect((await api.proposal(cal.id)).actions.map((a) => a.name)).toEqual(["find a free slot", "read event titles", "add an event", "see a busy week"]);
    await api.decideProposal(cal.id, "approve", ["see a busy week"]);
    expect((await api.resources()).resources.find((r) => r.name === "Google Calendar")!.actions.filter((a) => a.on).map((a) => a.name)).toEqual(["see a busy week"]);
  });
});

describe("the told sentences (words.Told)", () => {
  it("says a take back, a run out of time and a result not picked up word for word", () => {
    expect(told("taken_back")).toBe("Taken back by the asker.");
    expect(told("timeout")).toBe("The request ran out of time on the owner's device. Nothing was sent.");
    expect(told("not_delivered")).toBe("The result was not picked up within 24 hours.");
    expect(told("something new")).toBe("Denied by the owner.");
  });
  it("never says that nothing happened when the call may have gone out", () => {
    const check = "It may have gone through, so check before you send it again.";
    expect(told("run", true)).toBe(`The request could not be completed. ${check}`);
    expect(told("timeout", true)).toBe(`The request ran out of time on the owner's device. ${check}`);
    expect(told("taken_back", true)).toBe(`Taken back by the asker. ${check}`);
    expect(told("not_delivered", true)).toBe("The result was not picked up within 24 hours.");
  });
});

describe("Allow (decision 2, contract 3.5)", () => {
  it("makes a grant for the asked period, runs the request, and takes the card away", async () => {
    const api = world();
    const { request } = await api.decide("w-sana-uber", "allow");
    expect(request).toMatchObject({ state: "ran", basis: "owner", reason: null, told: null });
    expect(request.line.text).toBe("You allowed Sana Kapoor to get ride status on Uber");
    expect(request.grant).toMatchObject({ period: "span", made_by: "owner", live: true, ends_at: "2026-12-10T13:43:00Z" });
    expect((await api.waiting()).requests.map((r) => r.id)).not.toContain("w-sana-uber");
    expect((await api.grants({ person: "sana" })).grants.map((g) => g.action)).toEqual(["get ride status"]);
    const uber = (await api.resources()).resources.find((r) => r.name === "Uber")!;
    expect(uber.actions.find((a) => a.name === "get ride status")!.held).toBe(2);
    expect(uber.shared).toBe(2);
  });
  it("keeps the grant when the device cannot be reached, and nothing runs (Ex16)", async () => {
    const api = world();
    const { request } = await api.decide("w-dev-atlas", "allow");
    expect(request).toMatchObject({ state: "failed", reason: "unreachable", told: "The owner's device cannot be reached right now." });
    expect(request.grant?.live).toBe(true);
    expect((await api.grants({ person: "dev" })).grants).toHaveLength(1);
  });
  it("uses a once grant up on its one run", async () => {
    const api = world();
    const { request } = await api.decide("w-priya-cal", "allow");
    expect(request.state).toBe("ran");
    expect(request.grant).toMatchObject({ period: "once", live: false });
    expect((await api.grants({ person: "priya" })).grants.map((g) => g.action)).toEqual(["get ride status"]);
  });
  it("answers a question", async () => {
    const { request } = await world().decide("w-aditya-notes", "allow");
    expect(request.result).toEqual({ kind: "text", text: "Client A's launch is planned for 14 March." });
  });
});

describe("how many requests one person may have open", () => {
  it("starts at 10, keeps the owner's number, and refuses one out of range", async () => {
    const api = world();
    expect((await api.me()).max_open).toBe(10);
    expect(await api.setMaxOpen(2)).toMatchObject({ username: "maya", max_open: 2 });
    for (const bad of [0, 301, 2.5]) await expect(api.setMaxOpen(bad)).rejects.toMatchObject({ status: 400, message: "Requests at once must be a whole number from 1 to 300." });
    expect((await api.me()).max_open).toBe(2);
  });
});

describe("Deny", () => {
  it("refuses and logs, and makes no grant", async () => {
    const api = world();
    const { request } = await api.decide("w-aditya-notes", "deny");
    expect(request).toMatchObject({ state: "denied", reason: "owner", basis: "owner", grant: null, told: "Denied by the owner." });
    expect(request.line.text).toBe("You denied Aditya Rao ask on client-notes.md");
    expect((await api.waiting()).requests).toHaveLength(3);
    expect((await api.grants({ person: "aditya", resource: "res-notes" })).grants).toHaveLength(0);
  });
  it("answers 409 when the request was already answered", async () => {
    const api = world();
    await api.decide("w-dev-atlas", "deny");
    await expect(api.decide("w-dev-atlas", "allow")).rejects.toMatchObject({ status: 409, message: "this request was already answered" });
    await expect(api.decide("nope", "allow")).rejects.toMatchObject({ status: 404, message: "request not found" });
  });
});

describe("Revoke (decisions 14, 25)", () => {
  it("ends a grant at once", async () => {
    const api = world();
    expect(await api.revokeGrant(41)).toEqual({ status: "revoked" });
    expect((await api.grants()).grants.map((g) => g.id)).toEqual([38, 30, 39]);
    expect((await api.resources()).resources.find((r) => r.name === "Uber")!.shared).toBe(0);
    // Activity keeps the line; its grant is no longer live
    const { items } = await api.activity({ id: "a-priya-uber" });
    expect(items[0].grant?.live).toBe(false);
  });
  it("revoking a rule ends the grants it made and says what follows", async () => {
    const api = world();
    expect(await api.revokeRule(7)).toEqual({
      status: "revoked", sentence: "Aditya's grant on Calendar ended with it. Aditya's requests will come to you again.",
    });
    expect((await api.grants({ person: "aditya" })).grants.map((g) => g.id)).toEqual([39]);
  });
  it("Revoke everything ends every grant and every allow rule, deny rules stay (decision 25)", async () => {
    const api = world();
    expect(await api.revokeEverything("aditya")).toEqual({ grants_ended: 2, rules_revoked: 3 });
    expect((await api.grants({ person: "aditya" })).grants).toEqual([]);
    const aditya = (await api.rules()).rules.filter((r) => r.person.username === "aditya");
    expect(aditya.filter((r) => r.status === "active" && !r.ended)).toEqual([]);
    // what others hold is untouched, and so is what waits from him
    expect((await api.grants()).grants.map((g) => g.person.username)).toEqual(["priya", "ashish"]);
    expect((await api.waiting()).requests.map((r) => r.person.username)).toContain("aditya");
    // Sana: one allow rule ends, the rule that blocks her stays
    expect(await api.revokeEverything("sana")).toEqual({ grants_ended: 0, rules_revoked: 1 });
    const sana = (await api.rules()).rules.filter((r) => r.person.username === "sana" && r.status === "active" && !r.ended);
    expect(sana.map((r) => [r.id, r.access])).toEqual([[3, "deny"]]);
    await expect(api.revokeEverything("nobody")).rejects.toMatchObject({ status: 404, message: "user not found" });
  });
});

describe("a switch (decision 37)", () => {
  it("makes an action requestable, and the resource counts as on", async () => {
    const api = world();
    const r = await api.switchAction("res-trip", "read", true);
    expect(r.actions.map((a) => [a.name, a.on])).toEqual([["read", true], ["ask", false], ["write", false]]);
    expect((await api.resources()).resources.filter((x) => x.actions.some((a) => a.on))).toHaveLength(10);
  });
  it("switched off, denies what waits on it and ends no grant (02 open point 3)", async () => {
    const api = world();
    await api.switchAction("res-uber", "get ride status", false);
    expect((await api.waiting()).requests.map((r) => r.id)).not.toContain("w-sana-uber");
    const { items } = await api.activity({ id: "w-sana-uber" });
    expect(items[0]).toMatchObject({ state: "denied", reason: "action_off", told: "Denied by the owner." });
    expect((await api.grants({ person: "priya" })).grants).toHaveLength(1);
  });
  it("answers 404 for what is not there", async () => {
    const api = world();
    await expect(api.switchAction("nope", "read", true)).rejects.toMatchObject({ status: 404, message: "resource not found" });
    await expect(api.switchAction("res-uber", "fly", true)).rejects.toMatchObject({ status: 404, message: "action not found" });
  });
});

describe("the local door in fixtures", () => {
  it("connects and disconnects Claude Code", async () => {
    const api = world();
    expect((await api.disconnectAgent("claude-code")).agents[0].connected).toBe(false);
    expect((await api.devices()).devices[0].agents.map((a) => a.name)).toEqual(["Hermes"]);
    expect((await api.connectAgent("claude-code")).agents[0].connected).toBe(true);
  });
  it("moves the hop folder, keeping its name, and says when it is there already", async () => {
    const api = world();
    expect((await api.localStatus()).hop_folder).toBe("/Users/maya/Desktop/hop-shared");
    expect((await api.moveFolder("/Users/maya/Documents")).hop_folder).toBe("/Users/maya/Documents/hop-shared");
    await expect(api.moveFolder("/Users/maya/Documents")).rejects.toMatchObject({ message: "The hop folder is there already." });
  });
  it("has a linked folder on the MacBook: read and ask on, no write, and where it is in the status", async () => {
    const api = world();
    const r = (await api.resources()).resources.find((x) => x.id === "res-atlas-site")!;
    expect([r.name, r.kind, r.about, r.device.name]).toEqual(["project-atlas-site", "folder", "Folder · 64 files", "MacBook"]);
    expect(r.actions.map((a) => [a.name, a.on])).toEqual([["read", true], ["ask", true]]);
    expect((await api.localStatus()).links).toEqual([{ folder: "/Users/maya/code/project-atlas-site", name: "project-atlas-site", resource_id: "res-atlas-site" }]);
  });
  it("links and unlinks a folder: a resource with read and ask comes, then goes", async () => {
    const api = world();
    expect(await api.linkFolder("/Users/maya/code/notes-app")).toEqual({ status: "linked", name: "notes-app" });
    const link = (await api.localStatus()).links!.find((l) => l.name === "notes-app")!;
    expect(link.folder).toBe("/Users/maya/code/notes-app");
    const r = (await api.resources()).resources.find((x) => x.id === link.resource_id)!;
    expect([r.name, r.kind, r.device.name]).toEqual(["notes-app", "folder", "MacBook"]);
    expect(r.actions.map((a) => [a.name, a.on])).toEqual([["read", true], ["ask", true]]);
    await expect(api.linkFolder("/Users/maya/code/notes-app")).rejects.toMatchObject({ message: "That folder is linked already.", status: 400 });
    await expect(api.linkFolder("/Users/maya/Desktop/hop-shared/drafts")).rejects.toMatchObject({ message: "That folder is in your hop folder already." });
    await expect(api.linkFolder("/Users/maya/Desktop")).rejects.toMatchObject({ message: "That folder holds your hop folder. Link a folder beside it." });

    expect(await api.unlinkFolder(link.resource_id)).toEqual({ status: "unlinked" });
    expect((await api.resources()).resources.some((x) => x.id === link.resource_id)).toBe(false);
    expect((await api.localStatus()).links!.map((l) => l.name)).toEqual(["project-atlas-site"]);
    await expect(api.unlinkFolder(link.resource_id)).rejects.toMatchObject({ message: "not a linked folder of this device", status: 404 });
    await expect(api.unlinkFolder("res-drafts")).rejects.toMatchObject({ status: 404 });
  });
  it("unlinking ends the grants on it", async () => {
    const w = makeWorld({ now: () => NOW });
    w.state.grants.push({ id: 90, holder: "dev", resource: "res-atlas-site", action: "read", period: "forever", created_at: "2026-12-10T10:00:00Z", ends_at: null, used: false, ended: false, made_by: "owner", rule: null });
    expect((await w.api.grants({ resource: "res-atlas-site" })).grants).toHaveLength(1);
    await w.api.unlinkFolder("res-atlas-site");
    expect(w.state.grants.find((g) => g.id === 90)!.ended).toBe(true);
  });
  it("copies a folder into the hop folder with read, ask and write, unless it has that name", async () => {
    const api = world();
    expect(await api.copyFolder("/Users/maya/code/notes-app")).toEqual({ status: "copied", name: "notes-app" });
    const r = (await api.resources()).resources.find((x) => x.name === "notes-app")!;
    expect(r.actions.map((a) => [a.name, a.on])).toEqual([["read", true], ["ask", true], ["write", true]]);
    await expect(api.copyFolder("/Users/maya/code/notes-app")).rejects.toMatchObject({ message: "Your hop folder already has something named notes-app.", status: 400 });
    await expect(api.copyFolder("/Users/maya/old/design-drafts")).rejects.toMatchObject({ message: "Your hop folder already has something named design-drafts." });
    expect(await api.copyFolder("/Users/maya/code/project-atlas-site")).toEqual({ status: "copied", name: "project-atlas-site" }); // a link of that name is not in it
    await expect(api.copyFolder("/Users/maya/Desktop/hop-shared/drafts")).rejects.toMatchObject({ message: "That folder is in your hop folder already." });
  });
});

describe("People and Rules in the sample world", () => {
  it("has the sample world's rules: 10 active and 15 ended", async () => {
    const { rules } = await world().rules();
    expect(rules.filter((r) => r.status === "active" && !r.ended)).toHaveLength(10);
    expect(rules).toHaveLength(25);
    expect(rules.map((r) => r.id)).toEqual([...rules.map((r) => r.id)].sort((a, b) => b - a)); // newest first
  });
  it("makes a rule in a short scripted conversation, saved only on Accept", async () => {
    const api = world();
    const first = (await api.say("let dev read project atlas", "2026-12-10T17:13:00+05:30")).conversation!;
    expect(first).toMatchObject({ state: "waiting_for_owner" });
    expect(first.messages.at(-1)).toMatchObject({ role: "hop", kind: "text", text: "For how long?" });
    const { conversation } = await api.say("for 1 hour", "2026-12-10T17:13:00+05:30");
    const card = conversation!.messages.at(-1)!.card!;
    expect(conversation!.state).toBe("waiting_for_decision");
    expect(card).toMatchObject({ kind: "add", showing: true, notes: [] });
    expect(card.sentences[0].text).toBe("Dev Mehta (dev) can read your project-atlas until [[2026-12-10T12:43:00Z]].");
    expect((await api.rules()).rules).toHaveLength(25);
    const saved = await api.acceptCard(card.id);
    expect(saved.conversation!.state).toBe("saved");
    expect(saved.conversation!.messages.at(-1)).toMatchObject({ kind: "done", text: "hop will approve Dev's read requests on project-atlas for you." });
    expect((await api.rules()).rules[0]).toMatchObject({ access: "allow", action: "read", status: "active", person: { username: "dev" } });
    // like the server, a saved conversation is not open any more
    expect((await api.conversation()).conversation).toBeNull();
    await expect(api.acceptCard(card.id)).rejects.toMatchObject({ status: 409, message: "not the card now showing" });
  });
  it("says on the card what a deny rule does to a grant, and ends it on Accept (decision 12, Ex12)", async () => {
    const api = world();
    const { conversation } = await api.say("don't let ashish ask about my client notes for 3 hours", "2026-12-10T17:13:00+05:30");
    const card = conversation!.messages.at(-1)!.card!;
    expect(card.sentences[0].text).toBe("Ashish Gupta (ashish) cannot ask about your client-notes.md until [[2026-12-10T14:43:00Z]].");
    expect(card.notes).toEqual(["This rule ends Ashish's grant to ask about client-notes.md now. It had 6 days left."]);
    expect((await api.grants({ person: "ashish" })).grants).toHaveLength(1);
    const saved = await api.acceptCard(card.id);
    expect(saved.conversation!.messages.at(-1)!.text).toBe("hop will refuse Ashish's ask requests on client-notes.md for you.");
    expect((await api.grants({ person: "ashish" })).grants).toEqual([]);
  });
  it("warns before the card when the action is off, and Edit asks what to change", async () => {
    const api = world();
    const { conversation } = await api.say("let dev write to project atlas for 2 hours", "2026-12-10T17:13:00+05:30");
    const [warn, card] = conversation!.messages.slice(-2);
    expect(warn).toMatchObject({ role: "hop", kind: "text", text: "Write is off on project-atlas, so nobody can request it yet. Save the rule anyway?" });
    expect(card.card!.sentences[0].text).toBe("Dev Mehta (dev) can write to your project-atlas until [[2026-12-10T13:43:00Z]].");
    const edited = (await api.editCard(card.card!.id)).conversation!;
    expect(edited.messages.at(-1)).toMatchObject({ role: "hop", text: "What should change?" });
    expect(edited.messages.some((m) => m.card?.showing)).toBe(false);
  });
  it("revokes rules from a remove card, all or none (01, remove_rule)", async () => {
    const api = world();
    const { conversation } = await api.say("remove my rules about sana", "2026-12-10T17:13:00+05:30");
    const card = conversation!.messages.at(-1)!.card!;
    expect(card.kind).toBe("remove");
    expect(card.sentences.map((s) => s.text)).toEqual([
      "Sana Kapoor (sana) can find a free slot on your Calendar until [[2026-12-13T11:43:00Z]].",
      "Sana Kapoor (sana) cannot read or write your project-atlas, with no end.",
    ]);
    expect(card.notes).toEqual(["Sana's requests will come to you again."]);
    await api.acceptCard(card.id);
    const sana = (await api.rules()).rules.filter((r) => r.person.username === "sana" && r.status === "active" && !r.ended);
    expect(sana).toEqual([]);
  });
  it("Edit on a saved rule: the card replaces it, and Accept revokes it with the new rule saved (04 open point 5)", async () => {
    const api = world();
    const old = "Sana Kapoor (sana) cannot read or write your project-atlas, with no end.";
    const asked = (await api.say(`Change this rule: ${old}`.replace(", with no end.", ""), "2026-12-10T17:13:00+05:30", 3)).conversation!;
    expect(asked.messages.at(-1)).toMatchObject({ role: "hop", kind: "text", text: "For how long?" });
    const { conversation } = await api.say("for 2 hours", "2026-12-10T17:13:00+05:30");
    const card = conversation!.messages.at(-1)!.card!;
    expect(card.sentences[0].text).toBe("Sana Kapoor (sana) cannot read or write your project-atlas until [[2026-12-10T13:43:00Z]].");
    expect(card.notes).toEqual([`This replaces your rule: ${old}`]);
    await api.acceptCard(card.id);
    const rules = (await api.rules()).rules;
    expect(rules.find((r) => r.id === 3)).toMatchObject({ status: "revoked" });
    expect(rules[0]).toMatchObject({ person: { username: "sana" }, access: "deny", status: "active", ends_at: "2026-12-10T13:43:00Z" });
    // a plain message, or one naming no active rule, replaces nothing
    const plain = (await api.say("don't let sana read project atlas for 1 hour", "2026-12-10T17:13:00+05:30", 3)).conversation!;
    expect(plain.messages.at(-1)!.card!.notes).toEqual([]);
  });
  it("accepts a wish to connect (05 open point 4)", async () => {
    const api = world();
    expect(await api.acceptConnection("zara")).toEqual({ username: "zara", name: "Zara Ali", state: "connected" });
    expect((await api.waiting()).connections).toEqual([]);
  });
  it("removing a connection ends grants and rules both ways and denies what waits (decision 28)", async () => {
    const api = world();
    await api.removeConnection("aditya");
    expect((await api.grants({ person: "aditya" })).grants).toEqual([]);
    expect((await api.rules()).rules.filter((r) => r.person.username === "aditya" && r.status === "active")).toEqual([]);
    expect((await api.activity({ id: "w-aditya-notes" })).items[0]).toMatchObject({ state: "denied", reason: "connection_removed", told: "You are not connected to this person." });
    await expect(api.removeConnection("aditya")).rejects.toMatchObject({ status: 404, message: "connection not found" });
  });
});

describe("the web agents of the sample world", () => {
  const names = async (api: ReturnType<typeof world>) => (await api.webAgents()).agents.map((a) => a.name);
  it("are Claude and ChatGPT, newest first as the server lists them; one more connects for each copied prompt", async () => {
    const api = world();
    expect(await names(api)).toEqual(["ChatGPT", "Claude"]);
    api.promptCopied();
    expect(await names(api)).toEqual(["Codex", "ChatGPT", "Claude"]);
    const { agents } = await api.webAgents();
    expect(agents[0]).toMatchObject({ host: "", local: true, last_asked_at: null });
    await api.disconnectWebAgent(agents[2].id);
    expect(await names(api)).toEqual(["Codex", "ChatGPT"]);
    await expect(api.disconnectWebAgent(agents[2].id)).rejects.toMatchObject({ status: 404 });
    api.promptCopied();
    expect((await names(api))[0]).toBe("Claude");
  });
  it("are none on Maya's first day", async () => {
    const api = world();
    await api.welcomeDone();
    expect(await names(api)).toEqual([]);
  });
});
