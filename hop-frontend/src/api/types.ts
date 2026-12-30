// docs/internals.md, parts 3 and 4. Times are RFC 3339 in UTC, or null.
// The block from Mark to LocalStatus is part 6.2 of the contract, word for
// word; the server builds its JSON to match it. The shapes after it are the
// routes the contract keeps from docs/contract.md (sign in, people, devices).

export type Mark = "who" | "act" | "res" | "time" | "rule";
export interface Part { t: string; m?: Mark }
// A sentence made by the server. Render parts in order; "'" shows as "’";
// a [[moment]] token shows in the viewer's own time.
export interface Sentence { text: string; parts: Part[] }

export interface Person { username: string; name: string } // name may be ""

export type NeedsKind = "nothing" | "question" | "instruction" | "params";
export type GivesKind = "text" | "file" | "version" | "fields";
export interface Param { name: string; type: "date" | "number" | "one_of"; choices?: string[] }
export interface Field { name: string; about: string }
export interface Needs { kind: NeedsKind; params?: Param[] }
export interface Gives { kind: GivesKind; fields?: Field[] }
export interface Inputs { question?: string; instruction?: string; params?: Record<string, string> }

export type Period = "once" | "span" | "forever";
export type RequestState = "waiting" | "allowed" | "denied" | "lapsed" | "ran" | "failed";
export type Basis = "own" | "grant" | "rule" | "owner";

export interface Me { id: string; username: string; name: string; email: string; timezone: string; max_open?: number } // max_open: requests one person may have waiting at once, and running at once; absent from an older server

export interface ConnectionRow {
  username: string; name: string;
  state: "connected" | "received" | "sent";
  created_at: string; accepted_at: string | null; last_asked_at: string | null;
}

export interface WaitingRequest {
  id: string;
  person: Person;
  resource: { id: string; name: string };
  device: { id: string; name: string };
  action: string; act_phrase: string;
  inputs: Inputs;
  period: Period; period_seconds: number | null;
  time_words: string;  // "for 1 hour" | "once" | "forever"
  allow_words: string; // "1 hour" | "once" | "forever"
  sentence: Sentence;
  created_at: string;
}
export interface WaitingResponse {
  requests: WaitingRequest[];
  connections: { username: string; name: string; created_at: string }[];
  proposals?: ProposalCard[]; // absent from a server older than custom resources: read it as []
}

// The agents' requests: custom resources (custom resources contract 7.1).
export interface Limit { days_back?: number; days_ahead?: number; least?: number; most?: number }
export interface ProposalServer { kind: "connector" | "url"; name?: string; url?: string }
/** an action as its draft has it, before the server's words for it */
export interface ActionDraft {
  name: string; prompt: string;
  does?: string;   // one line in plain technical words; absent from an older client
  effect?: string; // only with changes: completes "people you allow can ..."
  changes: boolean; tool: string;
  arguments: Record<string, unknown>;
  needs: Needs; limits?: Record<string, Limit>; gives: Gives;
}
export interface ProposalAction extends ActionDraft {
  param_words: { name: string; words: string }[];
  needs_words: string; gives_words: string; tool_words: string;
  changes_words: string; // "" when it changes nothing
  // in a change that waits, both absent from an older server
  changed?: string[];    // how it differs from the one that runs, a line for each thing
  anew?: boolean;        // it keeps its name and calls something else: nobody holds it any more
}
export type ProposalState = "waiting" | "approved" | "denied" | "replaced" | "gone";
export interface ProposalCard {
  id: string; agent: string; kind: "add" | "change"; name: string;
  key?: string;          // the resource's key on its device: a newer proposal of the same one has it too
  server_words?: string; // "Google Calendar". Both absent from an older server
  device: { id: string; name: string };
  sentence: Sentence;
  created_at: string;
}
export interface Proposal extends ProposalCard {
  state: ProposalState;
  decided_at: string | null;
  resource: { id: string; name: string } | null;
  server: ProposalServer; server_words: string;
  actions: ProposalAction[];
  notes: string[];
  tried_words: string;
}
export interface ProposalResponse { proposal: Proposal }
export interface Setup {
  proposal_id: string; agent: string;
  server: ProposalServer; server_words: string;
  actions: ProposalAction[];
  approved_at: string;
  waiting: string | null;
}

export interface GrantRef {
  id: number; period: Period; made_by: "owner" | "rule"; ends_at: string | null; live: boolean;
}
export interface RuleRef { id: number; name: string; sentence: Sentence; created_at: string }

