package connection

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/conscience-ai/netlayer/internal/app/auth"
)

// Handler serves the connections endpoints and the user search. The caller
// is always the login token's user, never a field of the body or the query.
type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func caller(w http.ResponseWriter, r *http.Request) (string, bool) {
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok || id.UserID == "" {
		http.Error(w, "internal error: unauthenticated request reached a protected handler", http.StatusInternalServerError)
		return "", false
	}
	return id.UserID, true
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrUserNotFound), errors.Is(err, ErrNoRequest), errors.Is(err, ErrNotConnected):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, ErrYourself):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, ErrTooManyAsks):
		http.Error(w, err.Error(), http.StatusTooManyRequests)
	default:
		slog.Error("connection handler", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

// Lookup handles POST /api/v1/getUserByUsername: the username, the name and
// the connection state. It never returns an email. Its 404 text keeps the
// capital U the web app has always received.
func (h *Handler) Lookup(w http.ResponseWriter, r *http.Request) {
	var req usernameRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	callerID, ok := caller(w, r)
	if !ok {
		return
	}
	p, err := h.service.Lookup(callerID, req.Username)
	if errors.Is(err, ErrUserNotFound) {
		http.Error(w, "User not found", http.StatusNotFound)
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, p)
}

// List handles GET /api/v1/connections: one list, each row with its state.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	callerID, ok := caller(w, r)
	if !ok {
		return
	}
	rows, err := h.service.List(callerID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, map[string]any{"connections": rows})
}

// action decodes {"username": ...} and runs one connection action as the caller.
func (h *Handler) action(name string, do func(callerID, username string) (*Person, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req usernameRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		callerID, ok := caller(w, r)
		if !ok {
			return
		}
		if strings.TrimSpace(req.Username) == "" {
			http.Error(w, "username is required", http.StatusBadRequest)
			return
		}
		p, err := do(callerID, req.Username)
		if err != nil {
			writeError(w, err)
			return
		}
		slog.Info("connection "+name, "user_id", callerID, "other", p.Username, "state", p.State)
		writeJSON(w, p)
	}
}

// Request handles POST /api/v1/connections/request.
func (h *Handler) Request(w http.ResponseWriter, r *http.Request) {
	h.action("request", h.service.Request)(w, r)
}

// Accept handles POST /api/v1/connections/accept.
func (h *Handler) Accept(w http.ResponseWriter, r *http.Request) {
	h.action("accept", h.service.Accept)(w, r)
}

// Decline handles POST /api/v1/connections/decline: decline or cancel.
func (h *Handler) Decline(w http.ResponseWriter, r *http.Request) {
	h.action("decline", h.service.Decline)(w, r)
}

// Remove handles POST /api/v1/connections/remove.
func (h *Handler) Remove(w http.ResponseWriter, r *http.Request) {
	h.action("remove", h.service.Remove)(w, r)
}

// RevokeEverything handles POST /api/v1/connections/revoke-everything with
// {"username"}: "Revoke everything" on a person's page (decision 25). Every
// grant the person holds on the caller's resources ends, and every allow rule
// about them is revoked; deny rules stay.
func (h *Handler) RevokeEverything(w http.ResponseWriter, r *http.Request) {
	var req usernameRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	callerID, ok := caller(w, r)
	if !ok {
		return
	}
	if strings.TrimSpace(req.Username) == "" {
		http.Error(w, "username is required", http.StatusBadRequest)
		return
	}
	grants, rules, err := h.service.RevokeEverything(callerID, req.Username)
	if err != nil {
		writeError(w, err)
		return
	}
	slog.Info("revoke everything", "user_id", callerID, "other", req.Username, "grants", grants, "rules", rules)
	writeJSON(w, map[string]int64{"grants_ended": grants, "rules_revoked": rules})
}
