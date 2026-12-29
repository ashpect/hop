// Package resources serves the owner's resources across devices and the
// switches of their actions (02-resources.md, "On and off"), and what a
// connection may see of them (decision 30).
package resources

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/proposals"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/requests"
	"github.com/conscience-ai/netlayer/internal/app/wire"
	"github.com/conscience-ai/netlayer/internal/app/words"
)

// Action is one action of a resource on its page.
type Action struct {
	Name       string     `json:"name"`
	Needs      wire.Needs `json:"needs"`
	Gives      wire.Gives `json:"gives"`
	On         bool       `json:"on"`
	Held       int        `json:"held"`
	NeedsWords string     `json:"needs_words"`
	GivesWords string     `json:"gives_words"`
}

// Item is one resource of the owner's list (3.7).
type Item struct {
	ID             string           `json:"id"`
	Name           string           `json:"name"`
	Kind           string           `json:"kind"`
	About          string           `json:"about"`
	Device         requests.IDName  `json:"device"`
	Actions        []Action         `json:"actions"`
	Shared         int              `json:"shared"`
	LastAccessedAt *string          `json:"last_accessed_at"`
	CreatedAt      string           `json:"created_at"`
	Setup          *proposals.Setup `json:"setup"` // null for a file, a folder, and a custom resource no proposal defines
}

// ItemOf is a resource as the owner sees it.
func ItemOf(x *repository.Resource) Item {
	it := Item{ID: x.ID, Name: x.Name, Kind: x.Kind, About: x.About, Device: requests.IDName{ID: x.DeviceID, Name: x.DeviceName},
		Actions: []Action{}, Shared: x.Shared, LastAccessedAt: requests.StampOf(x.LastAccessedAt), CreatedAt: requests.Stamp(x.CreatedAt)}
	for _, a := range x.Actions {
		it.Actions = append(it.Actions, Action{Name: a.Name, Needs: a.Needs, Gives: a.Gives, On: a.On, Held: a.Held,
			NeedsWords: words.NeedsWords(a.Needs), GivesWords: words.GivesWords(a.Gives)})
	}
	return it
}

// Offered is what a connection sees of one owner's resources (decision 30):
// every live resource with an action on, with only the actions that are on,
// each with what it needs, within which limits, and gives back. Never the
// device, the kind, a path or a size. They come by name: the owner's list is
// by device, and its order would show which ones sit together on one.
func Offered(list []*repository.Resource) []wire.OfferResource {
	out := []wire.OfferResource{}
	for _, x := range list {
		var acts []wire.OfferAction
		for _, a := range x.Actions {
			if a.On {
				acts = append(acts, wire.OfferAction{Action: a.Name, Needs: a.Needs, Gives: a.Gives,
					NeedsWords: words.OfferNeeds(a.Needs, a.Limits), GivesWords: words.GivesWords(a.Gives)})
			}
		}
		if acts != nil {
			out = append(out, wire.OfferResource{Name: x.Name, Actions: acts})
		}
	}
	slices.SortFunc(out, func(a, b wire.OfferResource) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}

// Handler serves GET /api/v1/resources and POST /api/v1/resources/switch.
type Handler struct {
	resources repository.ResourceRepository
	proposals repository.ProposalRepository
}

func NewHandler(resources repository.ResourceRepository, proposals repository.ProposalRepository) *Handler {
	return &Handler{resources: resources, proposals: proposals}
}

// items is the owner's resources as the owner sees them, each custom one
// with its setup: the proposal its device says it runs (contract 5.5).
func (h *Handler) items(owner string, list []*repository.Resource) ([]Item, error) {
	var ids []string
	for _, x := range list {
		if x.Kind == "custom" && x.ProposalID != "" {
			ids = append(ids, x.ProposalID)
		}
	}
	approved, err := h.proposals.Approved(owner, ids)
	if err != nil {
		return nil, err
	}
	var waiting []*repository.Proposal
	if len(approved) > 0 {
		if waiting, err = h.proposals.Waiting(owner); err != nil {
			return nil, err
		}
	}
	out := []Item{}
	for _, x := range list {
		it := ItemOf(x)
		it.Setup = proposals.SetupOf(x, approved[x.ProposalID], waiting)
		out = append(out, it)
	}
	return out, nil
}

// List is every live resource of the owner, across devices. The app filters
// On, Off and All and searches itself.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	me, _ := auth.IdentityFromContext(r.Context())
	list, err := h.resources.List(me.UserID)
	if err != nil {
		requests.Internal(w, "resources handler", err)
		return
	}
	out, err := h.items(me.UserID, list)
	if err != nil {
		requests.Internal(w, "resources handler", err)
		return
	}
	requests.WriteJSON(w, map[string]any{"resources": out})
}

// Switch turns one action on or off. Switching on only makes it requestable
// (decision 37); off denies its requests that have not run.
func (h *Handler) Switch(w http.ResponseWriter, r *http.Request) {
	me, _ := auth.IdentityFromContext(r.Context())
	var b struct {
		ResourceID string `json:"resource_id"`
		Action     string `json:"action"`
		On         bool   `json:"on"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(b.ResourceID) == "" || strings.TrimSpace(b.Action) == "" {
		http.Error(w, "resource_id and action are required", http.StatusBadRequest)
		return
	}
	err := h.resources.Switch(me.UserID, b.ResourceID, b.Action, b.On)
	switch {
	case errors.Is(err, repository.ErrNotFound):
		http.Error(w, "resource not found", http.StatusNotFound)
		return
	case errors.Is(err, repository.ErrNoAction):
		http.Error(w, "action not found", http.StatusNotFound)
		return
	case err != nil:
		requests.Internal(w, "resources handler", err)
		return
	}
	x, err := h.resources.Get(me.UserID, b.ResourceID)
	if err != nil {
		requests.Internal(w, "resources handler", err)
		return
	}
	out, err := h.items(me.UserID, []*repository.Resource{x})
	if err != nil {
		requests.Internal(w, "resources handler", err)
		return
	}
	requests.WriteJSON(w, out[0])
}
