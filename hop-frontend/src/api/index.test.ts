// The real API layer calls the paths, methods and bodies of contract part 3
// on the page's own origin, and reads errors as the server's plain text.
import { afterEach, describe, expect, it, vi } from "vitest";
import { clearSession, getSession, setSession } from "../lib/auth";
import { api, query } from "./index";

type Call = { url: string; method: string; body: unknown; auth: string | null; door: string | null; keepalive?: boolean };
let calls: Call[] = [];

function answer(status = 200, body = "{}") {
  calls = [];
  vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
    const headers = init.headers as Record<string, string>;
    calls.push({ url, method: init.method ?? "GET", body: init.body ? JSON.parse(init.body as string) : undefined,
      auth: headers.Authorization ?? null, door: headers["X-Hop-Door"] ?? null, keepalive: init.keepalive });
    return new Response(body, { status });
  });
}
afterEach(() => vi.unstubAllGlobals());

const last = () => calls[calls.length - 1];

describe("the paths of contract part 3", () => {
  it("reads what waits, and answers it (3.4, 3.5)", async () => {
    answer();
    await api.waiting();
    expect(last()).toMatchObject({ url: "/api/v1/requests", method: "GET", auth: null });
    await api.decide("6f1c", "allow");
    expect(last()).toMatchObject({ url: "/api/v1/requests/decide", method: "POST", body: { request_id: "6f1c", answer: "allow" } });
  });
  it("reads an agent's request and answers it (custom resources contract 5.5)", async () => {
    answer(200, '{"proposal":{}}');
    await api.proposal("c2a7 f1");
    expect(last()).toMatchObject({ url: "/api/v1/proposals/detail?id=c2a7%20f1", method: "GET" });
    await api.decideProposal("c2a7", "approve", ["find a free slot"]);
    expect(last()).toMatchObject({ url: "/api/v1/proposals/decide", method: "POST", body: { proposal_id: "c2a7", answer: "approve", on: ["find a free slot"] } });
    await api.decideProposal("c2a7", "deny");
    expect(last().body).toEqual({ proposal_id: "c2a7", answer: "deny" }); // on goes with approve only
    expect(last().keepalive).toBe(true); // sent also as the page is left
    await api.proposal("c2a7");
    expect(last().keepalive).toBeUndefined();
  });
  it("lists and revokes grants (3.6)", async () => {
    answer();
    await api.grants({ side: "held", person: "ashish" });
    expect(last().url).toBe("/api/v1/grants?side=held&person=ashish");
    await api.grants();
    expect(last().url).toBe("/api/v1/grants");
    await api.revokeGrant(38);
    expect(last()).toMatchObject({ url: "/api/v1/grants/revoke", body: { id: 38 } });
  });
  it("switches an action (3.7) and a device (3.8)", async () => {
    answer();
    await api.switchAction("5d2a", "read", true);
    expect(last()).toMatchObject({ url: "/api/v1/resources/switch", body: { resource_id: "5d2a", action: "read", on: true } });
    await api.switchDevice("a7d2", false);
    expect(last()).toMatchObject({ url: "/api/v1/devices/switch", body: { id: "a7d2", on: false } });
    await api.renameDevice("a7d2", "Studio Mac");
    expect(last()).toMatchObject({ url: "/api/v1/devices/rename", body: { id: "a7d2", name: "Studio Mac" } });
  });
  it("sets how many requests one person may have open (3.1)", async () => {
    answer();
    await api.setMaxOpen(2);
    expect(last()).toMatchObject({ url: "/api/v1/me", method: "PUT", body: { max_open: 2 } });
  });
  it("lists and disconnects the web agents, and answers one that waits for Allow", async () => {
    answer(200, '{"agents":[]}');
    await api.webAgents();
    expect(last()).toMatchObject({ url: "/api/v1/web-agents", method: "GET" });
    await api.disconnectWebAgent("w1");
    expect(last()).toMatchObject({ url: "/api/v1/web-agents/disconnect", method: "POST", body: { id: "w1" } });
    await api.oauthRequest("a b");
    expect(last()).toMatchObject({ url: "/api/v1/oauth/request?id=a%20b", method: "GET" });
    await api.oauthAllow("r1");
    expect(last()).toMatchObject({ url: "/api/v1/oauth/allow", method: "POST", body: { id: "r1" } });
    await api.oauthDeny("r1");
    expect(last()).toMatchObject({ url: "/api/v1/oauth/deny", method: "POST", body: { id: "r1" } });
  });
  it("asks the log with its filters (3.9)", async () => {
    answer(200, '{"items":[]}');
    await api.activity({ side: "in", basis: "owner,rule", since: "2026-12-09T18:30:00Z" });
    expect(last().url).toBe("/api/v1/activity?side=in&basis=owner%2Crule&since=2026-12-09T18%3A30%3A00Z");
    expect(query({ a: undefined, b: "", c: 0 })).toBe("?c=0");
  });
  it("speaks to people and rules (3.3, 3.10)", async () => {
    answer();
    await api.revokeEverything("aditya");
    expect(last()).toMatchObject({ url: "/api/v1/connections/revoke-everything", body: { username: "aditya" } });
    await api.say("let dev read project atlas", "2026-12-10T17:13:00+05:30");
    expect(last()).toMatchObject({ url: "/api/v1/rules/conversation/message", body: { text: "let dev read project atlas", time: "2026-12-10T17:13:00+05:30" } });
    expect(last().body).not.toHaveProperty("replaces");
    // from Edit on a saved rule, the message names that rule (04 open point 5)
    await api.say("Change this rule: Dev Mehta (dev) can read your project-atlas for 2 hours", "2026-12-10T17:13:00+05:30", 12);
    expect(last()).toMatchObject({ url: "/api/v1/rules/conversation/message", body: { replaces: 12 } });
    await api.acceptCard("7c8d");
    expect(last()).toMatchObject({ url: "/api/v1/rules/conversation/accept", body: { card_id: "7c8d" } });
  });
  it("reads and changes what the People room shows (3.1, 3.2, 3.12)", async () => {
    answer();
    await api.connections();
    expect(last()).toMatchObject({ url: "/api/v1/connections", method: "GET" });
    await api.findPerson("nora");
    expect(last()).toMatchObject({ url: "/api/v1/getUserByUsername", method: "POST", body: { username: "nora" } });
    await api.askToConnect("nora");
    expect(last()).toMatchObject({ url: "/api/v1/connections/request", body: { username: "nora" } });
    await api.acceptConnection("zara");
    expect(last()).toMatchObject({ url: "/api/v1/connections/accept", body: { username: "zara" } });
    await api.declineConnection("zara");
    expect(last()).toMatchObject({ url: "/api/v1/connections/decline", body: { username: "zara" } });
    await api.removeConnection("dev");
    expect(last()).toMatchObject({ url: "/api/v1/connections/remove", body: { username: "dev" } });
  });
  it("asks a person's page for what each side holds and the hops between them (3.12)", async () => {
    answer(200, '{"items":[]}');
    await api.grants({ person: "aditya" });
    expect(last().url).toBe("/api/v1/grants?person=aditya");
    await api.activity({ side: "out", person: "ashish", state: "waiting" });
    expect(last().url).toBe("/api/v1/activity?side=out&person=ashish&state=waiting");
    await api.activity({ side: "all", person: "ashish", limit: 5 });
    expect(last().url).toBe("/api/v1/activity?side=all&person=ashish&limit=5");
  });
  it("reads one exchange and the earlier ones (3.9)", async () => {
    answer(200, '{"items":[]}');
    await api.activity({ side: "all", id: "9a3e" });
    expect(last().url).toBe("/api/v1/activity?side=all&id=9a3e");
    await api.activity({ resource: "5d2a", person: "ashish", limit: 50 });
    expect(last().url).toBe("/api/v1/activity?resource=5d2a&person=ashish&limit=50");
    await api.activity({ side: "in", limit: 200 });
    expect(last().url).toBe("/api/v1/activity?side=in&limit=200");
    await api.activity({ basis: "rule", limit: 5 });
    expect(last().url).toBe("/api/v1/activity?basis=rule&limit=5");
  });
  it("speaks the rule conversation's routes (3.10)", async () => {
    answer(200, '{"conversation":null}');
    await api.rules();
    expect(last()).toMatchObject({ url: "/api/v1/rules", method: "GET" });
    await api.rule(7);
    expect(last()).toMatchObject({ url: "/api/v1/rules/detail?id=7", method: "GET" });
    await api.revokeRule(7);
    expect(last()).toMatchObject({ url: "/api/v1/rules/revoke", method: "POST", body: { id: 7 } });
    await api.conversation();
    expect(last()).toMatchObject({ url: "/api/v1/rules/conversation", method: "GET" });
    await api.editCard("7c8d");
    expect(last()).toMatchObject({ url: "/api/v1/rules/conversation/edit", body: { card_id: "7c8d" } });
    await api.closeConversation();
    expect(last()).toMatchObject({ url: "/api/v1/rules/conversation/close", method: "POST", body: undefined });
  });
  it("lists, renames, switches and removes devices (3.8)", async () => {
    answer();
    await api.devices();
    expect(last()).toMatchObject({ url: "/api/v1/devices", method: "GET" });
    await api.removeDevice("a7d2");
    expect(last()).toMatchObject({ url: "/api/v1/devices/remove", method: "POST", body: { id: "a7d2" } });
  });
  it("sends the door's key, which hop open's page left in this origin's storage (4.9)", async () => {
    answer();
    await api.waiting();
    expect(last().door).toBeNull();
    vi.stubGlobal("localStorage", { getItem: (k: string) => (k === "hop_door" ? "0a8b6c4d" : null) });
    await api.decide("6f1c", "allow");
    expect(last()).toMatchObject({ url: "/api/v1/requests/decide", door: "0a8b6c4d", auth: null });
    await api.localStatus();
    expect(last()).toMatchObject({ url: "/local/v1/status", door: "0a8b6c4d" });
  });
  it("uses the local door only on /local (4.9)", async () => {
    answer();
    await api.localStatus();
    expect(last()).toMatchObject({ url: "/local/v1/status", method: "GET" });
    await api.connectAgent("claude-code");
    expect(last()).toMatchObject({ url: "/local/v1/agents/connect", body: { id: "claude-code" } });
    await api.openFolder();
    expect(last()).toMatchObject({ url: "/local/v1/open-folder", method: "POST", body: undefined });
  });
  it("links, unlinks and copies a folder at the door (linked folders contract 2)", async () => {
    answer(200, '{"status":"linked","name":"project-atlas"}');
    expect(await api.linkFolder("/Users/maya/code/project-atlas")).toEqual({ status: "linked", name: "project-atlas" });
    expect(last()).toMatchObject({ url: "/local/v1/links", method: "POST", body: { folder: "/Users/maya/code/project-atlas" } });
    await api.unlinkFolder("5d2a");
    expect(last()).toMatchObject({ url: "/local/v1/links/remove", method: "POST", body: { resource_id: "5d2a" } });
    await api.copyFolder("/Users/maya/code/project-atlas");
    expect(last()).toMatchObject({ url: "/local/v1/copy", method: "POST", body: { folder: "/Users/maya/code/project-atlas" } });
    answer(400, "That folder is linked already.");
    await expect(api.linkFolder("/Users/maya/code/project-atlas")).rejects.toMatchObject({ message: "That folder is linked already.", status: 400 });
  });
  it("reads, adds and suggests the apps of Claude Code, and hands it a text, at the door", async () => {
    answer(200, '{"integrations":[]}');
    await api.integrations();
    expect(last()).toMatchObject({ url: "/local/v1/integrations", method: "GET" });
    await api.addIntegration("google-calendar", ["find a free slot"], "maya@example.com");
    expect(last()).toMatchObject({ url: "/local/v1/integrations/add", method: "POST", body: { id: "google-calendar", on: ["find a free slot"], value: "maya@example.com" } });
    await api.suggestActions("notion");
    expect(last()).toMatchObject({ url: "/local/v1/integrations/suggest", method: "POST", body: { id: "notion" } });
    await api.stopSuggesting("notion");
    expect(last()).toMatchObject({ url: "/local/v1/integrations/suggest/stop", method: "POST", body: { id: "notion" } });
    await api.clearWords("my list", "A change of Notion, which has: read");
    expect(last()).toMatchObject({ url: "/local/v1/claude/clear", method: "POST", body: { words: "my list", about: "A change of Notion, which has: read" } });
    await api.openClaude("Set up a custom resource in hop: my list.");
    expect(last()).toMatchObject({ url: "/local/v1/claude/open", method: "POST", body: { text: "Set up a custom resource in hop: my list." } });
  });
  it("sets the Hop app up, signs this Mac out, and moves the hop folder at the door", async () => {
    answer();
    await api.setUp({ server: "https://hop.ashpect.me", username: "maya", password: "x" });
    expect(last()).toMatchObject({ url: "/local/v1/setup", method: "POST", body: { server: "https://hop.ashpect.me", username: "maya", password: "x" } });
    await api.setUpFolder();
    expect(last()).toMatchObject({ url: "/local/v1/setup/folder", method: "POST", body: undefined });
    await api.chooseSetUpFolder("/Users/maya/Projects/shared");
    expect(last()).toMatchObject({ url: "/local/v1/setup/folder/choose", method: "POST", body: { folder: "/Users/maya/Projects/shared" } });
    await api.welcomeDone();
    expect(last()).toMatchObject({ url: "/local/v1/welcome/done", method: "POST", body: undefined });
    await api.signOutMac();
    expect(last()).toMatchObject({ url: "/local/v1/signout", method: "POST", body: undefined });
    await api.moveFolder("/Users/maya/Documents");
    expect(last()).toMatchObject({ url: "/local/v1/folder/move", method: "POST", body: { to: "/Users/maya/Documents" } });
  });
  it("starts, reads and stops a change of server at the door (4.9)", async () => {
    answer(200, '{"state":"none"}');
    await api.changeServer("http://192.168.1.20:3931");
    expect(last()).toMatchObject({ url: "/local/v1/server/change", method: "POST", body: { server: "http://192.168.1.20:3931" } });
    await api.serverChange();
    expect(last()).toMatchObject({ url: "/local/v1/server/change", method: "GET" });
    await api.stopServerChange();
    expect(last()).toMatchObject({ url: "/local/v1/server/stop", method: "POST", body: undefined });
  });
});

