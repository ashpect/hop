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
	// GoogleSub is the linked Google account (the ID token's sub), empty for
	// none. Stored NULL when empty, so the unique key admits every account
	// with none. Never serialized.
	GoogleSub string `json:"-" db:"google_sub"`
	// MaxOpen is how many requests one person may have waiting for this user at
	// once, and how many let through and not finished, 0 (stored NULL) for the
	// server's number.
	MaxOpen   int       `json:"-" db:"max_open"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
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

// APIKey is a long-lived per-user credential for the /mcp connection (a hop
// "personal access token"). The full key is shown once at creation; we store
// only its SHA-256 hash (KeyHash, never serialized) plus a short display
// Prefix. RevokedAt set = dead. The sender's MCP client presents the key as
// `Authorization: Bearer <key>`; see internal/app/mcp/auth.go.
type APIKey struct {
	ID         string     `json:"id" db:"id"`
	UserID     string     `json:"user_id" db:"user_id"`
	KeyHash    string     `json:"-" db:"key_hash"`
	Prefix     string     `json:"prefix" db:"prefix"`
	Label      string     `json:"label" db:"label"`
	DeviceID   string     `json:"-" db:"device_id"` // the device whose credential made it; "" for a web session
	CreatedAt  time.Time  `json:"created_at" db:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at" db:"last_used_at"`
	RevokedAt  *time.Time `json:"revoked_at" db:"revoked_at"`
}

// FitText returns s cut to fit a TEXT column such as requests.result_text, which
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
