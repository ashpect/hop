package db

import (
	"strings"
	"time"
	"unicode/utf8"
)

// User represents a user in the system
// Schema: id, username, name, email, password, timezone, created_at
type User struct {
	ID       string `json:"id" db:"id"`
	Username string `json:"username" db:"username"`
	Name     string `json:"name" db:"name"`
	Email    string `json:"email" db:"email"`
	Password string `json:"-" db:"password"` // Exclude from JSON for security
	// Timezone is the user's IANA zone (e.g. "Asia/Kolkata"), stored and shown
	// by /api/v1/me only (docs/contract.md). Default UTC.
	Timezone string `json:"timezone" db:"timezone"`
	// ClerkUserID is the external identity ("sign in with Google via Clerk" —
	// the Clerk `sub`), empty for password accounts. Stored NULL when empty so
	// the UNIQUE index admits every password account (MySQL treats NULLs as
	// distinct). Never serialized: it is an auth-internal join key.
	ClerkUserID string    `json:"-" db:"clerk_user_id"`
	CreatedAt   time.Time `json:"created_at" db:"created_at"`
}

// ResourceType represents a type of resource. OwnerID nil = builtin taxonomy
// (calendar, documents, reminder, notes, contacts); non-nil = a
// user-defined custom type. A receiver's catalog = builtins + their own
// custom types.
type ResourceType struct {
	ID        int       `json:"id" db:"id"`
	OwnerID   *string   `json:"owner_id" db:"owner_id"`
	Name      string    `json:"name" db:"name"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
}

// ResourcePermission represents a permission for a resource type
// e.g., calendar → read, calendar → write, filevault → fileread, etc.
type ResourcePermission struct {
	ID             int    `json:"id" db:"id"`
	ResourceTypeID int    `json:"resource_type_id" db:"resource_type_id"`
	Name           string `json:"name" db:"name"`
}

// Resource represents a resource owned by a user
// This is a relationship table that defines which user has which resource
type Resource struct {
	ID             string    `json:"id" db:"id"`
	ResourceTypeID int       `json:"resource_type_id" db:"resource_type_id"`
	OwnerID        string    `json:"owner_id" db:"owner_id"`
	CreatedAt      time.Time `json:"created_at" db:"created_at"`
}

// AccessGrant represents a grant of permission to a user for a resource
// This is the main table for authorization checks
// Composite primary key: (user_id, resource_id, permission_id)
type AccessGrant struct {
	UserID       string     `json:"user_id" db:"user_id"`
	ResourceID   string     `json:"resource_id" db:"resource_id"`
	PermissionID int        `json:"permission_id" db:"permission_id"`
	CreatedAt    time.Time  `json:"created_at" db:"created_at"`
	ExpiresAt    *time.Time `json:"expires_at" db:"expires_at"`
}

// AccessRequestStatus represents the status of an access request
type AccessRequestStatus string

const (
	AccessRequestStatusPending  AccessRequestStatus = "pending"
	AccessRequestStatusApproved AccessRequestStatus = "approved"
	AccessRequestStatusRejected AccessRequestStatus = "rejected"
)

// AccessRequest represents a request for access to a resource
// Part of the approval flow system. HopID links back to the hop whose denied
// grant check created this request (nil when created another way).
type AccessRequest struct {
	ID           string              `json:"id" db:"id"`
	HopID        *string             `json:"hop_id" db:"hop_id"`
	RequesterID  string              `json:"requester_id" db:"requester_id"`
	ResourceID   string              `json:"resource_id" db:"resource_id"`
	PermissionID int                 `json:"permission_id" db:"permission_id"`
	Status       AccessRequestStatus `json:"status" db:"status"`
	ApproverID   *string             `json:"approver_id" db:"approver_id"`
	CreatedAt    time.Time           `json:"created_at" db:"created_at"`
	DecidedAt    *time.Time          `json:"decided_at" db:"decided_at"`
}

// ConnectionStatus is the state of a connections row.
type ConnectionStatus string

const (
	ConnectionStatusPending  ConnectionStatus = "pending"
	ConnectionStatusAccepted ConnectionStatus = "accepted"
)

// Connection is one row per pair of people, whoever asked (UserLow < UserHigh).
type Connection struct {
	ID          int64            `json:"id" db:"id"`
	UserLow     string           `json:"user_low" db:"user_low"`
	UserHigh    string           `json:"user_high" db:"user_high"`
	RequestedBy string           `json:"requested_by" db:"requested_by"`
	Status      ConnectionStatus `json:"status" db:"status"`
	CreatedAt   time.Time        `json:"created_at" db:"created_at"`
	AcceptedAt  *time.Time       `json:"accepted_at" db:"accepted_at"`
}

// Daemon is the receiver endpoint registered for a user. One per user.
// Secret is generated at registration and sent as X-Hop-Secret on dispatch;
// kept, not hashed, because the server must present it (see docs/daemon.md).
// It is excluded from JSON so it never leaks through an API response.
// Adapter/Mode/InboundToken carry the connector adapter model for kind='agent'
// (docs/daemon.md §5): adapter = trigger flavor (payload/auth/path), mode =
// sync (reply in the HTTP response) or async (reply via the per-hop callback),
// InboundToken = the AGENT'S own trigger credential (OpenClaw hooks.token /
// Hermes API_SERVER_KEY) — also excluded from JSON.
type Daemon struct {
	UserID       string `json:"user_id" db:"user_id"`
	EndpointURL  string `json:"endpoint_url" db:"endpoint_url"`
	Secret       string `json:"-" db:"secret"`
	Kind         string `json:"kind" db:"kind"`       // daemon (hop-daemon wire) | agent (bare webhook, Case A)
	Adapter      string `json:"adapter" db:"adapter"` // generic | openclaw | hermes (kind=agent only)
	Mode         string `json:"mode" db:"mode"`       // sync | async
	InboundToken string `json:"-" db:"inbound_token"`
	// Transport: push = the server POSTs to EndpointURL; pull = the daemon
	// dials out with a secret-authed long-poll (no endpoint, NAT-safe).
	Transport string     `json:"transport" db:"transport"`
	LastSeen  *time.Time `json:"last_seen" db:"last_seen"`
	UpdatedAt time.Time  `json:"updated_at" db:"updated_at"`
}

// DaemonCapability is one tool the receiver's agent self-reported via the
// hop_sync_capabilities MCP tool (docs/contract.md). Advisory only —
// grants never consult this; MappedType (nil = unmapped) is the builtin
// resource type a curated substring table matched the tool onto.
type DaemonCapability struct {
	UserID      string    `json:"user_id" db:"user_id"`
	ToolName    string    `json:"tool_name" db:"tool_name"`
	Description string    `json:"description" db:"description"`
	MappedType  *string   `json:"mapped_type" db:"mapped_type"`
	UpdatedAt   time.Time `json:"updated_at" db:"updated_at"`
}

// APIKey is a long-lived per-user credential for the /mcp connection (a hop
// "personal access token"). The full key is shown once at creation; we store
// only its SHA-256 hash (KeyHash, never serialized) plus a short display
// Prefix. RevokedAt set = dead. The sender's MCP client presents the key as
// `Authorization: Bearer <key>`; see internal/app/mcp/hop_send.go.
type APIKey struct {
	ID         string     `json:"id" db:"id"`
	UserID     string     `json:"user_id" db:"user_id"`
	KeyHash    string     `json:"-" db:"key_hash"`
	Prefix     string     `json:"prefix" db:"prefix"`
	Label      string     `json:"label" db:"label"`
	CreatedAt  time.Time  `json:"created_at" db:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at" db:"last_used_at"`
	RevokedAt  *time.Time `json:"revoked_at" db:"revoked_at"`
}