describe("a 401", () => {
  it("drops an expired session, but a wrong password for someone else keeps who is signed in", async () => {
    vi.stubGlobal("localStorage", { getItem: () => null, setItem() {}, removeItem() {} });
    setSession({ id: "u-maya", username: "maya", name: "Maya Iyer", email: "maya@example.com", token: "jwt-maya" });
    answer(401, "Invalid password\n");
    await expect(api.login({ username: "dev", password: "wrong" })).rejects.toMatchObject({ status: 401, message: "Invalid password" });
    expect(getSession()?.username).toBe("maya");
    await expect(api.me()).rejects.toMatchObject({ status: 401 });
    expect(getSession()).toBeNull();
  });
});

describe("Google sign in", () => {
  it("asks a server with a plain fetch: never the door's key, never a session (3.2)", async () => {
    const store: Record<string, string> = { hop_door: "0a8b6c4d" };
    vi.stubGlobal("localStorage", {
      getItem: (k: string) => store[k] ?? null, setItem: (k: string, v: string) => void (store[k] = v), removeItem: (k: string) => void delete store[k],
    });
    setSession({ id: "u-maya", username: "maya", name: "Maya Iyer", email: "maya@example.com", token: "jwt-maya" });
    answer(200, '{"on":true}');
    await api.me(); // every other call sends both
    expect(last()).toMatchObject({ door: "0a8b6c4d", auth: "Bearer jwt-maya" });
    expect(await api.googleOn("https://hop.example")).toEqual({ on: true });
    expect(last()).toMatchObject({ url: "https://hop.example/api/v1/auth/google", method: "GET", door: null, auth: null });
    expect(await api.googleOn()).toEqual({ on: true });
    expect(last()).toMatchObject({ url: "/api/v1/auth/google", door: null, auth: null });
    clearSession();
  });
  it("takes anything but a 200 that says on as off", async () => {
    for (const [status, body] of [[200, '{"on":false}'], [200, '{"on":"true"}'], [200, "<!doctype html>"], [404, "404 page not found"], [500, ""]] as const) {
      answer(status, body);
      expect(await api.googleOn("https://hop.example")).toEqual({ on: false });
    }
    vi.stubGlobal("fetch", async () => {
      throw new TypeError("Failed to fetch");
    });
    expect(await api.googleOn("https://hop.example")).toEqual({ on: false });
  });
  it("swaps the hand-over, and starts and stops the Hop app's browser sign in at the door", async () => {
    answer();
    await api.googleSwap({ handover: "abc", password: "x" });
    expect(last()).toMatchObject({ url: "/api/v1/auth/google/swap", method: "POST", body: { handover: "abc", password: "x" } });
    await api.setUpBrowser("https://hop.ashpect.me");
    expect(last()).toMatchObject({ url: "/local/v1/setup/browser", method: "POST", body: { server: "https://hop.ashpect.me" } });
    await api.stopSetUpBrowser();
    expect(last()).toMatchObject({ url: "/local/v1/setup/browser/stop", method: "POST", body: undefined });
  });
});

describe("errors", () => {
  it("are the server's plain text, with the status", async () => {
    answer(409, "this request was already answered\n");
    await expect(api.decide("x", "deny")).rejects.toMatchObject({ status: 409, message: "this request was already answered" });
  });
  it("say the server cannot be reached when a proxy has nothing behind it", async () => {
    answer(502, "");
    await expect(api.me()).rejects.toMatchObject({ status: 502, message: "hop cannot reach the server right now." });
  });
});
