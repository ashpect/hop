package access

import "time"

// The *actor* (requester / approver / owner) is taken from the authenticated
// JWT identity in the request context — never from the request body — so a
// caller can only act as themselves. Fields below name *other* people or the
// target resource, not the actor.

type decideRequest struct {
	RequestID string `json:"request_id"`
	Decision  string `json:"decision"`            // approve | reject
	TTLHours  *int   `json:"ttl_hours,omitempty"` // omitted → 1h default; -1 → forever
}

// decideResponse answers POST /api/v1/requests/decide.
type decideResponse struct {
	RequestID string     `json:"request_id"`
	Status    string     `json:"status"` // approved | rejected
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

type checkAccessResponse struct {
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason"` // owner | grant | no live grant
}

// revokeGrantRequest drives POST /api/v1/grants/revoke. GranteeUsername is
// always required. ResourceType+Permission name a single grant to revoke; when
// BOTH are omitted the call revokes *every* grant the owner issued to that
// grantee. Supplying exactly one of the two is a 400 (ambiguous).
type revokeGrantRequest struct {
	GranteeUsername string `json:"grantee_username"`
	ResourceType    string `json:"resource_type,omitempty"`
	Permission      string `json:"permission,omitempty"`
}

// hopView is one row of the dashboard "My Hops" feed. Direction and
// Counterparty are resolved relative to the authenticated caller (sent → the
// receiver, received → the sender). Message/ResponseText are snippets, not the
// full text. ResponseHasText lets the UI flag a reply even when the snippet is
// empty after truncation/whitespace. RuleID and DeniedBy are set on received,
// denied rows only: a sender never learns that a rule answered. Approved is
// set on both sides of a waiting request whose ask the owner approved: it was
// not sent, and the sender sends it again.
type hopView struct {
	ID              string    `json:"id"`
	Direction       string    `json:"direction"`    // sent | received
	Counterparty    string    `json:"counterparty"` // username, or to_handle for an unresolved recipient
	ResourceType    *string   `json:"resource_type"`
	Action          *string   `json:"action"`
	Status          string    `json:"status"`
	StatusReason    *string   `json:"status_reason"`
	Message         string    `json:"message"`
	ResponseText    *string   `json:"response_text"`
	ResponseHasText bool      `json:"response_has_text"`
	CreatedAt       time.Time `json:"created_at"`
	RuleID          *int64    `json:"rule_id"`   // the rule that refused it
	DeniedBy        *string   `json:"denied_by"` // rule | owner
	Approved        bool      `json:"approved"`
}
