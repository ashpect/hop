package proposals

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/requests"
	"github.com/conscience-ai/netlayer/internal/app/wire"
	"github.com/conscience-ai/netlayer/internal/app/words"
)

// The JSON of the owner's API for proposals (contract 5.5).

// ParamWords is one param of an action in words.
type ParamWords struct {
	Name  string `json:"name"`
	Words string `json:"words"`
}

// ActionOut is one action of a proposal, with hop's words for it.
type ActionOut struct {
	wire.ProposalAction
	ParamWords   []ParamWords `json:"param_words"`
	NeedsWords   string       `json:"needs_words"`
	GivesWords   string       `json:"gives_words"`
	ToolWords    string       `json:"tool_words"`
	ChangesWords string       `json:"changes_words"`     // "" when it changes nothing
	Changed      []string     `json:"changed,omitempty"` // in a change that waits: how it differs from the one that runs
	Anew         bool         `json:"anew,omitempty"`    // in a change that waits: it keeps its name and starts anew
}

// Out is one proposal as the owner reads it.
type Out struct {
	requests.ProposalCard
	State      string              `json:"state"`
	DecidedAt  *string             `json:"decided_at"`
	Resource   *requests.IDName    `json:"resource"`
	Server     wire.ProposalServer `json:"server"`
	Actions    []ActionOut         `json:"actions"`
	Notes      []string            `json:"notes"`
	TriedWords string              `json:"tried_words"`
}

// Setup is the proposal a custom resource runs, on the resource's page.
type Setup struct {
	ProposalID  string              `json:"proposal_id"`
	Agent       string              `json:"agent"`
	Server      wire.ProposalServer `json:"server"`
	ServerWords string              `json:"server_words"`
	Actions     []ActionOut         `json:"actions"`
	ApprovedAt  string              `json:"approved_at"`
	Waiting     *string             `json:"waiting"`
}

// body is what the proposals table keeps of a draft, and the owner's picks
// once it is approved with some: ResourceRepository.Sync reads them.
type body struct {
	Server  wire.ProposalServer   `json:"server"`
	Actions []wire.ProposalAction `json:"actions"`
	On      []string              `json:"on,omitempty"`
}

func bodyOf(p *repository.Proposal) body {
	var b body
	_ = json.Unmarshal(p.Body, &b) // written by Propose from a checked draft
	return b
}

// ActionsOut is each action with its words.
func ActionsOut(server wire.ProposalServer, actions []wire.ProposalAction) []ActionOut {
	sw := words.ServerWords(server)
	out := []ActionOut{}
	for _, a := range actions {
		o := ActionOut{ProposalAction: a, ParamWords: []ParamWords{}, NeedsWords: words.NeedsWithLimits(a.Needs, a.Limits),
			GivesWords: words.GivesWords(a.Gives)}
		for _, p := range a.Needs.Params {
			o.ParamWords = append(o.ParamWords, ParamWords{p.Name, words.ParamWords(p, a.Limits[p.Name])})
		}
		o.ToolWords = words.ToolWords(sw, a.Tool, a.Needs)
		if a.Changes {
			o.ChangesWords = words.ChangesWords(sw)
		}
		out = append(out, o)
	}
	return out
}

// Defines reports whether p is the definition x runs: approved, and of x's
// device and key. The device names it; this is the server's own check.
func Defines(p *repository.Proposal, x *repository.Resource) bool {
	return p != nil && p.State == "approved" && p.DeviceID == x.DeviceID && p.Key == x.Key
}

