package resource

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/conscience-ai/netlayer/internal/app/auth"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// createResourceTypeRequest matches the mock's wire shape (and the FE's
// CreateResourceTypeRequest in frontend/src/types.ts).
type createResourceTypeRequest struct {
	Name  string   `json:"name"`
	Verbs []string `json:"verbs"`
}

// CreateType handles POST /api/v1/resources/types: create a custom type +
// verbs for the authenticated owner. Responds 200 with the created
// types.CatalogEntry (mock parity; the FE re-fetches GET /resources).
func (h *Handler) CreateType(w http.ResponseWriter, r *http.Request) {
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthenticated request reached a protected handler", http.StatusInternalServerError)
		return
	}
	defer r.Body.Close()
	var req createResourceTypeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	entry, err := h.service.CreateType(id.UserID, req.Name, req.Verbs)
	if err != nil {
		if errors.Is(err, ErrBadName) || errors.Is(err, ErrNoVerbs) || errors.Is(err, ErrBadVerb) || errors.Is(err, ErrNameTaken) ||
			errors.Is(err, ErrTooManyVerbs) || errors.Is(err, ErrTooManyTypes) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		slog.Error("resource: create type failed", "user", id.UserID, "err", err)
		http.Error(w, "creating the resource type failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(entry); err != nil {
		slog.Error("resource: encode response", "err", err)
	}
}
