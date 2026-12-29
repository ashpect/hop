package requests

import (
	"encoding/json"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/wire"
	"github.com/conscience-ai/netlayer/internal/app/words"
)

// The JSON of the owner's API (docs/internals.md, part 3).

// Ref is a thing by id and name. A nil ID is null.
type Ref struct {
	ID   *string `json:"id"`
	Name string  `json:"name"`
}

// IDName is a thing by id and name, the id always set.
type IDName struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// WaitingItem is one request card (3.4).
type WaitingItem struct {
	ID            string         `json:"id"`
	Person        wire.Person    `json:"person"`
	Resource      IDName         `json:"resource"`
	Device        IDName         `json:"device"`
	Action        string         `json:"action"`
	ActPhrase     string         `json:"act_phrase"`
	Inputs        wire.Inputs    `json:"inputs"`
	Period        string         `json:"period"`
	PeriodSeconds *int64         `json:"period_seconds"`
	TimeWords     string         `json:"time_words"`
	AllowWords    string         `json:"allow_words"`
	Sentence      words.Sentence `json:"sentence"`
	CreatedAt     string         `json:"created_at"`
}

// ProposalCard is one agent's request on Home, "From your agents": a
// custom resource to add or change (the custom resources build, contract 5.5).
type ProposalCard struct {
	ID          string         `json:"id"`
	Agent       string         `json:"agent"`
	Kind        string         `json:"kind"`
	Key         string         `json:"key"` // the resource's key on its device
	Name        string         `json:"name"`
	ServerWords string         `json:"server_words"`
	Device      IDName         `json:"device"`
	Sentence    words.Sentence `json:"sentence"`
	CreatedAt   string         `json:"created_at"`
}

// CardOf is a proposal's card, named by p.Name: the caller sets it to
// ShownName, so a change names the live resource as the server holds it.
func CardOf(p *repository.Proposal) ProposalCard {
	var body struct {
		Server wire.ProposalServer `json:"server"`
	}
	_ = json.Unmarshal(p.Body, &body) // written by Propose from a checked draft
	return ProposalCard{ID: p.ID, Agent: p.Agent, Kind: p.Kind, Key: p.Key, Name: p.Name,
		ServerWords: words.ServerWords(body.Server), Device: IDName{p.DeviceID, p.DeviceName},
		Sentence: words.Proposal(p.Agent, p.Kind, p.Name), CreatedAt: Stamp(p.CreatedAt)}
}

// LiveOf is the live custom resource of the proposal's device and key, or nil.
func LiveOf(p *repository.Proposal, list []*repository.Resource) *repository.Resource {
	for _, x := range list {
		if x.DeviceID == p.DeviceID && x.Key == p.Key && x.Kind == "custom" {
			return x
		}
	}
	return nil
}

// ShownName is the name a proposal's card shows: for a change, the live
// resource's name; else, or when it is gone, the draft's name.
func ShownName(p *repository.Proposal) string {
	if p.Kind == "change" && p.LiveName != "" {
		return p.LiveName
	}
	return p.Name
}

// GrantRef is the grant of an activity item.
type GrantRef struct {
	ID     int64   `json:"id"`
	Period string  `json:"period"`
	MadeBy string  `json:"made_by"`
	EndsAt *string `json:"ends_at"`
	Live   bool    `json:"live"`
}

// RuleRef is the rule of an activity item: the words "Your rule" open it.
type RuleRef struct {
	ID        int64          `json:"id"`
	Name      string         `json:"name"`
	Sentence  words.Sentence `json:"sentence"`
	CreatedAt string         `json:"created_at"`
}

// Item is one exchange of the activity log (3.9).
type Item struct {
	ID            string         `json:"id"`
	Side          string         `json:"side"`
	Person        wire.Person    `json:"person"`
	Agent         string         `json:"agent"`
	Resource      Ref            `json:"resource"`
	Action        string         `json:"action"`
	ActPhrase     string         `json:"act_phrase"`
	Inputs        wire.Inputs    `json:"inputs"`
	Period        string         `json:"period"`
	PeriodSeconds *int64         `json:"period_seconds"`
	TimeWords     string         `json:"time_words"`
	State         string         `json:"state"`
	Reason        *string        `json:"reason"`
	Basis         *string        `json:"basis"`
	Rule          *RuleRef       `json:"rule"`
	Grant         *GrantRef      `json:"grant"`
	Device        *IDName        `json:"device"`
	QuestionNo    *int           `json:"question_no"`
	Budget        int            `json:"budget"`
	Result        any            `json:"result"`
	Told          *string        `json:"told"`
	MayHaveRun    bool           `json:"may_have_run"`     // a custom run whose call may have gone out
	Detail        string         `json:"detail,omitempty"` // in only: the device's reason for a failed run
	Line          words.Sentence `json:"line"`
	CreatedAt     string         `json:"created_at"`
	DecidedAt     *string        `json:"decided_at"`
	DoneAt        *string        `json:"done_at"`
}

// Stamp is a moment on the wire: RFC 3339 in UTC.
func Stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// StampOf is a moment that may be missing, or null.
func StampOf(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := Stamp(*t)
	return &s
}

