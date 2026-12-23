// Package grants serves the owner's live grants and Revoke (decisions 25 and
// 36): "Live grants" on Home, a person's page, "Shared with" on a resource, and
// what the owner holds of others, which has no Revoke.
package grants

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/requests"
	"github.com/conscience-ai/netlayer/internal/app/words"
)

// Rule names the rule that made a grant.
type Rule struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Item is one live grant (3.6). A holder never learns whether a rule or the
// owner answered, so side=held has no made_by, rule or line, and no
// resource id.
type Item struct {
	ID        int64           `json:"id"`
	Person    any             `json:"person"`
	Resource  requests.Ref    `json:"resource"`
	Action    string          `json:"action"`
	ActPhrase string          `json:"act_phrase"`
	Period    string          `json:"period"`
	CreatedAt string          `json:"created_at"`
	EndsAt    *string         `json:"ends_at"`
	MadeBy    string          `json:"made_by,omitempty"`
	Rule      *Rule           `json:"rule,omitempty"`
	Line      *words.Sentence `json:"line,omitempty"`
}

// Handler serves GET /api/v1/grants and POST /api/v1/grants/revoke.
type Handler struct {
	grants repository.GrantRepository
	users  repository.UserRepository
}

func NewHandler(grants repository.GrantRepository, users repository.UserRepository) *Handler {
	return &Handler{grants: grants, users: users}
}

// List handles GET /api/v1/grants?side=given|held&person=&resource=, the
// soonest to end first and those with no end last.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	me, _ := auth.IdentityFromContext(r.Context())
	q := r.URL.Query()
	f := repository.GrantFilter{ResourceID: q.Get("resource")}
	switch q.Get("side") {
	case "", "given":
	case "held":
		f.Held = true
	default:
		http.Error(w, "side must be given or held", http.StatusBadRequest)
		return
	}
	if username := q.Get("person"); username != "" {
		u, err := h.users.GetUserByUsername(username)
		if errors.Is(err, sql.ErrNoRows) {
			requests.WriteJSON(w, map[string]any{"grants": []Item{}})
			return
		}
		if err != nil {
			requests.Internal(w, "grants handler", err)
			return
		}
		f.PersonID = u.ID
	}
	list, err := h.grants.List(me.UserID, f)
	if err != nil {
		requests.Internal(w, "grants handler", err)
		return
	}
	out := []Item{}
	for _, g := range list {
		it := Item{ID: g.ID, Action: g.Action, ActPhrase: words.ActPhrase(g.Action), Period: g.Period,
			CreatedAt: requests.Stamp(g.CreatedAt), EndsAt: requests.StampOf(g.EndsAt)}
		if f.Held {
			it.Person, it.Resource = requests.Person(g.Owner.Username, g.Owner.Name), requests.Ref{Name: g.ResourceName}
		} else {
			holder := requests.Person(g.Holder.Username, g.Holder.Name)
			id := g.ResourceID
			line := words.Open(holder, g.Action, g.ResourceName)
			it.Person, it.Resource, it.MadeBy, it.Line = holder, requests.Ref{ID: &id, Name: g.ResourceName}, g.MadeBy, &line
			if g.RuleID != nil {
				it.Rule = &Rule{ID: *g.RuleID, Name: words.RuleName(g.Holder.Username, g.ResourceName, g.RuleAction, g.RuleAccess, *g.RuleID)}
			}
		}
		out = append(out, it)
	}
	requests.WriteJSON(w, map[string]any{"grants": out})
}

// Revoke handles POST /api/v1/grants/revoke with {"id"}: only the owner of
// the grant's resource. A grant already ended answers the same.
func (h *Handler) Revoke(w http.ResponseWriter, r *http.Request) {
	me, _ := auth.IdentityFromContext(r.Context())
	var b struct {
		ID int64 `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	if b.ID == 0 {
		http.Error(w, "id is required", http.StatusBadRequest)
		return
	}
	err := h.grants.Revoke(me.UserID, b.ID)
	if errors.Is(err, repository.ErrNotFound) {
		http.Error(w, "grant not found", http.StatusNotFound)
		return
	}
	if err != nil {
		requests.Internal(w, "grants handler", err)
		return
	}
	requests.WriteJSON(w, map[string]string{"status": "revoked"})
}