// OutOf is a proposal as the owner reads it. live is the owner's resources;
// runs, for a change, is the proposal the live resource runs, or nil. The
// notes are said while it waits: of a change of a live resource, and of an add
// whose name is taken.
func OutOf(p *repository.Proposal, live []*repository.Resource, runs *repository.Proposal) Out {
	b := bodyOf(p)
	shown := *p
	shown.Name = requests.ShownName(p)
	out := Out{ProposalCard: requests.CardOf(&shown), State: p.State, DecidedAt: requests.StampOf(p.DecidedAt),
		Server: words.ShownServer(b.Server), Actions: ActionsOut(b.Server, b.Actions), Notes: []string{},
		TriedWords: words.TriedWords(p.DeviceName)}
	x := requests.LiveOf(p, live)
	name := repository.FreeName(p.Name, p.DeviceName, slices.DeleteFunc(slices.Clone(live), func(y *repository.Resource) bool { return y == x }))
	if x == nil && p.State == "waiting" && name != p.Name {
		out.Notes = append(out.Notes, words.NameTaken(p.Name, name))
	}
	if p.Kind != "change" || x == nil {
		return out
	}
	out.Resource = &requests.IDName{ID: x.ID, Name: x.Name}
	if p.State != "waiting" {
		return out
	}
	ran, before, known := x.Name, body{}, []byte(nil)
	if runs != nil {
		ran, before, known = runs.Name, bodyOf(runs), runs.Body
	}
	first := words.KeepsWorking(x.Name)
	if x.NextProposal != "" {
		first = words.OneBeforeNotTaken(x.DeviceName)
	}
	out.Notes = append(out.Notes, first)
	if p.Name != ran {
		out.Notes = append(out.Notes, words.Renamed(name))
	}
	// What Sync will do once the device registers it, by the same comparison.
	other := repository.OtherCalls(known, p.Body)
	var stays, gone, more []string
	for _, act := range x.Actions {
		i := slices.IndexFunc(b.Actions, func(a wire.ProposalAction) bool { return a.Name == act.Name })
		j := slices.IndexFunc(before.Actions, func(a wire.ProposalAction) bool { return a.Name == act.Name })
		if i >= 0 && j >= 0 {
			out.Actions[i].Changed = words.WhatChanged(before.Server, b.Server, before.Actions[j], b.Actions[i])
		}
		switch {
		case i < 0:
			gone = append(gone, act.Name)
		case slices.Contains(other, act.Name):
			out.Actions[i].Anew = true
			more = append(more, words.CallsOther(act.Name))
		default:
			stays = append(stays, act.Name)
			if !before.Actions[j].Changes && b.Actions[i].Changes {
				more = append(more, words.KeptNowChanges(act.Name, out.ServerWords))
			}
		}
	}
	if stays != nil {
		out.Notes = append(out.Notes, words.Stays(stays))
	}
	out.Notes = append(out.Notes, more...)
	if gone != nil {
		out.Notes = append(out.Notes, words.TakesAway(gone))
	}
	return out
}

// SetupOf is a custom resource's setup: p, the proposal it names, when p
// defines it, with the id of a proposal waiting for its device and key; else nil.
func SetupOf(x *repository.Resource, p *repository.Proposal, waiting []*repository.Proposal) *Setup {
	if x.Kind != "custom" || !Defines(p, x) {
		return nil
	}
	b := bodyOf(p)
	s := &Setup{ProposalID: p.ID, Agent: p.Agent, Server: words.ShownServer(b.Server), ServerWords: words.ServerWords(b.Server),
		Actions: ActionsOut(b.Server, b.Actions)}
	if p.DecidedAt != nil {
		s.ApprovedAt = requests.Stamp(*p.DecidedAt)
	}
	for _, q := range waiting {
		if q.DeviceID == x.DeviceID && q.Key == x.Key {
			s.Waiting = &q.ID
			break
		}
	}
	return s
}

// Handler serves the device's proposals and the owner's answers.
type Handler struct {
	proposals repository.ProposalRepository
	resources repository.ResourceRepository
}

func NewHandler(proposals repository.ProposalRepository, resources repository.ResourceRepository) *Handler {
	return &Handler{proposals: proposals, resources: resources}
}

