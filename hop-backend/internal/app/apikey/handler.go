package apikey

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// ApiKeyHandler holds dependencies for the API-key HTTP handlers.
type ApiKeyHandler struct {
	service *ApiKeyService
}

func NewApiKeyHandler(service *ApiKeyService) *ApiKeyHandler {
	return &ApiKeyHandler{service: service}
}

// Keys routes /api/v1/keys: POST mints a key (returns it once), GET lists the
// caller's keys (prefix only, never the key). Owner is the token identity.
func (h *ApiKeyHandler) Keys(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		h.create(w, r)
	case http.MethodGet:
		h.list(w, r)
	}
}

func (h *ApiKeyHandler) create(w http.ResponseWriter, r *http.Request) {
	var req createKeyRequest
	// Body is optional (label only) — an empty body (io.EOF) is fine.
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()
	id, ok := identity(w, r)
	if !ok {
		return
	}
	resp, err := h.service.Create(id.UserID, id.DeviceID, req.Label)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	// The full key is in resp (returned to the caller) but deliberately NOT logged.
	slog.Info("api key created", "user", id.Username, "prefix", resp.Prefix)
	writeJSON(w, http.StatusOK, resp)
}

func (h *ApiKeyHandler) list(w http.ResponseWriter, r *http.Request) {
	id, ok := identity(w, r)
	if !ok {
		return
	}
	keys, err := h.service.List(id.UserID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": keys})
}

// Revoke handles POST /api/v1/keys/revoke — kills one of the caller's keys.
func (h *ApiKeyHandler) Revoke(w http.ResponseWriter, r *http.Request) {
	var req revokeKeyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()
	id, ok := identity(w, r)
	if !ok {
		return
	}
	if err := h.service.Revoke(id.UserID, req.ID); err != nil {
		writeServiceError(w, err)
		return
	}
	slog.Info("api key revoked", "user", id.Username, "key_id", req.ID)
	writeJSON(w, http.StatusOK, map[string]any{"status": "revoked"})
}

// identity returns the authenticated caller from the request context (set by the
// auth middleware). Keys are owned by the token identity, never the body.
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

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errBadRequest), errors.Is(err, ErrLabelTooLong):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, repository.ErrNotFound):
		http.Error(w, "key not found", http.StatusNotFound)
	default:
		slog.Error("apikey handler", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}
