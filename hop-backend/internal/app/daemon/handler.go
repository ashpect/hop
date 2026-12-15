package daemon

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/dispatch"
)

// DaemonHandler holds dependencies for the daemon-registration HTTP handlers.
type DaemonHandler struct {
	service *DaemonService
}

func NewDaemonHandler(service *DaemonService) *DaemonHandler {
	return &DaemonHandler{service: service}
}

// Daemon routes /api/v1/daemon: POST registers/re-registers the caller's daemon
// and returns the secret ONCE; GET returns the current registration without the
// secret. The owner is always the token identity — a user has at most one daemon
// (PK on user_id), so there is no collection to address, only "my daemon".
func (h *DaemonHandler) Daemon(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		h.register(w, r)
	case http.MethodGet:
		h.status(w, r)
	}
}

func (h *DaemonHandler) register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()
	id, ok := identity(w, r)
	if !ok {
		return
	}
	resp, err := h.service.Register(id.UserID, req.EndpointURL, req.Kind, req.Adapter, req.Mode, req.InboundToken, req.Transport)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	// The secret is in resp (returned to the caller) but deliberately NOT logged,
	// nor a password or query in the endpoint.
	slog.Info("daemon registered", "user", id.Username, "endpoint", dispatch.Mask(resp.EndpointURL), "kind", resp.Kind, "adapter", resp.Adapter, "mode", resp.Mode, "transport", resp.Transport, "status", resp.Status)
	writeJSON(w, http.StatusOK, resp)
}

/* ---------- pull-transport job routes (secret-authed, no JWT) ---------- */

// AuthenticateRequest resolves the calling daemon from the X-Hop-User +
// X-Hop-Secret headers (the registration secret the daemon received once).
// The poll, the result and the decide routes are all a pull daemon's
// (docs/daemon.md §3.5), so a push registration gets 400 on each. On failure
// it writes the answer itself (401 for bad credentials, a logged 500 for a
// lookup that failed) and returns ok=false.
func (h *DaemonHandler) AuthenticateRequest(w http.ResponseWriter, r *http.Request) (*db.Daemon, bool) {
	d, err := h.service.Authenticate(r.Header.Get("X-Hop-User"), r.Header.Get("X-Hop-Secret"))
	if err == nil && d.Transport != "pull" {
		err = ErrNotPull
	}
	if err != nil {
		writeServiceError(w, err)
		return nil, false
	}
	return d, true
}

// AsOwner runs next as the authenticated daemon's owner: the daemon's secret
// stands in for the web token, and the owner goes into the request context
// the way the token's user does. It wraps the owner's answer on the
// notification, which the dashboard's access service decides.
func (h *DaemonHandler) AsOwner(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		d, ok := h.AuthenticateRequest(w, r)
		if !ok {
			return
		}
		owner, err := h.service.Owner(d)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		next(w, r.WithContext(auth.ContextWithIdentity(r.Context(), &auth.Identity{UserID: owner.ID, Username: owner.Username})))
	}
}

// Jobs handles GET /api/v1/daemon/jobs?wait=50 — the pull daemon's parked
// long-poll. 200 = one claimed job (the push-dispatch payload shape), or with
// asks=1 one waiting ask as {"ask": {...}}; 204 = nothing arrived within the
// window (re-poll); 401 = bad credentials.
func (h *DaemonHandler) Jobs(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodHead { // the mux runs a GET route for HEAD too, and a poll takes work
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	d, ok := h.AuthenticateRequest(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	wait := maxJobWait
	if raw := q.Get("wait"); raw != "" {
		if secs, err := strconv.Atoi(raw); err == nil {
			wait = time.Duration(secs) * time.Second
		}
	}
	job, ask, err := h.service.NextJob(r.Context(), d, wait, q.Get("asks") == "1")
	switch {
	case err != nil:
		writeServiceError(w, err)
	case job != nil:
		slog.Info("pull job claimed", "hop_id", job.HopID, "receiver", d.UserID)
		writeJSON(w, http.StatusOK, job)
	case ask != nil:
		slog.Info("ask handed out", "request_id", ask.RequestID, "receiver", d.UserID)
		writeJSON(w, http.StatusOK, map[string]any{"ask": ask})
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// Result handles POST /api/v1/daemon/jobs/{id}/result — the daemon posting
// its answer for a claimed job. Replays hit the terminal-state dedup (409).
func (h *DaemonHandler) Result(w http.ResponseWriter, r *http.Request) {
	d, ok := h.AuthenticateRequest(w, r)
	if !ok {
		return
	}
	hopID := r.PathValue("id")
	var req resultRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()
	if err := h.service.CompleteJob(d, hopID, req.Status, req.ResponseText, req.ArtifactCount); err != nil {
		writeServiceError(w, err)
		return
	}
	slog.Info("pull job result recorded", "hop_id", hopID, "receiver", d.UserID, "status", req.Status)
	writeJSON(w, http.StatusOK, map[string]string{"status": "recorded"})
}

func (h *DaemonHandler) status(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	resp, err := h.service.Status(id.UserID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// identity returns the authenticated caller from the request context (set by the
// auth middleware). Daemon registration keys off the user's own ID, taken from
// the token — never the body. Absence means the route was wired without the auth
// middleware: a 500 (server misconfiguration), not a 401.
func identity(w http.ResponseWriter, r *http.Request) (*auth.Identity, bool) {
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok || id.UserID == "" {
		http.Error(w, "internal error: unauthenticated request reached a protected handler", http.StatusInternalServerError)
		return nil, false
	}
	return id, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// writeServiceError maps the user-facing validation errors to 400; anything
// else is an unexpected (DB / entropy) failure → 500.
func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errBadEndpoint), errors.Is(err, errPrivateEndpoint), errors.Is(err, errBadKind),
		errors.Is(err, errBadAdapter), errors.Is(err, errBadMode),
		errors.Is(err, errTokenRequired), errors.Is(err, errTokenNotUsed),
		errors.Is(err, errEndpointTooLong), errors.Is(err, errTokenTooLong),
		errors.Is(err, errBadTransport), errors.Is(err, errPullAgentOnly),
		errors.Is(err, ErrNotPull), errors.Is(err, ErrBadJobStatus):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, ErrBadDaemonAuth):
		http.Error(w, err.Error(), http.StatusUnauthorized)
	case errors.Is(err, ErrNoSuchJob):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, ErrJobDone):
		http.Error(w, err.Error(), http.StatusConflict)
	default:
		slog.Error("daemon handler", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}