export type StoredResult =
  | { kind: "text"; text: string }
  | { kind: "fields"; fields: Record<string, string> }
  | { kind: "version"; name: string }
  | { kind: "file"; name: string };

export interface ActivityItem {
  id: string;
  side: "in" | "out";
  person: Person;               // in: who asked; out: whose resource
  agent: string;                // out: the label of the owner's agent that asked
  resource: { id: string | null; name: string };
  action: string; act_phrase: string;
  inputs: Inputs;
  period: Period; period_seconds: number | null; time_words: string;
  state: RequestState;
  reason: string | null;        // in only
  basis: Basis | null;          // in only
  rule: RuleRef | null;         // in only
  grant: GrantRef | null;       // in only
  device: { id: string; name: string } | null; // in only
  result: StoredResult | null;
  told: string | null;          // what the asker was told when it did not go through, or why a result that ran was not handed over
  may_have_run?: boolean;       // a custom run its device took: its call may have gone out. True on one that ran too, so read state first. Absent from an older server
  detail?: string;              // in only: the device's own reason for a failed run
  line: Sentence;
  created_at: string; decided_at: string | null; done_at: string | null;
}
export interface ActivityResponse { items: ActivityItem[] }
export interface DecideResponse { request: ActivityItem }

export interface Grant {
  id: number;
  person: Person;
  resource: { id: string | null; name: string };
  action: string; act_phrase: string;
  period: Period;
  created_at: string; ends_at: string | null;
  made_by?: "owner" | "rule";              // side=given only
  rule?: { id: number; name: string } | null; // side=given only
  line?: Sentence;                         // side=given only
}
export interface GrantsResponse { grants: Grant[] }

export interface ResourceAction {
  name: string; needs: Needs; gives: Gives; on: boolean; held: number;
  needs_words: string; gives_words: string;
}
export interface Resource {
  id: string; name: string;
  kind: "file" | "folder" | "custom";
  about: string;
  device: { id: string; name: string };
  actions: ResourceAction[];
  shared: number;
  last_accessed_at: string | null;
  created_at: string;
  setup?: Setup | null; // a custom resource an approved proposal defines; absent from an older server
}
export interface ResourcesResponse { resources: Resource[] }

export interface Agent { name: string; state: "connected" | "not connected" }
export interface Device {
  id: string; ident: string; name: string;
  online: boolean; last_seen: string | null; answer_requests: boolean;
  agents: Agent[];
  resources: number; resources_on: number;
  last_request_at: string | null; created_at: string;
}
// A device that joined in the last 24 hours, also one removed since: it is not in devices then.
export interface JoinedDevice { id: string; name: string; created_at: string; removed: boolean }
export interface DevicesResponse { devices: Device[]; joined?: JoinedDevice[] } // joined: newest first; absent from an older server

// A web agent: connected straight to the server, with no device. It only asks.
// host is where it runs ("claude.ai"), "" with local for one on the owner's computer.
export interface WebAgent { id: string; name: string; host: string; local: boolean; created_at: string; last_asked_at: string | null }
export interface WebAgentsResponse { agents: WebAgent[] }

export interface Rule {
  id: number; name: string;
  person: Person;
  resource: { id: string; name: string; gone: boolean };
  action: string | null;
  access: "allow" | "deny";
  starts_at: string; ends_at: string | null;
  status: "active" | "revoked"; ended: boolean;
  sentence: Sentence;
  typed: string;
  answered: number; refused: number; grants_made: number;
  created_at: string; revoked_at: string | null;
}
export interface RulesResponse { rules: Rule[] }
export interface RevokeRuleResponse { status: "revoked"; sentence: string }

export interface Card {
  id: string;
  kind: "add" | "remove";
  sentences: Sentence[];
  notes: string[];
  showing: boolean;
}
export interface Message {
  id: number;
  role: "owner" | "hop";
  kind: "text" | "card" | "done" | "give_up";
  text?: string;
  card?: Card;
}
export interface Conversation {
  id: string;
  state: "waiting_for_owner" | "waiting_for_decision" | "running" | "saved" | "given_up" | "closed";
  messages: Message[];
}
export interface ConversationResponse { conversation: Conversation | null }

