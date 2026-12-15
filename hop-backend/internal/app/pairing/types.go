package pairing

// startResponse is returned to the dashboard (JWT-gated). Code is shown to the
// user to paste into their agent; only its hash is stored server-side.
type startResponse struct {
	ID        string `json:"id"`         // opaque handle for status polling
	Code      string `json:"code"`       // e.g. "HOP-7F3K9MQ2XRTW4HNA"
	ExpiresIn int    `json:"expires_in"` // seconds
}

// claimRequest is the public claim body (the code is the credential).
type claimRequest struct {
	Code  string `json:"code"`
	Label string `json:"label,omitempty"`
}

// claimResponse hands the agent a freshly minted key (shown once) + where to
// point its MCP client.
type claimResponse struct {
	Key    string `json:"key"`
	Prefix string `json:"prefix"`
	MCPURL string `json:"mcp_url"`
}

// statusResponse is the dashboard's poll view.
type statusResponse struct {
	Status  string `json:"status"` // pending | claimed | expired
	Claimed bool   `json:"claimed"`
}
