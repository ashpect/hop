package requests

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// Handler serves the owner's requests, the activity log and the asker's
// download. The owner is always the credential's account.
type Handler struct {
	s         *Service
	proposals repository.ProposalRepository
}

func NewHandler(s *Service, proposals repository.ProposalRepository) *Handler {
	return &Handler{s: s, proposals: proposals}
}

func owner(w http.ResponseWriter, r *http.Request) (string, bool) {
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok || id.UserID == "" {
		http.Error(w, "internal error: unauthenticated request reached a protected handler", http.StatusInternalServerError)
		return "", false
	}
	return id.UserID, true
}

// WriteJSON answers 200 with v as JSON.
func WriteJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(v)
}

// Internal logs a failure on hop's side and answers 500 with no detail.
func Internal(w http.ResponseWriter, where string, err error) {
	slog.Error(where, "err", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}

// Waiting handles GET /api/v1/requests: what waits on the owner (3.4), and
// the agents' requests to add or change a custom resource. Every client of
// the owner and the app poll it.
func (h *Handler) Waiting(w http.ResponseWriter, r *http.Request) {
	me, ok := owner(w, r)
	if !ok {
		return
	}
	list, err := h.s.reqs.Waiting(me)
	if err != nil {
		Internal(w, "requests handler", err)
		return
	}
	conns, err := h.s.conns.List(me)
	if err != nil {
		Internal(w, "requests handler", err)
		return
	}
	props, err := h.proposals.Waiting(me)
	if err != nil {
		Internal(w, "requests handler", err)
		return
	}
	type ask struct {
		Username  string `json:"username"`
		Name      string `json:"name"`
		CreatedAt string `json:"created_at"`
	}
	out := struct {
		Requests    []WaitingItem  `json:"requests"`
		Connections []ask          `json:"connections"`
		Proposals   []ProposalCard `json:"proposals"`
	}{Requests: []WaitingItem{}, Connections: []ask{}, Proposals: []ProposalCard{}}
	var live []*repository.Resource
	if slices.ContainsFunc(props, func(p *repository.Proposal) bool { return p.Kind == "change" }) {
		if live, err = h.s.resources.List(me); err != nil {
			Internal(w, "requests handler", err)
			return
		}
	}
	for _, p := range props {
		shown := *p
		shown.Name = ShownName(p, live)
		out.Proposals = append(out.Proposals, CardOf(&shown))
	}
	for _, q := range list {
		out.Requests = append(out.Requests, WaitingOf(q))
	}
	slices.SortFunc(conns, func(a, b *repository.ConnectionWithUser) int { return b.CreatedAt.Compare(a.CreatedAt) })
	for _, c := range conns {
		if c.Status == "pending" && c.RequestedBy != me {
			p := Person(c.Username, c.Name)
			out.Connections = append(out.Connections, ask{p.Username, p.Name, Stamp(c.CreatedAt)})
		}
	}
	WriteJSON(w, out)
}

// Decide handles POST /api/v1/requests/decide with {"request_id", "answer"}:
// Allow or Deny (3.5). The reply is the request as an activity item.
func (h *Handler) Decide(w http.ResponseWriter, r *http.Request) {
	me, ok := owner(w, r)
	if !ok {
		return
	}
	var req struct {
		RequestID string `json:"request_id"`
		Answer    string `json:"answer"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.RequestID) == "" {
		http.Error(w, "request_id is required", http.StatusBadRequest)
		return
	}
	if req.Answer != "allow" && req.Answer != "deny" {
		http.Error(w, "answer must be allow or deny", http.StatusBadRequest)
		return
	}
	err := h.s.Decide(me, req.RequestID, req.Answer == "allow")
	switch {
	case errors.Is(err, ErrNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	case errors.Is(err, ErrTakenBack), errors.Is(err, ErrAnswered):
		http.Error(w, err.Error(), http.StatusConflict)
		return
	case err != nil:
		Internal(w, "requests handler", err)
		return
	}
	items, err := h.s.reqs.Activity(me, repository.ActivityFilter{Side: "in", ID: req.RequestID, Limit: 1})
	if err != nil || len(items) == 0 {
		Internal(w, "requests handler", errors.Join(err, errors.New("the decided request is not in the log")))
		return
	}
	WriteJSON(w, map[string]any{"request": ItemOf(me, items[0], h.s.budget)})
}

// Activity handles GET /api/v1/activity: the log (3.9).
func (h *Handler) Activity(w http.ResponseWriter, r *http.Request) {
	me, ok := owner(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := repository.ActivityFilter{Side: q.Get("side"), ResourceID: q.Get("resource"), ID: q.Get("id"), Limit: 50}
	if f.Side == "" {
		f.Side = "in"
	}
	if f.Side != "in" && f.Side != "out" && f.Side != "all" {
		http.Error(w, "side must be in, out or all", http.StatusBadRequest)
		return
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			http.Error(w, "limit must be 1 to 200", http.StatusBadRequest)
			return
		}
		f.Limit = n
	}
	for _, p := range []struct {
		name string
		to   **time.Time
	}{{"since", &f.Since}, {"before", &f.Before}} {
		if v := q.Get(p.name); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				http.Error(w, "since and before must be RFC 3339 moments", http.StatusBadRequest)
				return
			}
			*p.to = &t
		}
	}
	f.Basis, f.States = list(q.Get("basis")), list(q.Get("state"))
	if username := q.Get("person"); username != "" {
		u, err := h.s.users.GetUserByUsername(username)
		if errors.Is(err, sql.ErrNoRows) {
			WriteJSON(w, map[string]any{"items": []Item{}})
			return
		}
		if err != nil {
			Internal(w, "activity handler", err)
			return
		}
		f.PersonID = u.ID
	}
	items, err := h.s.reqs.Activity(me, f)
	if err != nil {
		Internal(w, "activity handler", err)
		return
	}
	out := []Item{}
	for _, it := range items {
		out = append(out, ItemOf(me, it, h.s.budget))
	}
	WriteJSON(w, map[string]any{"items": out})
}

func list(s string) []string {
	var out []string
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// Download handles GET /api/v1/results/{token}: the bytes of a read, for
// whoever holds the link the asker's agent was given (3.11).
func (h *Handler) Download(w http.ResponseWriter, r *http.Request) {
	sum := sha256.Sum256([]byte(r.PathValue("token")))
	name, data, err := h.s.reqs.Download(hex.EncodeToString(sum[:]))
	if errors.Is(err, repository.ErrNotFound) {
		http.Error(w, "this link has expired", http.StatusNotFound)
		return
	}
	if err != nil {
		Internal(w, "download handler", err)
		return
	}
	kind := "application/octet-stream"
	if strings.HasSuffix(strings.ToLower(name), ".zip") {
		kind = "application/zip"
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(name, `"`, "")+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	w.Write(data)
}
