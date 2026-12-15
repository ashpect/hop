// types.ts — DTOs transcribed verbatim from the Go server (field names match the
// JSON tags exactly). The ✅ shapes mirror live handlers; the 🆕 v2 shapes are
// FE-defined contracts the backend will implement later (see the plan).

/* ============ auth (user package) ============ */
export interface RegisterRequest {
  username: string;
  name: string;
  email: string;
  password: string;
}
// POST /register → no token (auto-login after).
export interface RegisterResponse {
  id: string;
  username: string;
  name: string;
  email: string;
}
export interface LoginRequest {
  username: string;
  password: string;
}
export interface LoginResponse {
  id: string;
  username: string;
  name: string;
  email: string;
  token: string; // JWT
}

/* ============ google sign-in (Clerk token exchange) ============ */
// POST /auth/clerk — trade a Clerk session token for a hop session. Two
// answers: a normal login, or "this Google account is new here, pick a hop
// name first" (signup_token = the one-time capability to create the account).
export interface ClerkExchangeRequest {
  clerk_token: string;
}
export interface NeedsUsernameResponse {
  needs_username: true;
  signup_token: string;
}
export type ClerkAuthResponse =
  | (LoginResponse & { needs_username?: false })
  | NeedsUsernameResponse;
// POST /auth/clerk/complete — claim the name, get the account + JWT.
export interface ClerkCompleteRequest {
  signup_token: string;
  username: string;
  name?: string; // Google's display name; omitted → the account is named after its username
}

/* ============ resources catalog (types.Catalog) ============ */
export interface CatalogVerb {
  id: number;
  name: string;
}
export interface CatalogEntry {
  type_id: number;
  type: string;
  custom: boolean; // false = builtin taxonomy
  verbs: CatalogVerb[];
}
export interface ResourcesResponse {
  resources: CatalogEntry[];
}

/* ============ access requests ============ */
export interface PendingRequest {
  id: string;
  requester_id: string;
  requester_username: string;
  resource_id: string;
  resource_type: string;
  permission: string;
  hop_id?: string | null;
  status: string;
  created_at: string;
  decided_at?: string | null;
}
export interface RequestsListResponse {
  pending: PendingRequest[];
}

export interface DecideRequest {
  request_id: string;
  decision: "approve" | "reject";
  ttl_hours?: number; // omit → 1h; -1 → forever
}
export interface DecideResponse {
  request_id: string;
  status: string; // approved | rejected
  expires_at?: string | null;
}

/* ============ grants ============ */
export interface Grant {
  grantee_id: string;
  grantee_username: string;
  resource_id: string;
  resource_type: string;
  permission: string;
  created_at: string;
  expires_at?: string | null; // null = forever
  made_by: "owner" | "rule";
  rule_id?: number | null; // the rule that made it; null when made_by = "owner"
}
export interface GrantsListResponse {
  grants: Grant[];
}
export interface RevokeGrantRequest {
  grantee_username: string;
  resource_type?: string; // omit BOTH → revoke-all for the grantee
  permission?: string;
}

/* ============ rules ============ */
// One rule of the caller's, as GET /rules and GET /rules/detail return it.
export interface Rule {
  id: number;
  username: string; // the person the rule is about
  name: string;
  resource_type: string;
  permission: string;
  access: "allow" | "deny";
  starts_at: string; // RFC3339 UTC
  ends_at: string | null; // null = forever
  status: "active" | "revoked";
  card_sentence: string; // the one line every screen shows; moments as [[RFC 3339 UTC]] tokens (<Sentence>)
  typed_sentence: string; // what the owner typed; rule page only, shown as plain text
  created_at: string;
  revoked_at: string | null; // null while active
}
export interface RulesListResponse {
  rules: Rule[];
}
export interface RevokeRuleRequest {
  id: number;
}

/* ============ rule conversation ============ */
// GET /rules/conversation and every POST /rules/conversation/* answer { conversation }.
export type RuleConversationState =
  | "waiting_for_owner" // the owner may type
  | "waiting_for_decision" // a card is showing: Accept, Edit, or type a change
  | "running" // Hop is answering: poll GET
  | "saved" // ended with the "Done" message
  | "given_up" // ended with the give-up sentence
  | "closed"; // ended: New rule, a failed first message, or timed out
