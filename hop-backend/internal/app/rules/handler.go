package rules

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/conscience-ai/netlayer/internal/app/auth"
)

// Handler serves GET /rules, GET /rules/detail, POST /rules/revoke and the
// rule conversation under /rules/conversation. The owner is always the login
// token's user. With rules off (RULES_ENABLED=false) every endpoint answers
// 503 "rules are off".
type Handler struct {
	service       *Service
	conversations *Conversations
	enabled       bool
}

func NewHandler(service *Service, conversations *Conversations, enabled bool) *Handler {
	return &Handler{service: service, conversations: conversations, enabled: enabled}
}

// owner reads the caller from the token, then answers for rules being off,
// before any query or body is read.
func (h *Handler) owner(w http.ResponseWriter, r *http.Request) (string, bool) {
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok || id.UserID == "" {
		http.Error(w, "internal error: unauthenticated request reached a protected handler", http.StatusInternalServerError)
		return "", false
	}
	if !h.enabled {
		http.Error(w, "rules are off", http.StatusServiceUnavailable)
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
	case errors.Is(err, ErrRuleNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, ErrTurnRunning), errors.Is(err, ErrNotShowing):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.Is(err, ErrDailyLimit):
		http.Error(w, err.Error(), http.StatusTooManyRequests)
	default:
		slog.Error("rules handler", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

// List handles GET /api/v1/rules: the caller's rules, newest first.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	ownerID, ok := h.owner(w, r)
	if !ok {
		return
	}
	list, err := h.service.List(ownerID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, map[string]any{"rules": list})
}

// Detail handles GET /api/v1/rules/detail?id=: one of the caller's rules.
func (h *Handler) Detail(w http.ResponseWriter, r *http.Request) {
	ownerID, ok := h.owner(w, r)
	if !ok {
		return
	}
	raw := strings.TrimSpace(r.URL.Query().Get("id"))
	if raw == "" {
		http.Error(w, "id is required", http.StatusBadRequest)
		return
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "id must be a positive integer", http.StatusBadRequest)
		return
	}
	rule, err := h.service.Get(ownerID, id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, rule)
}

// Revoke handles POST /api/v1/rules/revoke with {"id": 12}: the rule stops
// answering, stays as history, and the grants it made are revoked with it.
// The reply carries Hop's sentence about what it will answer from now on
// (14-screens-and-endpoints.md), with each moment as a token.
func (h *Handler) Revoke(w http.ResponseWriter, r *http.Request) {
	ownerID, ok := h.owner(w, r)
	if !ok {
		return
	}
	var req revokeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	if req.ID <= 0 {
		http.Error(w, "id is required", http.StatusBadRequest)
		return
	}
	sentence, err := h.service.Revoke(ownerID, req.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	slog.Info("rule revoked", "user_id", ownerID, "rule_id", req.ID)
	writeJSON(w, map[string]any{"status": "revoked", "sentence": sentence})
}

// Every conversation endpoint answers {"conversation": ...}: the caller's
// conversation with all its messages, or null.

// Conversation handles GET /api/v1/rules/conversation: the caller's open
// conversation, or null.
func (h *Handler) Conversation(w http.ResponseWriter, r *http.Request) {
	ownerID, ok := h.owner(w, r)
	if !ok {
		return
	}
	view, err := h.conversations.Get(ownerID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, map[string]any{"conversation": view})
}

// Message handles POST /api/v1/rules/conversation/message with {"text":
// "...", "time": "2026-11-24T18:00:00+05:30"}: one turn, answered when Hop
// has answered. Only the time's UTC offset is used; the moment is the
// server's clock. From Edit on a saved rule the body also has "replaces":
// that rule's id.
func (h *Handler) Message(w http.ResponseWriter, r *http.Request) {
	ownerID, ok := h.owner(w, r)
	if !ok {
		return
	}
	var req messageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	text := strings.TrimSpace(req.Text)
	if text == "" {
		http.Error(w, "text is required", http.StatusBadRequest)
		return
	}
	if utf8.RuneCountInString(text) > 1000 {
		http.Error(w, "text must be at most 1000 characters", http.StatusBadRequest)
		return
	}
	at, err := time.Parse(time.RFC3339, req.Time)
	if err != nil {
		http.Error(w, "time must be the app's current time in RFC 3339 with its UTC offset, as 2026-11-24T18:00:00+05:30", http.StatusBadRequest)
		return
	}
	if req.Replaces < 0 {
		http.Error(w, "replaces must be the id of the rule Edit was clicked on", http.StatusBadRequest)
		return
	}
	_, offset := at.Zone()
	view, err := h.conversations.MessageEditing(r.Context(), ownerID, text, offset, req.Replaces)
	h.turned(w, ownerID, view, err)
}

// Accept handles POST /api/v1/rules/conversation/accept with {"card_id":
// "..."}: saves exactly the rules of the card now showing.
func (h *Handler) Accept(w http.ResponseWriter, r *http.Request) { h.decide(w, r, "accept") }

// Edit handles POST /api/v1/rules/conversation/edit with {"card_id": "..."}.
func (h *Handler) Edit(w http.ResponseWriter, r *http.Request) { h.decide(w, r, "edit") }

func (h *Handler) decide(w http.ResponseWriter, r *http.Request, kind string) {
	ownerID, ok := h.owner(w, r)
	if !ok {
		return
	}
	var req cardRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.CardID) == "" {
		http.Error(w, "card_id is required", http.StatusBadRequest)
		return
	}
	view, err := h.conversations.Decide(r.Context(), ownerID, kind, req.CardID)
	h.turned(w, ownerID, view, err)
}

// Close handles POST /api/v1/rules/conversation/close, for "New rule": the
// open conversation ends. It answers null, also when none was open, and 409
// while a turn runs in it.
func (h *Handler) Close(w http.ResponseWriter, r *http.Request) {
	ownerID, ok := h.owner(w, r)
	if !ok {
		return
	}
	if err := h.conversations.Close(ownerID); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, map[string]any{"conversation": nil})
}

// turned answers a finished turn. The log line has no text: it holds the
// owner's words.
func (h *Handler) turned(w http.ResponseWriter, ownerID string, view *ConversationView, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	slog.Info("rule conversation", "user_id", ownerID, "conversation_id", view.ID, "state", view.State)
	writeJSON(w, map[string]any{"conversation": view})
}
