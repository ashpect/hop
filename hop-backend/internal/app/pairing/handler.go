package pairing

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/conscience-ai/netlayer/internal/app/apikey"
	"github.com/conscience-ai/netlayer/internal/app/auth"
)

// maxBody caps the tiny claim body.
const maxBody = 4 * 1024

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// Start handles POST /api/v1/pair/start (JWT-gated): mint a pairing code for
// the authenticated user.
func (h *Handler) Start(w http.ResponseWriter, r *http.Request) {
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok || id.UserID == "" {
		http.Error(w, "internal error: unauthenticated request reached a protected handler", http.StatusInternalServerError)
		return
	}
	resp, err := h.service.Start(id.UserID)
	if err != nil {
		slog.Error("pairing start", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	slog.Info("pairing code minted", "user", id.Username, "pairing_id", resp.ID)
	writeJSON(w, http.StatusOK, resp)
}

// Claim handles POST /api/v1/pair/claim (PUBLIC — the code is the credential):
// exchange a pairing code for a fresh API key, shown once.
func (h *Handler) Claim(w http.ResponseWriter, r *http.Request) {
	var req claimRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, maxBody)).Decode(&req); err != nil {
		http.Error(w, "invalid JSON payload", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	resp, err := h.service.Claim(req.Code, req.Label)
	if err != nil {
		switch {
		case errors.Is(err, ErrEmptyCode), errors.Is(err, apikey.ErrLabelTooLong):
			http.Error(w, err.Error(), http.StatusBadRequest)
		case errors.Is(err, ErrCodeInvalid):
			http.Error(w, err.Error(), http.StatusNotFound)
		case errors.Is(err, ErrCodeClaimed):
			http.Error(w, err.Error(), http.StatusConflict)
		case errors.Is(err, ErrCodeExpired):
			http.Error(w, err.Error(), http.StatusGone)
		default:
			slog.Error("pairing claim", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
		return
	}
	slog.Info("pairing code claimed", "prefix", resp.Prefix)
	writeJSON(w, http.StatusOK, resp)
}

// Status handles GET /api/v1/pair/status?id=... (JWT-gated): poll a code the
// caller started.
func (h *Handler) Status(w http.ResponseWriter, r *http.Request) {
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok || id.UserID == "" {
		http.Error(w, "internal error: unauthenticated request reached a protected handler", http.StatusInternalServerError)
		return
	}
	pairingID := strings.TrimSpace(r.URL.Query().Get("id"))
	if pairingID == "" {
		http.Error(w, "id query parameter is required", http.StatusBadRequest)
		return
	}
	resp, err := h.service.Status(id.UserID, pairingID)
	if err != nil {
		if errors.Is(err, ErrCodeInvalid) {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		slog.Error("pairing status", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