// The local door (client mode only).
export interface LocalStatus {
  server: string;
  username: string;
  device: { id: string; ident: string; name: string };
  hop_folder: string;
  agents: { id: string; name: string; found: boolean; connected: boolean }[];
  app?: true; // the door belongs to the Hop app ("hop app"), not to hop run
  welcome?: true; // steps 3 and 4 of setting up are not done yet (/welcome)
  latest?: string; // the Hop app: the newest release of Hop for Mac its client has seen, such as "1.0.210"
  // the folders this device shares where they are (linked folders); resource_id is "" until the server gave one
  links?: { folder: string; name: string; resource_id: string }[];
}
// The Hop app's door before this Mac is set up: step 1, sign in, or with step
// "folder" step 2, signed in with no hop folder yet. hop_folder is the folder
// "Use this folder" takes, found whether it is there, items how many things in
// it would become resources, and message says why it cannot be taken ("" when it can).
// browser: the Hop app's sign in in the browser, "waiting" (verify_url,
// user_code) or "failed" (message); only while one waits or after one failed.
export interface SetupStatus {
  app: true; setup: true; step?: "folder"; server: string; username: string; hop_folder?: string; found?: boolean; items?: number;
  message: string; browser?: ServerChange; latest?: string;
}
// POST /local/v1/setup: sign in, or with new make the account first.
export interface SetupRequest { server: string; username: string; password: string; new?: boolean; name?: string; email?: string }
// Change server (GET and POST /local/v1/server/change, POST /local/v1/server/stop).
export interface ServerChange {
  state: "none" | "waiting" | "done" | "failed";
  server?: string;     // the server it changes to
  verify_url?: string; // waiting: the page that approves this device there
  message?: string;    // failed: what went wrong, in plain words
  old_server?: string; // done: the server it left, which still lists the device
  device_id?: string;  // done: this device's id on the new server
  user_code?: string;  // waiting, in the Hop app's browser sign in only: the code to approve
}

// The Hop app's shell answers these (window.webkit.messageHandlers.hopAsk).
export type ShellAsk = { ask: "login" } | { login: boolean } | { ask: "folder" } | { update: true };
// Open Hop when you log in: can is false when Hop is not in an Applications folder.
export interface LoginItem { on: boolean; can: boolean; version: string }
export interface FolderPick { path: string | null }
// Update Hop: started, and Hop quits by itself; or why it could not start, in one sentence.
export interface UpdateStart { started: boolean; message?: string }

// GET /local/v1/integrations: the apps Claude Code has connected on this Mac,
// hop's own two first, and how each stands here.
export type IntegrationState =
  | "unknown"       // nothing is ready for it: "Suggest actions"
  | "looking" | "offer" | "adding" | "failed" | "waiting" | "added";
export interface IntegrationAction extends ActionDraft {
  asks?: boolean;  // its call needs the value of field
  picked: boolean; // picked at first; in failed, as in that click
}
export interface IntegrationField { label: string; hint: string; missing: string; value: string }
export interface Integration {
  id: string; name: string; state: IntegrationState;
  by?: "hop" | "claude"; // who wrote the actions
  problem?: string;      // one sentence for the owner
  field?: IntegrationField;
  actions?: IntegrationAction[]; // in offer and failed
  resource_id?: string;  // added: the server's id of the resource, once known
}
export interface IntegrationsResponse { integrations: Integration[] }

/* ---- Kept routes (contract part 3.1, shapes from docs/contract.md) ---- */

// POST /getUserByUsername and the four connection POSTs answer this.
export interface PersonState {
  username: string;
  name: string;
  state: "none" | "sent" | "received" | "connected" | "self";
}
export interface ConnectionsResponse { connections: ConnectionRow[] }
export interface RevokeEverythingResponse { grants_ended: number; rules_revoked: number }

export interface RegisterRequest { username: string; name: string; email: string; password: string }
export interface RegisterResponse { id: string; username: string; name: string; email: string }
export interface LoginRequest { username: string; password: string }
export interface LoginResponse { id: string; username: string; name: string; email: string; token: string }

// Google sign in, run by the server. GET /api/v1/auth/google says whether it
// is on; POST /api/v1/auth/google/swap trades the hand-over of the address for
// a session, or asks for a username (a new account) or a password (to link).
export interface GoogleOn { on: boolean }
export interface GoogleSwapRequest { handover: string; username?: string; password?: string }
export type GoogleSwapResponse =
  | LoginResponse
  | { step: "username"; email: string; suggestion: string }
  | { step: "password"; email: string; username: string };

// The browser half of a device's sign-in (hop init). elsewhere: it was started on another network than this browser is on.
export interface DeviceInfoResponse { hostname: string; expires_at: string; elsewhere?: boolean }
export interface DeviceDecideResponse { status: "approved" | "denied" }

// A web agent that waits for Allow (/allow?request=), and where the browser goes after the answer.
export interface OAuthRequest { name: string; host: string; local: boolean }
export interface OAuthAnswer { redirect: string }
