// The typed API of docs/internals.md part 3, in two ways: real (the page's
// own origin, see http.ts) and fixtures (VITE_FIXTURES=1: the sample world of
// hop-design.md section 9, in memory, see fixtures.ts). Both have the type Api,
// so a room never knows which one answers it.
import { call } from "./http";
import { makeWorld } from "./fixtures";
import type {
  ActivityResponse, ConnectionsResponse,
  ConversationResponse, DecideResponse, Device, DeviceDecideResponse, DeviceInfoResponse, DevicesResponse,
  GoogleOn, GoogleSwapRequest, GoogleSwapResponse, GrantsResponse, IntegrationsResponse, LocalStatus, LoginRequest, LoginResponse, Me, PersonState, Proposal, ProposalResponse,
  OAuthAnswer, OAuthRequest, RegisterRequest, RegisterResponse,
  Resource, ResourcesResponse, RevokeEverythingResponse, RevokeRuleResponse, Rule, RulesResponse, ServerChange, SetupRequest, SetupStatus,
  WaitingResponse, WebAgentsResponse,
} from "./types";

export interface GrantsQuery { side?: "given" | "held"; person?: string; resource?: string }
export interface ActivityQuery {
  side?: "in" | "out" | "all"; person?: string; resource?: string;
  basis?: string; state?: string; since?: string; before?: string; id?: string; limit?: number;
}

/** "?a=1&b=x" from the defined values, or "" */
export function query(q: object): string {
  const s = new URLSearchParams();
  for (const [k, v] of Object.entries(q)) if (v !== undefined && v !== "") s.set(k, String(v));
  const out = s.toString();
  return out ? "?" + out : "";
}

const get = <T>(path: string) => call<T>("GET", path);
const post = <T>(path: string, body?: unknown, keepalive?: boolean) => call<T>("POST", path, body, keepalive);
const V1 = "/api/v1";

