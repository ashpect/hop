package apikey

import "time"

// The *actor* (the key's owner) is taken from the authenticated JWT identity in
// the request context — never the request body. The body carries only an
// optional label (create) or the target key id (revoke).

type createKeyRequest struct {
	Label string `json:"label"` // optional, e.g. "my laptop"
}

// createKeyResponse returns the full key EXACTLY ONCE. The owner copies it into
// their MCP client (`Authorization: Bearer <key>`); the server stores only the
// SHA-256 hash and never reveals it again (the list view shows only the prefix).
type createKeyResponse struct {
	ID     string `json:"id"`
	Key    string `json:"key"`
	Prefix string `json:"prefix"`
	Label  string `json:"label,omitempty"`
}

// keyView is the safe list representation — never the key or its hash.
type keyView struct {
	ID         string     `json:"id"`
	Prefix     string     `json:"prefix"`
	Label      string     `json:"label,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	Revoked    bool       `json:"revoked"`
}

type revokeKeyRequest struct {
	ID string `json:"id"`
}
