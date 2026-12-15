package callback

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
)

// maxBodyBytes bounds the callback request body: the 64 KB response cap plus
// generous JSON overhead.
const maxBodyBytes = 128 * 1024

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// respondRequest is the callback body. status: ok | declined | error.
type respondRequest struct {
	Status       string `json:"status"`
	ResponseText string `json:"response_text"`
}

// Respond handles POST /api/v1/hops/{id}/response. Auth is the per-hop
// callback token as `Authorization: Bearer …` — no JWT, no CORS (agents POST
// server-to-server). Registered with a method-qualified ServeMux pattern, so
// the method check is the router's.
func (h *Handler) Respond(w http.ResponseWriter, r *http.Request) {
	hopID := r.PathValue("id")
	if hopID == "" {
		http.Error(w, "missing hop id", http.StatusBadRequest)
		return
	}

	raw := strings.TrimSpace(r.Header.Get("Authorization"))
	token := strings.TrimSpace(strings.TrimPrefix(raw, "Bearer "))
	if raw == "" || token == "" || token == raw {
		http.Error(w, "Authorization header must be 'Bearer <callback token>'", http.StatusUnauthorized)
		return
	}

	var req respondRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes)).Decode(&req); err != nil {
		http.Error(w, "invalid JSON payload", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	final, err := h.service.Complete(hopID, token, strings.TrimSpace(req.Status), req.ResponseText)
	if err != nil {
		switch {
		case errors.Is(err, ErrNotFound):
			http.Error(w, err.Error(), http.StatusNotFound)
		case errors.Is(err, ErrBadToken):
			http.Error(w, err.Error(), http.StatusUnauthorized)
		case errors.Is(err, ErrDone):
			http.Error(w, err.Error(), http.StatusConflict)
		case errors.Is(err, ErrBadStatus):
			http.Error(w, err.Error(), http.StatusBadRequest)
		default:
			slog.Error("callback handler", "hop_id", hopID, "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
		return
	}

	slog.Info("async callback landed", "hop_id", hopID, "status", final)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"hop_id": hopID, "status": string(final)})
}
