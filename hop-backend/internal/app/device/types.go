package device

import "github.com/conscience-ai/netlayer/internal/app/user"

// startRequest is the CLI's optional hint about itself. hostname is DISPLAY
// ONLY — it is echoed back to the approving browser so the human can tell
// "my laptop" from a stranger's, and it is never trusted for anything.
type startRequest struct {
	Hostname string `json:"hostname,omitempty"`
}

// startResponse is what the waiting CLI gets. user_code is read out to the
// human; device_secret never leaves the CLI (it is what proves, at poll time,
// that this process is the one that started the login).
type startResponse struct {
	UserCode     string `json:"user_code"`     // e.g. "HOP-7F3KQZ"
	DeviceSecret string `json:"device_secret"` // 32 random bytes, urlsafe base64
	VerifyURL    string `json:"verify_url"`    // where the human approves it
	ExpiresIn    int    `json:"expires_in"`    // seconds
	Interval     int    `json:"interval"`      // seconds between polls
}

// decideRequest is the browser's approve/deny body (JWT-gated — the caller's
// token is what binds an account to the code).
type decideRequest struct {
	UserCode string `json:"user_code"`
}

// decideResponse confirms the flip.
type decideResponse struct {
	Status string `json:"status"` // approved | denied
}

// pollRequest is the waiting CLI's body: both halves of the handshake.
type pollRequest struct {
	UserCode     string `json:"user_code"`
	DeviceSecret string `json:"device_secret"`
}

// pendingResponse is the 202 body — "keep polling".
type pendingResponse struct {
	Status string `json:"status"` // always "pending"
}

// sessionResponse is the 200 body: the shape POST /api/v1/login returns, but its
// token only adds one device (auth.GenerateAddDeviceToken).
type sessionResponse = user.Session

// infoResponse is the display view the signed-in approval page fetches before
// showing the approve/deny buttons. It names the machine, never an account or
// an address.
type infoResponse struct {
	Hostname  string `json:"hostname"`
	ExpiresAt string `json:"expires_at"`          // RFC3339, UTC
	Elsewhere bool   `json:"elsewhere,omitempty"` // it was started on another network than the caller's
}
