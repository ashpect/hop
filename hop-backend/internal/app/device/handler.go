package device

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/conscience-ai/netlayer/internal/app/auth"
)

// maxBody caps the tiny JSON bodies this package accepts.
const maxBody = 4 * 1024

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// Start handles POST /api/v1/device/start (PUBLIC — the caller has no
// credential yet; that is the entire point of the flow).
func (h *Handler) Start(w http.ResponseWriter, r *http.Request) {
	var req startRequest
	// An empty body is fine — hostname is an optional display hint.
	if body, _ := io.ReadAll(io.LimitReader(r.Body, maxBody)); len(strings.TrimSpace(string(body))) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, "invalid JSON payload", http.StatusBadRequest)
			return
		}
	}
	defer r.Body.Close()

	resp, err := h.service.Start(req.Hostname, auth.ClientAddr(r), requestOrigin(r))
	if err != nil {
		slog.Error("device start", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	// The code itself stays out of the log — it is a live credential for the
	// next ten minutes.
	slog.Info("device login started", "hostname", req.Hostname, "expires_in", resp.ExpiresIn)
	writeJSON(w, http.StatusOK, resp)
}

// Approve handles POST /api/v1/device/approve (JWT-gated): bind the caller's
// account to a pending code. A web session only: the poll then adds a device,
// and a device's credential, which a program holds, must not add another.
func (h *Handler) Approve(w http.ResponseWriter, r *http.Request) {
	h.decide(w, r, "approved")
}

// Deny handles POST /api/v1/device/deny (JWT-gated): kill a pending code. The
// waiting CLI learns it was refused instead of timing out in confusion.
func (h *Handler) Deny(w http.ResponseWriter, r *http.Request) {
	h.decide(w, r, "denied")
}

func (h *Handler) decide(w http.ResponseWriter, r *http.Request, status string) {
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok || id.UserID == "" {
		http.Error(w, "internal error: unauthenticated request reached a protected handler", http.StatusInternalServerError)
		return
	}
	if id.DeviceID != "" && status == "approved" {
		http.Error(w, "sign in with a web session to approve a device", http.StatusForbidden)
		return
	}
	var req decideRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, maxBody)).Decode(&req); err != nil {
		http.Error(w, "invalid JSON payload", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	resp, err := h.service.Decide(id.UserID, req.UserCode, status)
	if err != nil {
		switch {
		case errors.Is(err, ErrEmptyCode):
			http.Error(w, err.Error(), http.StatusBadRequest)
		case errors.Is(err, ErrCodeInvalid):
			http.Error(w, err.Error(), http.StatusNotFound)
		case errors.Is(err, ErrNotPending):
			http.Error(w, err.Error(), http.StatusConflict)
		case errors.Is(err, ErrTooManyCodes):
			http.Error(w, err.Error(), http.StatusTooManyRequests)
		default:
			slog.Error("device decide", "err", err, "status", status)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
		return
	}
	slog.Info("device code decided", "user", id.Username, "status", status)
	writeJSON(w, http.StatusOK, resp)
}

// Poll handles POST /api/v1/device/poll (PUBLIC — the code+secret pair IS the
// credential). 202 while pending, 200 with a token that adds one device once
// approved.
func (h *Handler) Poll(w http.ResponseWriter, r *http.Request) {
	var req pollRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, maxBody)).Decode(&req); err != nil {
		http.Error(w, "invalid JSON payload", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	sess, err := h.service.Poll(req.UserCode, req.DeviceSecret)
	if err != nil {
		switch {
		case errors.Is(err, ErrPending):
			// Not an error to the caller — it is the "keep waiting" answer.
			writeJSON(w, http.StatusAccepted, pendingResponse{Status: "pending"})
		case errors.Is(err, ErrEmptyCode), errors.Is(err, ErrEmptySecret):
			http.Error(w, err.Error(), http.StatusBadRequest)
		case errors.Is(err, ErrCodeInvalid):
			http.Error(w, err.Error(), http.StatusNotFound)
		case errors.Is(err, ErrCodeDenied):
			http.Error(w, err.Error(), http.StatusForbidden)
		case errors.Is(err, ErrCodeExpired), errors.Is(err, ErrCodeClaimed):
			// A claimed code answers 410 too: to the poller, "spent" and
			// "expired" are the same fact — this login is over, start again.
			http.Error(w, err.Error(), http.StatusGone)
		default:
			slog.Error("device poll", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
		return
	}
	slog.Info("device login claimed", "user", sess.Username)
	var out sessionResponse = *sess
	writeJSON(w, http.StatusOK, out)
}

// Info handles GET /api/v1/device/info?code=... (JWT-gated): the display-only
// view the approval page shows before anyone clicks anything.
func (h *Handler) Info(w http.ResponseWriter, r *http.Request) {
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok || id.UserID == "" {
		http.Error(w, "internal error: unauthenticated request reached a protected handler", http.StatusInternalServerError)
		return
	}
	resp, err := h.service.Info(id.UserID, r.URL.Query().Get("code"), auth.ClientAddr(r))
	if err != nil {
		switch {
		case errors.Is(err, ErrEmptyCode):
			http.Error(w, "code query parameter is required", http.StatusBadRequest)
		case errors.Is(err, ErrCodeInvalid):
			http.Error(w, err.Error(), http.StatusNotFound)
		case errors.Is(err, ErrCodeExpired):
			http.Error(w, err.Error(), http.StatusGone)
		case errors.Is(err, ErrTooManyCodes):
			http.Error(w, err.Error(), http.StatusTooManyRequests)
		default:
			slog.Error("device info", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// requestOrigin reconstructs this request's own scheme://host, the fallback
// for verify_url when PUBLIC_BASE_URL is unset. Behind Caddy the TLS handshake
// terminates upstream, so the forwarded header is what tells us the scheme.
func requestOrigin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if fwd := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); fwd != "" {
		scheme = strings.ToLower(strings.Split(fwd, ",")[0])
	}
	if r.Host == "" {
		return ""
	}
	return scheme + "://" + r.Host
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