func caller(r *http.Request) *auth.Identity {
	id, _ := auth.IdentityFromContext(r.Context())
	return id
}

// Propose handles POST /api/v1/client/proposals: a draft of this device's
// agent (5.4). A waiting one of the same key is replaced.
func (h *Handler) Propose(w http.ResponseWriter, r *http.Request) {
	id := caller(r)
	var in wire.ProposalIn
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	if problem := Check(&in); problem != "" {
		http.Error(w, problem, http.StatusBadRequest)
		return
	}
	list, err := h.resources.List(id.UserID)
	if err != nil {
		requests.Internal(w, "proposals handler", err)
		return
	}
	i := slices.IndexFunc(list, func(x *repository.Resource) bool { return x.DeviceID == id.DeviceID && x.Key == in.Key })
	live := i >= 0 && list[i].Kind == "custom"
	if in.Kind == "change" && i < 0 { // approved, and not yet registered by the device: it is live there
		if live, err = h.proposals.HasApproved(id.DeviceID, in.Key); err != nil {
			requests.Internal(w, "proposals handler", err)
			return
		}
	}
	switch {
	case in.Kind == "change" && !live:
		http.Error(w, "there is no custom resource with this key on this device to change", http.StatusBadRequest)
		return
	case in.Kind == "add" && i >= 0:
		http.Error(w, "this device already has a resource with this key", http.StatusBadRequest)
		return
	}
	b, err := json.Marshal(body{Server: in.Server, Actions: in.Actions})
	if err != nil {
		requests.Internal(w, "proposals handler", err)
		return
	}
	n, err := h.proposals.Add(&repository.Proposal{ID: in.ID, OwnerID: id.UserID, DeviceID: id.DeviceID, Agent: in.Agent,
		Kind: in.Kind, Key: in.Key, Name: in.Name, Body: b})
	switch {
	case errors.Is(err, repository.ErrNotFound): // removed while this was on its way
		http.Error(w, "unknown or removed device", http.StatusUnauthorized)
		return
	case errors.Is(err, repository.ErrTooMany):
		http.Error(w, "this device has 5 proposals waiting already. Answer them first.", http.StatusConflict)
		return
	case errors.Is(err, repository.ErrDuplicate):
		http.Error(w, "a proposal with this id exists", http.StatusConflict)
		return
	case err != nil:
		requests.Internal(w, "proposals handler", err)
		return
	}
	requests.WriteJSON(w, map[string]any{"proposal": map[string]any{"id": in.ID, "state": "waiting", "replaced": n}})
}

// States handles GET /api/v1/client/proposals?ids=<id>,<id>: how each of
// this device's proposals was answered, in the order named. An id that is
// not a proposal of this device is gone.
func (h *Handler) States(w http.ResponseWriter, r *http.Request) {
	id := caller(r)
	var ids []string
	for _, p := range strings.Split(r.URL.Query().Get("ids"), ",") {
		if len(ids) == 20 {
			break
		}
		if len(p) >= 1 && len(p) <= 64 && !slices.Contains(ids, p) {
			ids = append(ids, p)
		}
	}
	states, err := h.proposals.States(id.DeviceID, ids)
	if err != nil {
		requests.Internal(w, "proposals handler", err)
		return
	}
	out := wire.ProposalStates{Proposals: []wire.ProposalState{}}
	for _, p := range ids {
		state := states[p]
		if state == "" {
			state = "gone"
		}
		out.Proposals = append(out.Proposals, wire.ProposalState{ID: p, State: state})
	}
	requests.WriteJSON(w, out)
}

// Detail handles GET /api/v1/proposals/detail?id=<id>: one proposal of the
// owner, in any state.
func (h *Handler) Detail(w http.ResponseWriter, r *http.Request) {
	me := caller(r).UserID
	p, err := h.proposals.Get(me, r.URL.Query().Get("id"))
	if errors.Is(err, repository.ErrNotFound) {
		http.Error(w, "proposal not found", http.StatusNotFound)
		return
	}
	if err != nil {
		requests.Internal(w, "proposals handler", err)
		return
	}
	out, err := h.out(me, p)
	if err != nil {
		requests.Internal(w, "proposals handler", err)
		return
	}
	requests.WriteJSON(w, out)
}

