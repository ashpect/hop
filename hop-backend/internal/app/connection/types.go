package connection

import "time"

// The connection state, always from the caller's side.
const (
	StateNone      = "none"      // no row for the pair
	StateSent      = "sent"      // the caller asked; pending
	StateReceived  = "received"  // they asked the caller; pending
	StateConnected = "connected" // accepted
	StateSelf      = "self"      // the caller's own username; never stored
)

// Person answers POST /getUserByUsername and every POST /connections/*
// action. No id, no email.
type Person struct {
	Username string `json:"username"`
	Name     string `json:"name"`
	State    string `json:"state"`
}

// Row is one entry of GET /connections.
type Row struct {
	Username    string     `json:"username"`
	Name        string     `json:"name"`
	State       string     `json:"state"`
	CreatedAt   time.Time  `json:"created_at"`
	AcceptedAt  *time.Time `json:"accepted_at"`
	LastAskedAt *time.Time `json:"last_asked_at"` // the newest request they sent the caller
}

// usernameRequest is the body of every POST here: the other person.
type usernameRequest struct {
	Username string `json:"username"`
}
