package daemon

import "time"

// The *actor* (the daemon's owner) is taken from the authenticated JWT identity
// in the request context — never from the request body. The body names only the
// endpoint to register; whose daemon it is comes from the token.

type registerRequest struct {
	EndpointURL string `json:"endpoint_url"`
	// Kind selects the wire contract: "daemon" (default — the hop-daemon,
	// POST {url}/hop with schema_version) or "agent" (a bare agent webhook,
	// e.g. OpenClaw — Case A; the server POSTs the generic instruction payload
	// to the URL as registered and policy is enforced server-side only).
	Kind string `json:"kind,omitempty"`
	// Adapter (kind=agent only) selects the trigger flavor: "generic"
	// (default — hop's own payload + X-Hop-Secret), "openclaw" (POST
	// {url}/hooks/agent, Bearer inbound_token, async), or "hermes" (POST
	// {url}/v1/chat/completions, Bearer inbound_token, sync).
	Adapter string `json:"adapter,omitempty"`
	// Mode is sync (reply in the HTTP response) or async (reply via the
	// per-hop callback). Only the generic adapter accepts an override —
	// openclaw is async-only, hermes sync-only.
	Mode string `json:"mode,omitempty"`
	// InboundToken is the AGENT'S own trigger credential (OpenClaw
	// hooks.token / Hermes API_SERVER_KEY). Required for openclaw/hermes;
	// must be absent for generic (which uses the hop-generated secret).
	InboundToken string `json:"inbound_token,omitempty"`
	// Transport: "push" (default — the server POSTs to endpoint_url) or
	// "pull" (kind=daemon only — the daemon long-polls GET /api/v1/daemon/jobs;
	// endpoint_url is ignored, no ports opened, NAT-safe).
	Transport string `json:"transport,omitempty"`
}

// registerResponse returns the freshly generated secret EXACTLY ONCE. The owner
// must copy it into their daemon config (HOP_DAEMON_SECRET); the server keeps
// it, not a hash, to present on dispatch (docs/daemon.md §2) but never reveals it
// again — the GET view omits it.
type registerResponse struct {
	EndpointURL string `json:"endpoint_url"`
	Secret      string `json:"secret"`
	Kind        string `json:"kind"`              // daemon | agent
	Adapter     string `json:"adapter,omitempty"` // generic | openclaw | hermes (kind=agent)
	Mode        string `json:"mode,omitempty"`    // sync | async (kind=agent)
	Transport   string `json:"transport"`         // push | pull
	Status      string `json:"status"`            // registered | rotated
}

// statusResponse is the GET view: the caller's current registration WITHOUT the
// secret. Registered is false (and the rest empty) when no daemon row exists.
type statusResponse struct {
	Registered  bool       `json:"registered"`
	EndpointURL string     `json:"endpoint_url,omitempty"`
	Kind        string     `json:"kind,omitempty"`      // daemon | agent
	Adapter     string     `json:"adapter,omitempty"`   // generic | openclaw | hermes (kind=agent)
	Mode        string     `json:"mode,omitempty"`      // sync | async (kind=agent)
	Transport   string     `json:"transport,omitempty"` // push | pull
	LastSeen    *time.Time `json:"last_seen,omitempty"`
	UpdatedAt   *time.Time `json:"updated_at,omitempty"`
}

// resultRequest is the body of POST /api/v1/daemon/jobs/{id}/result — the
// same three fields as a synchronous daemon reply (docs/daemon.md §3).
type resultRequest struct {
	Status        string `json:"status"` // ok | declined | error
	ResponseText  string `json:"response_text"`
	ArtifactCount int    `json:"artifact_count"`
}