export interface RuleCard {
  id: string; // Accept and Edit send it back as card_id
  sentences: string[]; // fixed wording, moments as [[RFC 3339 UTC]] tokens (<Sentence>)
  showing: boolean; // the card now showing: only it has Accept and Edit
}
export interface RuleMessage {
  id: number; // increasing, not consecutive
  role: "owner" | "hop";
  kind: "text" | "card" | "done" | "give_up";
  text?: string; // every kind but "card"; only "done" goes through <Sentence>
  card?: RuleCard; // kind "card" only
}
export interface RuleConversation {
  id: string;
  state: RuleConversationState;
  messages: RuleMessage[]; // oldest first
}
export interface RuleConversationResponse {
  conversation: RuleConversation | null;
}
export interface RuleMessageRequest {
  text: string;
  time: string; // appTime(): RFC 3339 with the browser's UTC offset
}
export interface RuleCardRequest {
  card_id: string;
}

/* ============ connections ============ */
// POST /getUserByUsername and every POST /connections/* action.
export type ConnectionState = "none" | "sent" | "received" | "connected" | "self";
export interface PublicUser {
  username: string;
  name: string;
  state: ConnectionState;
}
// GET /connections, one row per person the caller has a row with.
export interface Connection {
  username: string;
  name: string;
  state: "connected" | "sent" | "received";
  created_at: string; // RFC3339 UTC, when the ask was made
  accepted_at: string | null; // null while pending
}
export interface ConnectionsListResponse {
  connections: Connection[];
}
// Body of request, accept, decline and remove.
export interface ConnectionTarget {
  username: string;
}

/* ============ access check ============ */
export interface AccessCheckResponse {
  allowed: boolean;
  reason: string;
}

/* ============ hops feed ============ */
export type HopStatus =
  | "received"
  | "invalid"
  | "pending_approval"
  | "denied"
  | "dispatched"
  | "responded"
  | "declined"
  | "failed"
  | string;
export interface HopView {
  id: string;
  direction: "sent" | "received";
  counterparty: string;
  resource_type?: string | null;
  action?: string | null;
  status: HopStatus;
  status_reason?: string | null;
  message: string;
  response_text?: string | null;
  response_has_text: boolean;
  created_at: string;
  rule_id?: number | null; // received rows a rule refused; never on a sent row
  denied_by?: "rule" | "owner" | null; // received + denied rows only
  approved?: boolean; // a waiting request whose ask the owner approved: it was not sent
}
export interface HopsListResponse {
  hops: HopView[];
}

/* ============ api keys ============ */
export interface CreateKeyRequest {
  label: string;
}
export interface CreateKeyResponse {
  id: string;
  key: string; // full key — shown ONCE
  prefix: string;
  label?: string;
}
export interface KeyView {
  id: string;
  prefix: string;
  label?: string;
  created_at: string;
  last_used_at?: string | null;
  revoked: boolean;
}
export interface KeysListResponse {
  keys: KeyView[];
}
export interface RevokeKeyRequest {
  id: string;
}

/* ============ pairing (device-flow connect) ============ */
export interface PairStartResponse {
  id: string; // opaque handle for status polling
  code: string; // HOP-XXXXXX — shown to the user, pasted into their agent
  expires_in: number; // seconds
}
export interface PairStatusResponse {
  status: "pending" | "claimed" | "expired";
  claimed: boolean;
}

/* ============ device flow (CLI login through the browser) ============ */
// What /device shows before anyone clicks: which machine is asking, and how
// long the code has left. Deliberately carries no identity.
export interface DeviceInfoResponse {
  hostname: string;
  expires_at: string; // RFC3339, UTC
}
export interface DeviceDecideResponse {
  status: "approved" | "denied";
}

/* ============ daemon ============ */
export interface DaemonStatus {
  registered: boolean;
  endpoint_url?: string; // left out for a pull daemon
  kind?: "daemon" | "agent"; // agent = the person's own agent (hop_setup, pairing)
  transport?: "push" | "pull";
  last_seen?: string | null;
  updated_at?: string | null;
}
export interface RegisterDaemonRequest {
  kind?: "daemon" | "agent"; // the server's default is "daemon"
  transport?: "push" | "pull"; // the server's default is "push"
  endpoint_url: string;
}
export interface RegisterDaemonResponse {
  endpoint_url: string;
  secret: string; // shown ONCE
  status: "registered" | "rotated" | string;
}

/* ============ 🆕 me / settings (v2, FE-defined) ============ */
export interface Me {
  id: string;
  username: string;
  name: string;
  email: string;
  timezone: string; // IANA, e.g. "Asia/Kolkata"
}
export interface UpdateMeRequest {
  name?: string;
  timezone?: string;
}

/* ============ 🆕 custom resource types (v2, FE-defined) ============ */
export interface CreateResourceTypeRequest {
  name: string;
  verbs: string[];
}
