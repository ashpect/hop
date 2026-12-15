package access

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/conscience-ai/netlayer/internal/app/auth"
)

// AccessHandler holds dependencies for the access-flow HTTP handlers.
type AccessHandler struct {
	service *AccessService
}

func NewAccessHandler(service *AccessService) *AccessHandler {
	return &AccessHandler{service: service}
}

// actor returns the authenticated caller's username from the request context
// (set by the auth middleware). Every protected handler derives the acting
// identity from here, never from the request body/query — that is what makes
// "I can only act as myself" true. Absence means the route was wired without
// the auth middleware: a 500 (server misconfiguration), not a 401.
func actor(w http.ResponseWriter, r *http.Request) (string, bool) {
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok || id.Username == "" {
		http.Error(w, "internal error: unauthenticated request reached a protected handler", http.StatusInternalServerError)
		return "", false
	}
	return id.Username, true
}

// Requests handles GET /api/v1/requests: the pending queue for the
// authenticated owner (the dashboard view).
func (h *AccessHandler) Requests(w http.ResponseWriter, r *http.Request) {
	username, ok := actor(w, r)
	if !ok {
		return
	}
	list, err := h.service.ListPendingForOwner(username)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if list == nil {
		writeJSON(w, http.StatusOK, map[string]any{"pending": []any{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pending": list})
}

// Decide handles POST /api/v1/requests/decide — the yes/no buttons.
func (h *AccessHandler) Decide(w http.ResponseWriter, r *http.Request) {
	var req decideRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()
	approver, ok := actor(w, r)
	if !ok {
		return
	}
	if req.RequestID == "" || req.Decision == "" {
		http.Error(w, "request_id and decision are required", http.StatusBadRequest)
		return
	}

	resp, err := h.service.Decide(req.RequestID, approver, req.Decision, req.TTLHours)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	slog.Info("access decision", "request_id", resp.RequestID, "status", resp.Status, "by", approver)
	writeJSON(w, http.StatusOK, resp)
}

// DecideOnDevice handles POST /api/v1/daemon/requests/{id}/decide: the
// owner's answer on the notification. The daemon's secret stands in for the
// token (daemon.DaemonHandler.AsOwner puts its owner in the context). It
// decides exactly as the dashboard does, and nothing runs: after an approve
// the sender sends again. Every known error stays a 400 with its text.
func (h *AccessHandler) DecideOnDevice(w http.ResponseWriter, r *http.Request) {
	owner, ok := actor(w, r)
	if !ok {
		return
	}
	var body struct {
		Decision string `json:"decision"`
		TTLHours *int   `json:"ttl_hours"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad request body", http.StatusBadRequest)
		return
	}
	if _, err := h.service.Decide(r.PathValue("id"), owner, body.Decision, body.TTLHours); err != nil {
		if serviceErrorStatus(err) != 0 {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// Check handles GET /api/v1/access/check — the deterministic question for
// the authenticated requester. receiver/resource_type/permission are query
// params; the requester is the token identity.
func (h *AccessHandler) Check(w http.ResponseWriter, r *http.Request) {
	requester, ok := actor(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	receiver := strings.TrimSpace(q.Get("receiver"))
	resourceType := strings.TrimSpace(q.Get("resource_type"))
	permission := strings.TrimSpace(q.Get("permission"))
	if receiver == "" || resourceType == "" || permission == "" {
		http.Error(w, "receiver, resource_type and permission query parameters are required", http.StatusBadRequest)
		return
	}

	resp, err := h.service.CheckAccess(requester, receiver, resourceType, permission)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// Grants handles GET /api/v1/grants — the slider state on the
// authenticated owner's dashboard.
func (h *AccessHandler) Grants(w http.ResponseWriter, r *http.Request) {
	username, ok := actor(w, r)
	if !ok {
		return
	}
	list, err := h.service.ListGrantsForOwner(username)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if list == nil {
		writeJSON(w, http.StatusOK, map[string]any{"grants": []any{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"grants": list})
}

// Resources handles GET /api/v1/resources — the authenticated user's
// catalog (builtins + their custom types, with verbs) for the dashboard's
// "My Resources" view.
func (h *AccessHandler) Resources(w http.ResponseWriter, r *http.Request) {
	username, ok := actor(w, r)
	if !ok {
		return
	}
	catalog, err := h.service.GetCatalog(username)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if catalog == nil {
		writeJSON(w, http.StatusOK, map[string]any{"resources": []any{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"resources": catalog})
}

// Hops handles GET /api/v1/hops — the authenticated user's hop feed (sent +
// received, with status) for the dashboard's "My Hops" view. Actor from the
// token; nobody else's feed is reachable.
func (h *AccessHandler) Hops(w http.ResponseWriter, r *http.Request) {
	username, ok := actor(w, r)
	if !ok {
		return
	}
	list, err := h.service.ListHopsForUser(username)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if list == nil {
		writeJSON(w, http.StatusOK, map[string]any{"hops": []any{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"hops": list})
}

// RevokeGrant handles POST /api/v1/grants/revoke — the dashboard revoke
// button. Owner from the token. The body names the grantee plus, optionally,
// one resource + verb: with both → revoke that single grant; with both omitted
// → revoke every grant the owner issued to that grantee. Exactly one of the two
// is ambiguous and rejected (400).
func (h *AccessHandler) RevokeGrant(w http.ResponseWriter, r *http.Request) {
	var req revokeGrantRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()
	owner, ok := actor(w, r)
	if !ok {
		return
	}
	if req.GranteeUsername == "" {
		http.Error(w, "grantee_username is required", http.StatusBadRequest)
		return
	}
	if (req.ResourceType == "") != (req.Permission == "") {
		http.Error(w, "resource_type and permission must be given together, or both omitted to revoke all", http.StatusBadRequest)
		return
	}

	// Both omitted → revoke every grant the owner issued to this grantee.
	if req.ResourceType == "" {
		if err := h.service.RevokeAllForGrantee(owner, req.GranteeUsername); err != nil {
			writeServiceError(w, err)
			return
		}
		slog.Info("grants revoked (all)", "owner", owner, "grantee", req.GranteeUsername)
		writeJSON(w, http.StatusOK, map[string]any{"status": "revoked"})
		return
	}

	if err := h.service.RevokeGrant(owner, req.GranteeUsername, req.ResourceType, req.Permission); err != nil {
		writeServiceError(w, err)
		return
	}
	slog.Info("grant revoked", "owner", owner, "grantee", req.GranteeUsername,
		"resource_type", req.ResourceType, "permission", req.Permission)
	writeJSON(w, http.StatusOK, map[string]any{"status": "revoked"})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// serviceErrorStatus maps the service's sentinel error strings onto HTTP
// statuses; 0 means an unexpected error (a real DB error).
func serviceErrorStatus(err error) int {
	switch err.Error() {
	case "requester not found", "receiver not found", "approver not found",
		"user not found", "request not found", "grantee not found",
		"unknown resource type", "receiver has no such resource",
		"unknown permission for this resource type":
		return http.StatusNotFound
	case "request already decided",
		"decision must be approve or reject",
		"ttl_hours must be positive or -1 for forever", ttlTooLong:
		return http.StatusBadRequest
	case "only the resource owner can decide this request":
		return http.StatusForbidden
	}
	return 0
}

// writeServiceError answers a sentinel error with its status and text, and
// anything unexpected with a logged 500 that never carries its text.
func writeServiceError(w http.ResponseWriter, err error) {
	if status := serviceErrorStatus(err); status != 0 {
		http.Error(w, err.Error(), status)
		return
	}
	slog.Error("access handler", "err", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}
