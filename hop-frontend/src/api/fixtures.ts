// The fixtures world (VITE_FIXTURES=1): the sample world of hop-design.md
// section 9, in memory, answering the same calls as the server with the same
// shapes (impl/21-contract.md part 3). Allow, Deny, switches, Revoke and the
// rest change it as the server would, in short. It is for looking at every
// room with no server, and for tests: makeWorld({ now }) fixes the clock.
// ponytail: no deny-rule caps on grants, no question budget, no rule
// stretches; the server does those. Upgrade only if a room needs them here.
import type { ActivityQuery, Api, GrantsQuery } from "./index";
import { ApiError } from "./http";
import type {
  ActivityItem, Agent, Basis, Card, Conversation, ConnectionRow, Gives, Grant, LocalStatus, Me, Needs, Period, Person,
  PersonState, RequestState, Resource, Rule, StoredResult,
} from "./types";
import { iso } from "../lib/time";
import {
  actPhrase, allowWords, cardSentence, comeAgain, firstOf, givesWords, grantEndedWithIt, lineFor, needsWords,
  openSentence, requestSentence, ruleAction, ruleName, timeWords,
} from "../lib/words";

interface FAction { name: string; needs: Needs; gives: Gives; on: boolean }
interface FResource { id: string; name: string; kind: Resource["kind"]; about: string; device: string; actions: FAction[]; created_at: string; gone: boolean }
interface FDevice { id: string; ident: string; name: string; online: boolean; seen: string; answer_requests: boolean; agents: Agent[]; created_at: string; removed: boolean }
interface FGrant { id: number; holder: string; resource: string; action: string; period: Period; created_at: string; ends_at: string | null; used: boolean; ended: boolean; made_by: "owner" | "rule"; rule: number | null }
interface FRule { id: number; person: string; resource: string; action: string | null; access: "allow" | "deny"; starts_at: string; ends_at: string | null; revoked_at: string | null; typed: string; created_at: string }
interface FRequest {
  id: string; side: "in" | "out"; person: string; agent: string; resource: string | null; resource_name: string;
  action: string; inputs: ActivityItem["inputs"]; period: Period; period_seconds: number | null;
  state: RequestState; reason: string | null; basis: Basis | null; rule: number | null; grant: number | null;
  question_no: number | null; result: StoredResult | null; created_at: string; decided_at: string | null; done_at: string | null;
}

const FILE: FAction[] = [
  { name: "read", needs: { kind: "nothing" }, gives: { kind: "file" }, on: false },
  { name: "ask", needs: { kind: "question" }, gives: { kind: "text" }, on: false },
  { name: "write", needs: { kind: "instruction" }, gives: { kind: "version" }, on: false },
];
const day = { name: "day", type: "date" as const };
const oneOf = (name: string, choices: string[]) => ({ name, type: "one_of" as const, choices });
const fields = (...fs: [string, string][]): Gives => ({ kind: "fields", fields: fs.map(([name, about]) => ({ name, about })) });

// What a told sentence is for each reason (contract part 2, words.Told).
function told(reason: string | null): string | null {
  if (!reason) return null;
  if (reason === "screen") return "The question was refused.";
  if (reason === "budget") return "No questions left this week.";
  if (reason === "not_connected" || reason === "connection_removed") return "You are not connected to this person.";
  if (reason === "unreachable") return "The owner's device cannot be reached right now.";
  if (reason === "run" || reason === "screen_error") return "The request could not be completed.";
  return "Denied by the owner.";
}