// Decide handles POST /api/v1/proposals/decide with {"proposal_id",
// "answer", "on"}: approve or deny. Approving touches no resource: the device
// registers its own draft once it learns of it, and the actions not named in
// on, when it is sent, start switched off.
func (h *Handler) Decide(w http.ResponseWriter, r *http.Request) {
	me := caller(r).UserID
	var req struct {
		ProposalID string   `json:"proposal_id"`
		Answer     string   `json:"answer"`
		On         []string `json:"on"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.ProposalID) == "" {
		http.Error(w, "proposal_id is required", http.StatusBadRequest)
		return
	}
	if req.Answer != "approve" && req.Answer != "deny" {
		http.Error(w, "answer must be approve or deny", http.StatusBadRequest)
		return
	}
	var picked []byte // the body with the picks, or nil
	var problem string
	var err error
	if req.On != nil {
		if req.Answer != "approve" {
			http.Error(w, "on goes with approve", http.StatusBadRequest)
			return
		}
		picked, problem, err = h.pick(me, req.ProposalID, req.On)
	}
	if err == nil && problem == "" {
		err = h.proposals.Decide(me, req.ProposalID, req.Answer == "approve", picked)
	}
	switch {
	case problem != "":
		http.Error(w, problem, http.StatusBadRequest)
		return
	case errors.Is(err, repository.ErrNotFound):
		http.Error(w, "proposal not found", http.StatusNotFound)
		return
	case errors.Is(err, repository.ErrAnswered):
		http.Error(w, "this proposal is no longer waiting", http.StatusConflict)
		return
	case err != nil:
		requests.Internal(w, "proposals handler", err)
		return
	}
	p, err := h.proposals.Get(me, req.ProposalID)
	if err != nil {
		requests.Internal(w, "proposals handler", err)
		return
	}
	out, err := h.out(me, p)
	if err != nil {
		requests.Internal(w, "proposals handler", err)
		return
	}
	requests.WriteJSON(w, map[string]any{"proposal": out})
}

// pick is the proposal's body with the owner's picks in it, or what is wrong
// with them. A waiting proposal's body never changes, so it is read first
// and written by the one UPDATE that approves.
func (h *Handler) pick(me, id string, on []string) (picked []byte, problem string, err error) {
	if len(on) == 0 {
		return nil, "pick at least one action", nil
	}
	p, err := h.proposals.Get(me, id)
	if err != nil {
		return nil, "", err
	}
	b := bodyOf(p)
	for i, name := range on {
		if !slices.ContainsFunc(b.Actions, func(a wire.ProposalAction) bool { return a.Name == name }) {
			return nil, "on names an action this proposal does not have", nil
		}
		if slices.Contains(on[:i], name) {
			return nil, "on names an action twice", nil
		}
	}
	b.On = on
	picked, err = json.Marshal(b)
	return picked, "", err
}

// out reads what OutOf needs: the owner's resources and, for a change, the
// proposal its live resource runs.
func (h *Handler) out(me string, p *repository.Proposal) (Out, error) {
	live, err := h.resources.List(me)
	if err != nil {
		return Out{}, err
	}
	var runs *repository.Proposal
	if x := requests.LiveOf(p, live); p.Kind == "change" && x != nil && x.ProposalID != "" {
		got, err := h.proposals.Get(me, x.ProposalID)
		switch {
		case err == nil && Defines(got, x):
			runs = got
		case err != nil && !errors.Is(err, repository.ErrNotFound):
			return Out{}, err
		}
	}
	return OutOf(p, live, runs), nil
}