// HopStatus is the lifecycle state of a hop. A row is created at its first
// decided status (invalid, failed, denied, pending_approval, queued or
// dispatched); nothing writes received. Transitions:
//
//	pending_approval → denied | failed
//	queued → dispatched | failed (janitor, or a claim after its access ended)
//	dispatched → responded | declined | failed
//
// invalid: recipient or resource/action could not be resolved.
// denied: the sender is not a connection, a deny rule answered, the owner
// rejected the ask it waited on (or a connection remove did), or the
// prompt-injection screen blocked a granted request before dispatch.
// pending_approval: no grant — an access_requests row was created or joined.
// It is never sent: after an approval the sender sends again.
// queued: an allowed hop waiting for a pull-transport daemon's long-poll to
// claim it (claim = the move to dispatched).
// declined: the receiver answered "declined" (a push reply, a pull result
// or an async callback).
// failed: daemon offline / error / timeout (reason in StatusReason).
type HopStatus string

const (
	HopStatusReceived        HopStatus = "received"
	HopStatusInvalid         HopStatus = "invalid"
	HopStatusPendingApproval HopStatus = "pending_approval"
	HopStatusDenied          HopStatus = "denied"
	HopStatusQueued          HopStatus = "queued"
	HopStatusDispatched      HopStatus = "dispatched"
	HopStatusResponded       HopStatus = "responded"
	HopStatusDeclined        HopStatus = "declined"
	HopStatusFailed          HopStatus = "failed"
)