export function makeWorld(opts: { now?: () => number } = {}) {
  const clock = opts.now ?? Date.now;
  const t0 = Math.floor(clock() / 60_000) * 60_000;
  const at = (minutes: number) => iso(t0 + minutes * 60_000);
  const now = () => iso(clock());
  const H = 60, D = 24 * 60;

  const me: Me = { id: "u-maya", username: "maya", name: "Maya Iyer", email: "maya@example.com", timezone: "Asia/Kolkata" };
  const people: Record<string, Person> = {
    maya: { username: "maya", name: "Maya Iyer" },
    aditya: { username: "aditya", name: "Aditya Rao" },
    ashish: { username: "ashish", name: "Ashish Gupta" },
    dev: { username: "dev", name: "Dev Mehta" },
    priya: { username: "priya", name: "Priya Nair" },
    sana: { username: "sana", name: "Sana Kapoor" },
    zara: { username: "zara", name: "Zara Ali" },
  };

  const devices: FDevice[] = [
    { id: "dev-macbook", ident: "hop@maya-macbook", name: "MacBook", online: true, seen: at(0), answer_requests: true,
      agents: [{ name: "Claude Code", state: "connected" }, { name: "Hermes", state: "connected" }], created_at: at(-9 * D), removed: false },
    { id: "dev-home", ident: "hop@maya-home-server", name: "Home server", online: false, seen: at(-8 * H), answer_requests: false,
      agents: [{ name: "Claude Code", state: "connected" }], created_at: at(-8 * D), removed: false },
    { id: "dev-iphone", ident: "hop@maya-iphone", name: "iPhone", online: true, seen: at(0), answer_requests: true,
      agents: [], created_at: at(-2 * D), removed: false },
  ];

  const file = (id: string, name: string, about: string, device: string, on: string[] = []): FResource => ({
    id, name, about, device, kind: about.startsWith("Folder") ? "folder" : "file", created_at: at(-8 * D), gone: false,
    actions: FILE.map((a) => ({ ...a, on: on.includes(a.name) })),
  });
  const resources: FResource[] = [
    { id: "res-calendar", name: "Calendar", kind: "custom", about: "Set up by Claude Code", device: "dev-macbook", created_at: at(-7 * D), gone: false, actions: [
      { name: "read event titles", needs: { kind: "params", params: [day] }, gives: fields(["events", "a list of title and time"]), on: true },
      { name: "find a free slot", needs: { kind: "params", params: [day, oneOf("length", ["15 minutes", "30 minutes", "60 minutes"])] }, gives: fields(["slots", "a list of start and end times"]), on: true },
    ] },
    { id: "res-uber", name: "Uber", kind: "custom", about: "Set up by Hermes", device: "dev-macbook", created_at: at(-7 * D), gone: false, actions: [
      { name: "get ride status", needs: { kind: "nothing" }, gives: fields(["status", "one line of text"], ["eta", "minutes"]), on: true },
      { name: "book a cab", needs: { kind: "params", params: [oneOf("pickup", ["Home", "Office", "Airport"]), oneOf("drop", ["Home", "Office", "Airport"])] }, gives: fields(["fare", "an amount"], ["driver", "a name"], ["eta", "minutes"]), on: false },
    ] },
    { id: "res-reminders", name: "Reminders", kind: "custom", about: "Set up by Claude Code", device: "dev-macbook", created_at: at(-6 * D), gone: false, actions: [
      { name: "see my reminders", needs: { kind: "params", params: [day] }, gives: fields(["reminders", "a list of titles"]), on: false },
      { name: "mark one as done", needs: { kind: "params", params: [oneOf("which", ["Pay rent", "Call the bank"])] }, gives: fields(["result", "done or not found"]), on: false },
    ] },
    file("res-notes", "client-notes.md", "File · 14 KB", "dev-macbook", ["ask"]),
    file("res-drafts", "design-drafts", "Folder · 128 files", "dev-macbook", ["read"]),
    file("res-resume", "resume-2026.pdf", "File · 220 KB", "dev-macbook", ["read"]),
    file("res-pitch", "pitch-deck.key", "File · 8 MB", "dev-macbook", ["read"]),
    file("res-book", "book-notes.md", "File · 22 KB", "dev-macbook", ["ask"]),
    file("res-trip", "trip-photos", "Folder · 86 files", "dev-macbook"),
    file("res-bank", "bank-statements", "Folder · 36 files", "dev-macbook"),
    file("res-car", "car-papers", "Folder · 9 files", "dev-macbook"),
    file("res-drafts2", "drafts", "Folder · 47 files", "dev-macbook"),
    file("res-gym", "gym-plan.md", "File · 3 KB", "dev-macbook"),
    file("res-insurance", "insurance.pdf", "File · 410 KB", "dev-macbook"),
    file("res-invoices", "invoices-2026", "Folder · 54 files", "dev-macbook"),
    file("res-lease", "lease.pdf", "File · 1 MB", "dev-macbook"),
    file("res-private", "notes-private.md", "File · 6 KB", "dev-macbook"),
    file("res-passport", "passport-scan.pdf", "File · 2 MB", "dev-macbook"),
    file("res-taxes", "taxes-2024", "Folder · 41 files", "dev-macbook"),
    file("res-atlas", "project-atlas", "Folder · 212 files", "dev-home", ["read", "ask"]),
    file("res-archive", "archive-2023", "Folder · 310 files", "dev-home"),
    file("res-backups", "backups", "Folder · 12 files", "dev-home"),
    file("res-ebooks", "ebooks", "Folder · 96 files", "dev-home"),
    file("res-videos", "home-videos", "Folder · 58 files", "dev-home"),
    file("res-media", "media-library", "Folder · 1,204 files", "dev-home"),
    file("res-music", "music", "Folder · 870 files", "dev-home"),
    file("res-tax25", "tax-2025", "Folder · 63 files", "dev-home"),
  ];

  const rules: FRule[] = [
    { id: 1, person: "dev", resource: "res-notes", action: "ask", access: "allow", starts_at: at(-6 * D), ends_at: at(-5 * D), revoked_at: at(-5.5 * D), typed: "let dev ask about my client notes for a day", created_at: at(-6 * D) },
    { id: 2, person: "priya", resource: "res-uber", action: "get ride status", access: "allow", starts_at: at(-5 * D), ends_at: at(-4 * D), revoked_at: null, typed: "priya can see my ride status today", created_at: at(-5 * D) },
    { id: 3, person: "sana", resource: "res-atlas", action: "read", access: "deny", starts_at: at(-2 * D), ends_at: null, revoked_at: null, typed: "never let sana see project atlas", created_at: at(-2 * D) },
    { id: 7, person: "aditya", resource: "res-calendar", action: "read event titles", access: "allow", starts_at: at(-200), ends_at: at(47), revoked_at: null, typed: "aditya can read my calendar titles until 6pm", created_at: at(-200) },
    { id: 8, person: "aditya", resource: "res-calendar", action: "find a free slot", access: "allow", starts_at: at(-3 * D), ends_at: null, revoked_at: null, typed: "aditya can always find a free slot on my calendar", created_at: at(-3 * D) },
  ];

  const grants: FGrant[] = [
    { id: 38, holder: "aditya", resource: "res-calendar", action: "read event titles", period: "span", created_at: at(-157), ends_at: at(47), used: false, ended: false, made_by: "rule", rule: 7 },
    { id: 41, holder: "priya", resource: "res-uber", action: "get ride status", period: "span", created_at: at(-60), ends_at: at(23 * H), used: false, ended: false, made_by: "owner", rule: null },
    { id: 30, holder: "ashish", resource: "res-notes", action: "ask", period: "span", created_at: at(-D + 30), ends_at: at(6 * D + 30), used: false, ended: false, made_by: "owner", rule: null },
    { id: 39, holder: "aditya", resource: "res-calendar", action: "find a free slot", period: "forever", created_at: at(-2 * D), ends_at: null, used: false, ended: false, made_by: "rule", rule: 8 },
  ];
  // What Maya holds of others (side=held).
  const held: Grant[] = [
    { id: 52, person: people.ashish, resource: { id: null, name: "Calendar" }, action: "find a free slot", act_phrase: actPhrase("find a free slot"),
      period: "span", created_at: at(-5 * D), ends_at: at(5 * D) },
  ];

  const req = (x: Partial<FRequest> & Pick<FRequest, "id" | "person" | "resource_name" | "action" | "state" | "created_at">): FRequest => ({
    side: "in", agent: "", resource: null, inputs: {}, period: "once", period_seconds: null, reason: null, basis: null, rule: null,
    grant: null, question_no: null, result: null, decided_at: null, done_at: null, ...x,
  });
  const requests: FRequest[] = [
    req({ id: "w-dev-atlas", person: "dev", resource: "res-atlas", resource_name: "project-atlas", action: "read", period: "span", period_seconds: 3600, state: "waiting", created_at: at(-2) }),
    req({ id: "w-sana-uber", person: "sana", resource: "res-uber", resource_name: "Uber", action: "get ride status", period: "span", period_seconds: 7200, state: "waiting", created_at: at(-14) }),
    req({ id: "w-priya-cal", person: "priya", resource: "res-calendar", resource_name: "Calendar", action: "read event titles", inputs: { params: { day: at(0).slice(0, 10) } }, state: "waiting", created_at: at(-31) }),
    req({ id: "w-aditya-notes", person: "aditya", resource: "res-notes", resource_name: "client-notes.md", action: "ask", inputs: { question: "What is client A's timeline?" }, state: "waiting", created_at: at(-40) }),
    req({ id: "h-priya-uber", person: "priya", resource: "res-uber", resource_name: "Uber", action: "get ride status", state: "ran", basis: "grant", grant: 41, created_at: at(-11), decided_at: at(-11), done_at: at(-11),
      result: { kind: "fields", fields: { status: "Your ride is 4 minutes away. Driver Ravi, white Swift.", eta: "4" } } }),
    req({ id: "h-ashish-notes", person: "ashish", resource: "res-notes", resource_name: "client-notes.md", action: "ask", inputs: { question: "When is client A's launch?" }, state: "ran", basis: "grant", grant: 30, question_no: 4,
      created_at: at(-26), decided_at: at(-26), done_at: at(-26), result: { kind: "text", text: "Client A's launch is planned for 14 March." } }),
    req({ id: "a-priya-uber", person: "priya", resource: "res-uber", resource_name: "Uber", action: "get ride status", period: "span", period_seconds: 24 * 3600, state: "ran", basis: "owner", grant: 41,
      created_at: at(-61), decided_at: at(-60), done_at: at(-60), result: { kind: "fields", fields: { status: "Your ride is 12 minutes away.", eta: "12" } } }),
    req({ id: "a-aditya-cal", person: "aditya", resource: "res-calendar", resource_name: "Calendar", action: "read event titles", inputs: { params: { day: at(0).slice(0, 10) } }, period: "span", period_seconds: 2 * 3600,
      state: "ran", basis: "rule", rule: 7, grant: 38, created_at: at(-157), decided_at: at(-157), done_at: at(-157), result: { kind: "fields", fields: { events: "10:00 Standup. 14:30 Design review." } } }),
    req({ id: "a-dev-atlas", person: "dev", resource: "res-atlas", resource_name: "project-atlas", action: "write", inputs: { instruction: "Add the March numbers to the plan." }, state: "denied", reason: "owner", basis: "owner",
      created_at: at(-372), decided_at: at(-371) }),
    req({ id: "e-sana-atlas", person: "sana", resource: "res-atlas", resource_name: "project-atlas", action: "read", state: "denied", reason: "rule", basis: "rule", rule: 3, created_at: at(-26 * H), decided_at: at(-26 * H) }),
    req({ id: "o-ashish-design", side: "out", person: "ashish", agent: "Claude Code", resource_name: "design-notes.md", action: "ask", inputs: { question: "Which fonts did we pick?" }, state: "ran",
      created_at: at(-90), decided_at: at(-90), done_at: at(-89), result: { kind: "text", text: "Newsreader for headings and Instrument Sans for the rest." } }),
    req({ id: "o-dev-roadmap", side: "out", person: "dev", agent: "Claude Code", resource_name: "roadmap.md", action: "read", period: "span", period_seconds: 3600, state: "waiting", created_at: at(-20) }),
  ];

  const connections: ConnectionRow[] = ["aditya", "ashish", "dev", "priya", "sana"].map((u) => ({
    username: u, name: people[u].name, state: "connected" as const, created_at: at(-10 * D), accepted_at: at(-10 * D + 5), last_asked_at: null,
  }));
  connections.push({ username: "zara", name: people.zara.name, state: "received", created_at: at(-73), accepted_at: null, last_asked_at: null });

  const local: LocalStatus = {
    server: "http://127.0.0.1:3931", username: "maya",
    device: { id: "dev-macbook", ident: "hop@maya-macbook", name: "MacBook" }, hop_folder: "/Users/maya/Desktop/hop",
    agents: [{ id: "claude-code", name: "Claude Code", found: true, connected: true }],
  };

  let convo: Conversation | null = null;
  let draft: { person: string; resource: string; action: string; until: string } | null = null;
  let seq = 100;

  /* ---- reading the world ---- */

  const resOf = (id: string | null) => resources.find((r) => r.id === id && !r.gone);
  const devOf = (id: string) => devices.find((d) => d.id === id && !d.removed);
  const live = (g: FGrant) => !g.ended && !g.used && (!g.ends_at || g.ends_at > now());
  const reachable = (d?: FDevice) => !!d && d.online && d.answer_requests;
  const ruleSentence = (r: FRule) => {
    const res = resources.find((x) => x.id === r.resource)!;
    const every = res.actions.map((a) => a.name);
    const coversWrite = r.access === "deny" && r.action === "read" && every.includes("write");
    const [act, before] = ruleAction(r.action ?? "", every, coversWrite);
    return cardSentence(people[r.person], r.access === "allow", act, before, res.name, null, r.ends_at);
  };
  const ruleNameOf = (r: FRule) => ruleName(r.person, resources.find((x) => x.id === r.resource)!.name, r.action, r.access, r.id);

  function ruleItem(r: FRule): Rule {
    const res = resources.find((x) => x.id === r.resource)!;
    const mine = requests.filter((q) => q.rule === r.id);
    return {
      id: r.id, name: ruleNameOf(r), person: people[r.person], resource: { id: res.id, name: res.name, gone: res.gone },
      action: r.action, access: r.access, starts_at: r.starts_at, ends_at: r.ends_at,
      status: r.revoked_at ? "revoked" : "active", ended: !!r.ends_at && r.ends_at <= now(),
      sentence: ruleSentence(r), typed: r.typed,
      answered: mine.filter((q) => q.state !== "denied").length, refused: mine.filter((q) => q.state === "denied").length,
      grants_made: grants.filter((g) => g.rule === r.id).length, created_at: r.created_at, revoked_at: r.revoked_at,
    };
  }

  function item(r: FRequest): ActivityItem {
    const res = resOf(r.resource) ?? resources.find((x) => x.id === r.resource);
    const name = res?.name ?? r.resource_name;
    const g = grants.find((x) => x.id === r.grant);
    const rule = rules.find((x) => x.id === r.rule);
    const dev = res ? devices.find((d) => d.id === res.device) : undefined;
    const inSide = r.side === "in";
    return {
      id: r.id, side: r.side, person: people[r.person], agent: r.agent, resource: { id: inSide ? r.resource : null, name },
      action: r.action, act_phrase: actPhrase(r.action), inputs: r.inputs, period: r.period, period_seconds: r.period_seconds,
      time_words: timeWords(r.period, r.period_seconds), state: r.state,
      reason: inSide ? r.reason : null, basis: inSide ? r.basis : null,
      rule: inSide && rule ? { id: rule.id, name: ruleNameOf(rule), sentence: ruleSentence(rule), created_at: rule.created_at } : null,
      grant: inSide && g ? { id: g.id, period: g.period, made_by: g.made_by, ends_at: g.ends_at, live: live(g) } : null,
      device: inSide && dev ? { id: dev.id, name: dev.name } : null,
      question_no: inSide ? r.question_no : null, budget: 10, result: r.result, told: told(r.reason),
      line: lineFor({ side: r.side, state: r.state, basis: r.basis, agent: r.agent, person: people[r.person], action: r.action, resource: name, period: r.period, period_seconds: r.period_seconds }),
      created_at: r.created_at, decided_at: r.decided_at, done_at: r.done_at,
    };
  }

  function resourceItem(r: FResource): Resource {
    const mine = grants.filter((g) => g.resource === r.id && live(g));
    const ran = requests.filter((q) => q.resource === r.id && q.state === "ran").map((q) => q.created_at).sort();
    const d = devices.find((x) => x.id === r.device)!;
    return {
      id: r.id, name: r.name, kind: r.kind, about: r.about, device: { id: d.id, name: d.name },
      actions: r.actions.map((a) => ({ ...a, held: mine.filter((g) => g.action === a.name).length, needs_words: needsWords(a.needs), gives_words: givesWords(a.gives) })),
      shared: new Set(mine.map((g) => g.holder)).size, last_accessed_at: ran[ran.length - 1] ?? null, created_at: r.created_at,
    };
  }

  function deviceItem(d: FDevice) {
    const mine = resources.filter((r) => r.device === d.id && !r.gone);
    const asked = requests.filter((q) => q.side === "in" && mine.some((r) => r.id === q.resource)).map((q) => q.created_at).sort();
    return {
      id: d.id, ident: d.ident, name: d.name, online: d.online, last_seen: d.online ? iso(clock() - 9000) : d.seen,
      answer_requests: d.answer_requests, agents: d.agents.map((a) => ({ ...a })), resources: mine.length,
      resources_on: mine.filter((r) => r.actions.some((a) => a.on)).length, last_request_at: asked[asked.length - 1] ?? null, created_at: d.created_at,
    };
  }

  function grantItem(g: FGrant): Grant {
    const res = resources.find((x) => x.id === g.resource)!;
    const rule = rules.find((x) => x.id === g.rule);
    return {
      id: g.id, person: people[g.holder], resource: { id: res.id, name: res.name }, action: g.action, act_phrase: actPhrase(g.action),
      period: g.period, created_at: g.created_at, ends_at: g.ends_at, made_by: g.made_by,
      rule: rule ? { id: rule.id, name: ruleNameOf(rule) } : null, line: openSentence(people[g.holder], g.action, res.name),
    };
  }

  const soonestFirst = (a: { ends_at: string | null }, b: { ends_at: string | null }) =>
    (a.ends_at ?? "9999") < (b.ends_at ?? "9999") ? -1 : (a.ends_at ?? "9999") > (b.ends_at ?? "9999") ? 1 : 0;

  /* ---- changing the world ---- */

  // The run hand-off (contract part 2): reachable runs at once here, with a
  // stand-in result; unreachable fails and gives a once grant back.
  function run(r: FRequest, g: FGrant) {
    const res = resOf(r.resource)!;
    const action = res.actions.find((a) => a.name === r.action)!;
    if (g.period === "once") g.used = true;
    if (!reachable(devOf(res.device))) {
      Object.assign(r, { state: "failed", reason: "unreachable" });
      g.used = false;
      return;
    }
    const result: StoredResult =
      action.gives.kind === "text" ? { kind: "text", text: "Client A's launch is planned for 14 March." }
      : action.gives.kind === "file" ? { kind: "file", name: res.kind === "folder" ? res.name + ".zip" : res.name }
      : action.gives.kind === "version" ? { kind: "version", name: res.name.replace(/(\.[^.]*)?$/, ".v2$1") }
      : { kind: "fields", fields: Object.fromEntries((action.gives.fields ?? []).map((f) => [f.name, "a sample " + f.about])) };
    const asked = action.needs.kind === "question"
      ? requests.filter((q) => q.person === r.person && q.resource === r.resource && q.question_no).length + 1 : null;
    Object.assign(r, { state: "ran", done_at: now(), result, question_no: asked });
  }

  function grantFor(r: FRequest, made_by: "owner" | "rule"): FGrant {
    const open = grants.find((g) => g.holder === r.person && g.resource === r.resource && g.action === r.action && live(g));
    if (open) return open;
    const g: FGrant = {
      id: ++seq, holder: r.person, resource: r.resource!, action: r.action, period: r.period, created_at: now(),
      ends_at: r.period === "span" ? iso(clock() + (r.period_seconds ?? 0) * 1000) : null, used: false, ended: false, made_by, rule: null,
    };
    grants.push(g);
    return g;
  }

  function endGrants(match: (g: FGrant) => boolean) {
    let n = 0;
    for (const g of grants) if (live(g) && match(g)) { g.ended = true; n++; }
    return n;
  }

  function denyWaiting(match: (q: FRequest) => boolean, reason: string) {
    for (const q of requests) if (q.state === "waiting" && match(q)) Object.assign(q, { state: "denied", reason, decided_at: now() });
  }

  const notFound = (what: string) => new ApiError(what, 404);
  const connection = (u: string) => connections.find((c) => c.username === u);

  /* ---- the rule conversation, a short script ---- */

  function hop(c: Conversation, m: Omit<Conversation["messages"][number], "id" | "role">) {
    c.messages.push({ id: c.messages.length + 1, role: "hop", ...m });
  }
  function showingCard(card_id: string): Card {
    const card = convo?.messages.map((m) => m.card).find((c) => c?.showing && c.id === card_id);
    if (!card) throw new ApiError("not the card now showing", 409);
    card.showing = false;
    return card;
  }

  /* ---- the API ---- */

  const api: Api = {
    me: async () => ({ ...me }),

    waiting: async () => ({
      requests: requests.filter((q) => q.side === "in" && q.state === "waiting").sort((a, b) => (a.created_at < b.created_at ? 1 : -1)).map((q) => {
        const res = resOf(q.resource)!;
        const d = devices.find((x) => x.id === res.device)!;
        return {
          id: q.id, person: people[q.person], resource: { id: res.id, name: res.name }, device: { id: d.id, name: d.name },
          action: q.action, act_phrase: actPhrase(q.action), inputs: q.inputs, period: q.period, period_seconds: q.period_seconds,
          time_words: timeWords(q.period, q.period_seconds), allow_words: allowWords(q.period, q.period_seconds),
          sentence: requestSentence(people[q.person], q.action, res.name, q.period, q.period_seconds), created_at: q.created_at,
        };
      }),
      connections: connections.filter((c) => c.state === "received").map((c) => ({ username: c.username, name: c.name, created_at: c.created_at })),
    }),

    decide: async (id, answer) => {
      const r = requests.find((q) => q.id === id && q.side === "in");
      if (!r) throw notFound("request not found");
      if (r.state !== "waiting") throw new ApiError("this request was already answered", 409);
      if (answer !== "allow" && answer !== "deny") throw new ApiError("answer must be allow or deny", 400);
      Object.assign(r, { basis: "owner", decided_at: now() });
      if (answer === "deny") Object.assign(r, { state: "denied", reason: "owner" });
      else {
        const g = grantFor(r, "owner");
        r.grant = g.id;
        run(r, g);
        // The others waiting on the same person, resource and action go through on it.
        for (const q of requests)
          if (q !== r && q.state === "waiting" && q.person === r.person && q.resource === r.resource && q.action === r.action && live(g)) {
            Object.assign(q, { basis: "grant", grant: g.id, decided_at: now() });
            run(q, g);
          }
      }
      return { request: item(r) };
    },

    grants: async (q: GrantsQuery = {}) => {
      if (q.side === "held") return { grants: held.filter((g) => (!q.person || g.person.username === q.person) && (!g.ends_at || g.ends_at > now())).sort(soonestFirst) };
      const out = grants.filter((g) => live(g) && resOf(g.resource) && (!q.person || g.holder === q.person) && (!q.resource || g.resource === q.resource));
      return { grants: out.sort(soonestFirst).map(grantItem) };
    },

    revokeGrant: async (id) => {
      const g = grants.find((x) => x.id === id);
      if (!g) throw notFound("grant not found");
      g.ended = true;
      return { status: "revoked" as const };
    },

    resources: async () => ({
      resources: resources.filter((r) => !r.gone && devOf(r.device))
        .sort((a, b) => devOf(a.device)!.name.localeCompare(devOf(b.device)!.name) || a.name.localeCompare(b.name))
        .map(resourceItem),
    }),

    switchAction: async (resource_id, action, on) => {
      const r = resOf(resource_id);
      if (!r) throw notFound("resource not found");
      const a = r.actions.find((x) => x.name === action);
      if (!a) throw notFound("action not found");
      a.on = on;
      if (!on) denyWaiting((q) => q.resource === r.id && q.action === action, "action_off");
      return resourceItem(r);
    },

    devices: async () => ({ devices: devices.filter((d) => !d.removed).map(deviceItem) }),

    renameDevice: async (id, name) => {
      const d = devOf(id);
      if (!d) throw notFound("device not found");
      if (!name.trim() || name.trim().length > 60) throw new ApiError("name must be 1-60 characters", 400);
      d.name = name.trim();
      return deviceItem(d);
    },

    switchDevice: async (id, on) => {
      const d = devOf(id);
      if (!d) throw notFound("device not found");
      d.answer_requests = on;
      return deviceItem(d);
    },

    removeDevice: async (id) => {
      const d = devOf(id);
      if (!d) throw notFound("device not found");
      d.removed = true;
      const gone = resources.filter((r) => r.device === id);
      for (const r of gone) r.gone = true;
      endGrants((g) => gone.some((r) => r.id === g.resource));
      denyWaiting((q) => gone.some((r) => r.id === q.resource), "gone");
      return { status: "removed" as const };
    },

    activity: async (q: ActivityQuery = {}) => {
      const side = q.side ?? "in";
      if (!["in", "out", "all"].includes(side)) throw new ApiError("side must be in, out or all", 400);
      const limit = q.limit ?? 50;
      if (limit < 1 || limit > 200) throw new ApiError("limit must be 1 to 200", 400);
      const list = (s?: string) => (s ? s.split(",") : null);
      const basis = list(q.basis), state = list(q.state);
      const items = requests.filter((r) =>
        (side === "all" || r.side === side) && r.reason !== "not_connected" &&
        (!q.person || r.person === q.person) && (!q.resource || r.resource === q.resource) && (!q.id || r.id === q.id) &&
        (!basis || (r.basis !== null && basis.includes(r.basis))) && (!state || state.includes(r.state)) &&
        (!q.since || r.created_at >= q.since) && (!q.before || r.created_at < q.before));
      return { items: items.sort((a, b) => (a.created_at < b.created_at ? 1 : -1)).slice(0, limit).map(item) };
    },

    connections: async () => ({
      connections: connections.slice().sort((a, b) => a.username.localeCompare(b.username)).map((c) => {
        const asked = requests.filter((q) => q.side === "in" && q.person === c.username).map((q) => q.created_at).sort();
        return { ...c, last_asked_at: asked[asked.length - 1] ?? null };
      }),
    }),

    findPerson: async (username) => {
      const u = username.trim().toLowerCase();
      if (u === me.username) return { ...people.maya, state: "self" as const };
      if (!people[u]) throw notFound("User not found");
      return { ...people[u], state: connection(u)?.state ?? "none" } as PersonState;
    },

    askToConnect: async (username) => {
      if (username === me.username) throw new ApiError("you cannot connect with yourself", 400);
      if (!people[username]) throw notFound("user not found");
      const c = connection(username);
      if (c?.state === "received") Object.assign(c, { state: "connected", accepted_at: now() });
      else if (!c) connections.push({ username, name: people[username].name, state: "sent", created_at: now(), accepted_at: null, last_asked_at: null });
      return { ...people[username], state: connection(username)!.state };
    },

    acceptConnection: async (username) => {
      const c = connection(username);
      if (!c || c.state !== "received") throw notFound("connection request not found");
      Object.assign(c, { state: "connected", accepted_at: now() });
      return { ...people[username], state: "connected" as const };
    },

    declineConnection: async (username) => {
      const c = connection(username);
      if (!c || c.state === "connected") throw notFound("connection request not found");
      connections.splice(connections.indexOf(c), 1);
      return { ...people[username], state: "none" as const };
    },

    removeConnection: async (username) => {
      const c = connection(username);
      if (!c || c.state !== "connected") throw notFound("connection not found");
      connections.splice(connections.indexOf(c), 1);
      endGrants((g) => g.holder === username);
      for (let i = held.length - 1; i >= 0; i--) if (held[i].person.username === username) held.splice(i, 1);
      for (const r of rules) if (r.person === username && !r.revoked_at) r.revoked_at = now();
      denyWaiting((q) => q.person === username, "connection_removed");
      return { ...people[username], state: "none" as const };
    },

    revokeEverything: async (username) => {
      if (!people[username]) throw notFound("user not found");
      const grants_ended = endGrants((g) => g.holder === username);
      let rules_revoked = 0;
      for (const r of rules)
        if (r.person === username && r.access === "allow" && !r.revoked_at) { r.revoked_at = now(); rules_revoked++; }
      return { grants_ended, rules_revoked };
    },

    rules: async () => ({ rules: rules.slice().sort((a, b) => b.id - a.id).map(ruleItem) }),

    rule: async (id) => {
      const r = rules.find((x) => x.id === id);
      if (!r) throw notFound("rule not found");
      return ruleItem(r);
    },

    revokeRule: async (id) => {
      const r = rules.find((x) => x.id === id);
      if (!r) throw notFound("rule not found");
      r.revoked_at ??= now();
      const ended = endGrants((g) => g.rule === id);
      const p = people[r.person];
      const res = resources.find((x) => x.id === r.resource)!;
      return { status: "revoked" as const, sentence: (ended ? grantEndedWithIt(p, res.name) + " " : "") + comeAgain(p) };
    },

    conversation: async () => ({ conversation: convo }),

    say: async (text) => {
      const said = text.trim();
      if (!said) throw new ApiError("text is required", 400);
      if (!convo || ["saved", "given_up", "closed"].includes(convo.state)) convo = { id: `c-${++seq}`, state: "waiting_for_owner", messages: [] };
      for (const m of convo.messages) if (m.card) m.card.showing = false;
      convo.messages.push({ id: convo.messages.length + 1, role: "owner", kind: "text", text: said });
      const low = said.toLowerCase();
      const who = connections.find((c) => c.state === "connected" && (low.includes(c.username) || low.includes(firstOf(c).toLowerCase())));
      // "project atlas" and "client notes" name project-atlas and client-notes.md
      const spoken = (name: string) => name.toLowerCase().replace(/\.[a-z0-9]+$/, "").replace(/[-_.]+/g, " ");
      const res = resources.filter((r) => !r.gone).find((r) => low.includes(r.name.toLowerCase()) || low.includes(spoken(r.name)));
      if (!who) hop(convo, { kind: "text", text: "Which of your connections do you mean?" });
      else if (!res) hop(convo, { kind: "text", text: "Which of your resources do you mean?" });
      else {
        const action = res.actions.some((a) => a.name === "read") ? "read" : res.actions[0].name;
        draft = { person: who.username, resource: res.id, action, until: iso(Math.ceil(clock() / 60_000) * 60_000 + 3_600_000) }; // an hour from now
        const [act, before] = ruleAction(action, res.actions.map((a) => a.name), false);
        hop(convo, { kind: "card", card: { id: `card-${++seq}`, kind: "add", showing: true, notes: [],
          sentences: [cardSentence(people[who.username], true, act, before, res.name, null, draft.until)] } });
        convo.state = "waiting_for_decision";
        return { conversation: convo };
      }
      convo.state = "waiting_for_owner";
      return { conversation: convo };
    },

    acceptCard: async (card_id) => {
      showingCard(card_id);
      const d = draft!;
      rules.push({ id: ++seq, person: d.person, resource: d.resource, action: d.action, access: "allow", starts_at: now(), ends_at: d.until,
        revoked_at: null, typed: convo!.messages.filter((m) => m.role === "owner").map((m) => m.text).join(" "), created_at: now() });
      const res = resources.find((r) => r.id === d.resource)!;
      hop(convo!, { kind: "done", text: `hop will approve ${firstOf(people[d.person])}'s ${d.action} requests on ${res.name} for you.` });
      convo!.state = "saved";
      return { conversation: convo };
    },

    editCard: async (card_id) => {
      showingCard(card_id);
      hop(convo!, { kind: "text", text: "What should change?" });
      convo!.state = "waiting_for_owner";
      return { conversation: convo };
    },

    closeConversation: async () => {
      convo = null;
      return { conversation: null };
    },

    localStatus: async () => structuredClone(local),

    connectAgent: async (id) => {
      const a = local.agents.find((x) => x.id === id);
      if (!a) throw notFound("agent not found");
      a.connected = true;
      devices[0].agents = devices[0].agents.filter((x) => x.name !== a.name).concat({ name: a.name, state: "connected" });
      return structuredClone(local);
    },

    disconnectAgent: async (id) => {
      const a = local.agents.find((x) => x.id === id);
      if (!a) throw notFound("agent not found");
      a.connected = false;
      devices[0].agents = devices[0].agents.filter((x) => x.name !== a.name);
      return structuredClone(local);
    },

    openFolder: async () => ({ status: "opened" as const }),

    // The fixtures world is always signed in as Maya; these only keep the type.
    login: async () => ({ ...me, token: "fixtures" }),
    register: async () => ({ ...me }),
    clerkExchange: async () => ({ ...me, token: "fixtures" }),
    clerkComplete: async () => ({ ...me, token: "fixtures" }),
    deviceInfo: async () => ({ hostname: "Mayas-MacBook.local", expires_at: iso(clock() + 600_000) }),
    approveDevice: async () => ({ status: "approved" as const }),
    denyDevice: async () => ({ status: "denied" as const }),
  };

  return { api, state: { requests, grants, resources, devices, rules, connections, local } };
}