const real = {
  /* who the owner is, and how many requests one person may have waiting for them, and running (3.1) */
  me: () => get<Me>(`${V1}/me`),
  setMaxOpen: (max_open: number) => call<Me>("PUT", `${V1}/me`, { max_open }),

  /* what waits on the owner, and the answer (3.4, 3.5) */
  waiting: () => get<WaitingResponse>(`${V1}/requests`),
  decide: (request_id: string, answer: "allow" | "deny") => post<DecideResponse>(`${V1}/requests/decide`, { request_id, answer }),

  /* the agents' requests: custom resources (contract 5.5) */
  proposal: (id: string) => get<Proposal>(`${V1}/proposals/detail?id=${encodeURIComponent(id)}`),
  /** on: with approve, the actions the owner picked; the others are added
      switched off. A deny is also sent as the page is left (lib/reject.ts) */
  decideProposal: (proposal_id: string, answer: "approve" | "deny", on?: string[]) =>
    post<ProposalResponse>(`${V1}/proposals/decide`, { proposal_id, answer, on }, true),

  /* grants (3.6) */
  grants: (q: GrantsQuery = {}) => get<GrantsResponse>(`${V1}/grants${query(q)}`),
  revokeGrant: (id: number) => post<{ status: "revoked" }>(`${V1}/grants/revoke`, { id }),

  /* resources (3.7) */
  resources: () => get<ResourcesResponse>(`${V1}/resources`),
  switchAction: (resource_id: string, action: string, on: boolean) =>
    post<Resource>(`${V1}/resources/switch`, { resource_id, action, on }),

  /* devices (3.8) */
  devices: () => get<DevicesResponse>(`${V1}/devices`),
  renameDevice: (id: string, name: string) => post<Device>(`${V1}/devices/rename`, { id, name }),
  switchDevice: (id: string, on: boolean) => post<Device>(`${V1}/devices/switch`, { id, on }),
  removeDevice: (id: string) => post<{ status: "removed" }>(`${V1}/devices/remove`, { id }),

  /* web agents: connected straight to the server, with no device */
  webAgents: () => get<WebAgentsResponse>(`${V1}/web-agents`),
  disconnectWebAgent: (id: string) => post<{ status: "disconnected" }>(`${V1}/web-agents/disconnect`, { id }),
  /** the prompt for an agent was copied: only the sample world hears of it, and an agent connects there */
  promptCopied: () => {},

  /* the log (3.9) */
  activity: (q: ActivityQuery = {}) => get<ActivityResponse>(`${V1}/activity${query(q)}`),

  /* people (3.1, 3.2, 3.3) */
  connections: () => get<ConnectionsResponse>(`${V1}/connections`),
  findPerson: (username: string) => post<PersonState>(`${V1}/getUserByUsername`, { username }),
  askToConnect: (username: string) => post<PersonState>(`${V1}/connections/request`, { username }),
  acceptConnection: (username: string) => post<PersonState>(`${V1}/connections/accept`, { username }),
  declineConnection: (username: string) => post<PersonState>(`${V1}/connections/decline`, { username }),
  removeConnection: (username: string) => post<PersonState>(`${V1}/connections/remove`, { username }),
  revokeEverything: (username: string) => post<RevokeEverythingResponse>(`${V1}/connections/revoke-everything`, { username }),

  /* rules and the rule conversation (3.10). time is appTime() of lib/time.ts */
  rules: () => get<RulesResponse>(`${V1}/rules`),
  rule: (id: number) => get<Rule>(`${V1}/rules/detail?id=${id}`),
  revokeRule: (id: number) => post<RevokeRuleResponse>(`${V1}/rules/revoke`, { id }),
  conversation: () => get<ConversationResponse>(`${V1}/rules/conversation`),
  /** replaces: from Edit on a saved rule, that rule's id (04 open point 5) */
  say: (text: string, time: string, replaces?: number) => post<ConversationResponse>(`${V1}/rules/conversation/message`, { text, time, replaces }),
  acceptCard: (card_id: string) => post<ConversationResponse>(`${V1}/rules/conversation/accept`, { card_id }),
  editCard: (card_id: string) => post<ConversationResponse>(`${V1}/rules/conversation/edit`, { card_id }),
  closeConversation: () => post<ConversationResponse>(`${V1}/rules/conversation/close`),

  /* the local door, client mode only (4.9) */
  localStatus: () => get<LocalStatus>("/local/v1/status"),
  connectAgent: (id: string) => post<LocalStatus>("/local/v1/agents/connect", { id }),
  disconnectAgent: (id: string) => post<LocalStatus>("/local/v1/agents/disconnect", { id }),
  openFolder: () => post<{ status: "opened" }>("/local/v1/open-folder"),
  /** a folder shared where it is, with read and ask only; its name is the folder's own */
  linkFolder: (folder: string) => post<{ status: "linked"; name: string }>("/local/v1/links", { folder }),
  unlinkFolder: (resource_id: string) => post<{ status: "unlinked" }>("/local/v1/links/remove", { resource_id }),
  /** a folder copied, whole, into the hop folder, where it has read, ask and write */
  copyFolder: (folder: string) => post<{ status: "copied"; name: string }>("/local/v1/copy", { folder }),
  /** the apps Claude Code uses. Each look starts a program on this Mac: ask
      on opening and focus, on an interval only while one is adding or looking */
  integrations: () => get<IntegrationsResponse>("/local/v1/integrations"),
  /** on: the actions picked; value: what only the owner knows, "" when the card has none */
  addIntegration: (id: string, on: string[], value: string) => post<{ status: "adding" }>("/local/v1/integrations/add", { id, on, value }),
  suggestActions: (id: string) => post<{ status: "looking" }>("/local/v1/integrations/suggest", { id }),
  stopSuggesting: (id: string) => post<{ status: "stopped" }>("/local/v1/integrations/suggest/stop", { id }),
  /** the owner's words written out clearly by their Claude Code, or as they are when that fails */
  clearWords: (words: string, about: string) => post<{ words: string }>("/local/v1/claude/clear", { words, about }),
  openClaude: (text: string) => post<{ status: "opened" }>("/local/v1/claude/open", { text }),
  changeServer: (server: string) => post<ServerChange>("/local/v1/server/change", { server }),
  serverChange: () => get<ServerChange>("/local/v1/server/change"),
  stopServerChange: () => post<ServerChange>("/local/v1/server/stop"),
  /** the Hop app before this Mac is set up: the door signs in (step 1), then
      takes the hop folder (step 2), or first another folder the owner picked;
      /welcome ends with welcomeDone */
  setUp: (body: SetupRequest) => post<LocalStatus | SetupStatus>("/local/v1/setup", body),
  setUpFolder: () => post<LocalStatus>("/local/v1/setup/folder"),
  chooseSetUpFolder: (folder: string) => post<SetupStatus>("/local/v1/setup/folder/choose", { folder }),
  /** step 1 by way of the browser: the door starts the sign in of hop init at
      server and opens its page; the setup status then has browser */
  setUpBrowser: (server: string) => post<LocalStatus | SetupStatus>("/local/v1/setup/browser", { server }),
  stopSetUpBrowser: () => post<LocalStatus | SetupStatus>("/local/v1/setup/browser/stop"),
  welcomeDone: () => post<LocalStatus>("/local/v1/welcome/done"),
  /** the Hop app only: this Mac signs out, and keeps its folder and its device */
  signOutMac: () => post<{ status: "signed out" }>("/local/v1/signout"),
  /** moves the hop folder itself into to, keeping its name */
  moveFolder: (to: string) => post<LocalStatus>("/local/v1/folder/move", { to }),

  /* signing in when the app runs on its own (3.1) */
  login: (body: LoginRequest) => post<LoginResponse>(`${V1}/login`, body),
  register: (body: RegisterRequest) => post<RegisterResponse>(`${V1}/register`, body),
  /** whether server ("" for this page's own) signs in with Google. A plain
      fetch on purpose: the door's key and a session never go to a server this
      way. Anything but a 200 that says on is off. */
  googleOn: async (server = ""): Promise<GoogleOn> => {
    try {
      const res = await fetch(`${server}${V1}/auth/google`, { headers: { Accept: "application/json" } });
      return { on: res.status === 200 && (await res.json())?.on === true };
    } catch {
      return { on: false };
    }
  },
  googleSwap: (body: GoogleSwapRequest) => post<GoogleSwapResponse>(`${V1}/auth/google/swap`, body),
  deviceInfo: (code: string) => get<DeviceInfoResponse>(`${V1}/device/info?code=${encodeURIComponent(code)}`),
  approveDevice: (user_code: string) => post<DeviceDecideResponse>(`${V1}/device/approve`, { user_code }),
  denyDevice: (user_code: string) => post<DeviceDecideResponse>(`${V1}/device/deny`, { user_code }),
  oauthRequest: (id: string) => get<OAuthRequest>(`${V1}/oauth/request?id=${encodeURIComponent(id)}`),
  oauthAllow: (id: string) => post<OAuthAnswer>(`${V1}/oauth/allow`, { id }),
  oauthDeny: (id: string) => post<OAuthAnswer>(`${V1}/oauth/deny`, { id }),
};

export type Api = typeof real;

export const FIXTURES = import.meta.env.VITE_FIXTURES === "1";

export const api: Api = FIXTURES ? makeWorld({ pace: 1 }).api : real;