// The notes' sentences for a refused request (03-grants.md "What the person
// asking sees"), stored as the hop's status_reason. A rule's deny and the
// owner's reject read the same, so the sender cannot tell them apart.
const (
	DeniedByOwner = "Denied by the owner."
	NotConnected  = "You are not connected to this person."
)

// NoErrorDetail is the reason stored when a receiver answers "error" with no
// text: a push reply, a pull result or an async callback.
const NoErrorDetail = "receiver reported an error (no detail)"

// AccessEnded is the reason stored for a queued hop whose access ended before
// the pull daemon's poll claimed it. A sender still waiting hears it as it is.
const AccessEnded = "The access ended before this request was picked up. Send it again."

// Hop is one row per hop_send call — failures included. Replaces the old
// AuditEvent: the row is created at receipt and its status updated through
// the lifecycle, doubling as the audit feed and the dashboard hops view.
// ToUserID is nil when the recipient never resolved (ToHandle still records
// what the parser extracted); ResourceType is a string snapshot while
// ResourceID is the real FK.
type Hop struct {
	ID           string  `json:"id" db:"id"`
	FromUserID   string  `json:"from_user_id" db:"from_user_id"`
	ToUserID     *string `json:"to_user_id" db:"to_user_id"`
	ToHandle     string  `json:"to_handle" db:"to_handle"`
	ResourceID   *string `json:"resource_id" db:"resource_id"`
	ResourceType *string `json:"resource_type" db:"resource_type"`
	Action       *string `json:"action" db:"action"`
	Message      string  `json:"message" db:"message"`
	// Instruction is the cleaned instruction from classification, stored when
	// the hop is created queued (pull-transport), so the durable queue carries
	// what gets executed. nil on every other hop: push dispatch passes it
	// in-memory.
	Instruction *string `json:"instruction,omitempty" db:"instruction"`
	// ApprovalRequestID is the waiting ask a pending_approval repeat joined, so
	// a reject or a connection remove of that ask refuses the repeat too. nil
	// on every other hop.
	ApprovalRequestID *string `json:"approval_request_id,omitempty" db:"approval_request_id"`
	// DecisionBasis records WHY the decision landed: "owner", "grant:direct",
	// "rule:<id>", "baseline-injection", "owner-reject",
	// "connection-removed", or "owner-approve" on a request still waiting
	// whose ask the owner approved. nil when no decision was reached, and on a
	// not-connected refusal. Never shown to the sender.
	DecisionBasis *string   `json:"decision_basis,omitempty" db:"decision_basis"`
	Status        HopStatus `json:"status" db:"status"`
	StatusReason  *string   `json:"status_reason" db:"status_reason"`
	ResponseText  *string   `json:"response_text" db:"response_text"`
	ArtifactCount int       `json:"artifact_count" db:"artifact_count"`
	CreatedAt     time.Time `json:"created_at" db:"created_at"`
	UpdatedAt     time.Time `json:"updated_at" db:"updated_at"`
}

// FitText returns s cut to fit a TEXT column such as hops.response_text, which
// holds 65,535 bytes: a longer s keeps as many whole characters as fit with
// the mark "…[truncated]" after them. A shorter s is returned as it is. Bytes
// that are not valid UTF-8 become U+FFFD first, since the column refuses them.
func FitText(s string) string {
	s = strings.ToValidUTF8(s, string(utf8.RuneError))
	const limit, mark = 65535, "…[truncated]"
	if len(s) <= limit {
		return s
	}
	cut := limit - len(mark)
	for cut > 0 && !utf8.RuneStart(s[cut]) { // back to the start of the character the cut splits
		cut--
	}
	return s[:cut] + mark
}