func optional[T comparable](v T) *T {
	var zero T
	if v == zero {
		return nil
	}
	return &v
}

func secondsOf(period string, seconds int64) *int64 {
	if period != "span" {
		return nil
	}
	return &seconds
}

// WaitingOf is the card of a request that waits on the owner.
func WaitingOf(w *repository.Waiting) WaitingItem {
	asker := Person(w.Asker.Username, w.Asker.Name)
	return WaitingItem{ID: w.ID, Person: asker,
		Resource: IDName{w.ResourceID, w.ResourceName}, Device: IDName{w.DeviceID, w.DeviceName},
		Action: w.Action, ActPhrase: words.ActPhrase(w.Action), Inputs: w.Inputs,
		Period: w.Period, PeriodSeconds: secondsOf(w.Period, w.Seconds),
		TimeWords: words.TimeWords(w.Period, w.Seconds), AllowWords: words.AllowWords(w.Period, w.Seconds),
		Sentence:  words.Request(asker, w.Action, w.ResourceName, w.Period, w.Seconds),
		CreatedAt: Stamp(w.CreatedAt)}
}

// ItemOf is one exchange as userID sees it. An asker never learns who
// answered or where it ran, so side out leaves those out (3.9).
func ItemOf(userID string, it *repository.Item, budget int) Item {
	side, person := "in", Person(it.Asker.Username, it.Asker.Name)
	if it.AskerID == userID {
		side, person = "out", Person(it.Owner.Username, it.Owner.Name)
	}
	answered := it.Basis
	if it.State == "denied" && it.Reason != answered {
		answered = "" // let through, and ended before it ran: the owner or their rule did not deny it
	}
	agent := ""
	if side == "out" { // the label names the asker's device, which the owner never learns
		agent = it.Agent
	}
	out := Item{ID: it.ID, Side: side, Person: person, Agent: agent,
		Resource: Ref{Name: it.ResourceName}, Action: it.Action, ActPhrase: words.ActPhrase(it.Action),
		Inputs: it.Inputs, Period: it.Period, PeriodSeconds: secondsOf(it.Period, it.Seconds),
		TimeWords: words.TimeWords(it.Period, it.Seconds), State: it.State, Budget: budget,
		MayHaveRun: it.MayHaveRun,
		Line:       words.Line(side, it.State, answered, person, it.Agent, it.Action, it.ResourceName, it.Period, it.Seconds),
		CreatedAt:  Stamp(it.CreatedAt), DecidedAt: StampOf(it.DecidedAt), DoneAt: StampOf(it.DoneAt)}
	if side == "in" {
		if it.ResourceID == "" { // the name or the action is the asker's own text
			out.Resource.Name, out.Action, out.ActPhrase, out.Line = words.NotShared, "request", "request", words.AskedUnknown(person)
		}
		out.Resource.ID = optional(it.ResourceID)
		out.Reason, out.Basis, out.QuestionNo, out.Detail = optional(it.Reason), optional(it.Basis), optional(it.QuestionNo), it.Detail
		if it.DeviceID != "" {
			out.Device = &IDName{it.DeviceID, it.DeviceName}
		}
		if g := it.Grant; g != nil {
			out.Grant = &GrantRef{ID: g.ID, Period: g.Period, MadeBy: g.MadeBy, EndsAt: StampOf(g.EndsAt), Live: g.Live}
		}
		if r := it.Rule; r != nil {
			out.Rule = &RuleRef{ID: r.ID, Name: words.RuleName(it.Asker.Username, it.ResourceName, r.Action, r.Access, r.ID),
				Sentence: words.SentenceOf(r.Sentence, r.Parts, it.ResourceName), CreatedAt: Stamp(r.CreatedAt)}
		}
	}
	if it.State == "denied" || it.State == "failed" || (it.State == "ran" && it.Reason != "") {
		told := words.Told(it.Reason, it.MayHaveRun && !(side == "in" && it.State == "ran"))
		out.Told = &told
	}
	switch {
	case it.State == "ran" && it.Reason != "" && side == "out":
		// Taken back, not picked up, or its connection was removed or its grant
		// revoked: the asker never got it, so the asker's own Activity shows it
		// as a request that did not go through.
		out.State = "failed"
		out.Line = words.Line(side, "failed", it.Basis, person, it.Agent, it.Action, it.ResourceName, it.Period, it.Seconds)
	case it.State == "ran" && (side == "in" || it.ToldAt != nil):
		// The asker sees a result only once their agent was handed it, so a
		// take back or the fetch limit gives a once run of a file back for an
		// answer nobody read.
		out.Result = resultOf(&it.Request)
	}
	return out
}

// resultOf is a stored result as the owner sees it. A file shows its name
// only: the file itself passes through (03 open point 4).
func resultOf(q *repository.Request) any {
	switch q.ResultKind {
	case "fields":
		fields := map[string]string{}
		_ = json.Unmarshal([]byte(q.ResultText), &fields) // written by Finish from a map
		return map[string]any{"kind": "fields", "fields": fields}
	case "version", "file":
		return map[string]any{"kind": q.ResultKind, "name": q.ResultName}
	}
	return map[string]any{"kind": "text", "text": q.ResultText}
}
