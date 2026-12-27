package rules

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/rules/preset"
	"github.com/conscience-ai/netlayer/internal/app/user"
	"github.com/conscience-ai/netlayer/internal/app/wire"
	sentences "github.com/conscience-ai/netlayer/internal/app/words"
)

// Card is what the combiner puts in the chat (01-policy-addition.md, "The
// flow" step 2): one sentence per preset in fixed wording, the notes on what
// follows from it, and the presets exactly as Accept will save or revoke
// them, in that order. Sentences[i] belongs to Presets[i], so each row keeps
// its own sentence. Kind is add (Accept and Edit) or remove (Revoke and
// Edit). Warnings are said before the card: an action that is off. ID is
// given when the card is shown; Accept and Edit name it. Replaces is the
// saved rule an add card made from Edit on it replaces: Accept revokes it in
// the same step (04 open point 5).
type Card struct {
	ID        string               `json:"id"`
	Kind      string               `json:"kind"`
	Sentences []sentences.Sentence `json:"sentences"`
	Notes     []string             `json:"notes"`
	Warnings  []string             `json:"warnings,omitempty"`
	Presets   []preset.Preset      `json:"presets"`
	Replaces  int64                `json:"replaces,omitempty"`
}

// Combine checks each preset again with Check and, when every one passes,
// writes the card. One card holds one or two rules to add, or one to ten
// rules to remove, never both (docs/internals.md, 6.3); an add card made
// from Edit on a saved rule also replaces that rule (env.Replaces). It never
// adds a preset: a deny on read stays one preset and one row. On a failure
// the card is nil and the failures go back to the model; with several
// presets each reason says which one.
func Combine(presets []preset.Preset, env Env) (*Card, []Failure) {
	removes := 0
	for _, p := range presets {
		if p.Rule != "" {
			removes++
		}
	}
	switch {
	case removes > 0 && removes < len(presets):
		return nil, []Failure{{Part: "presets", Reason: "a card holds rules to add or rules to remove, never both. Hand them over apart"}}
	case removes > 10:
		return nil, []Failure{{Part: "presets", Reason: fmt.Sprintf("hand over one to ten rules to remove, not %d", removes)}}
	case removes == 0 && (len(presets) < 1 || len(presets) > 2):
		return nil, []Failure{{Part: "presets", Reason: fmt.Sprintf(notOneCard, len(presets))}}
	}
	card := &Card{Kind: "add", Notes: []string{}}
	if removes > 0 {
		card.Kind = "remove"
	}
	var fails []Failure
	for i, p := range presets {
		checked, fs := Check(p, env)
		for _, f := range fs {
			if len(presets) > 1 {
				f.Reason = fmt.Sprintf("preset %d: %s", i+1, f.Reason)
			}
			fails = append(fails, f)
		}
		if card.Kind == "remove" && slices.Contains(card.Presets, checked) {
			continue // the same rule twice is one line
		}
		card.Presets = append(card.Presets, checked)
	}
	if fails != nil {
		return nil, fails
	}
	if card.Kind == "remove" {
		removeCard(card, env)
		return card, nil
	}

	// "Maya can add reminders but cannot read them" is a block on read and an
	// allow on write for the same person and resource. The card says exactly
	// that, and the block comes first, so Accept saves it first and the newer
	// allow answers write requests: both lines are true (Ashish, 2026-11-24).
	ps := card.Presets
	same := len(ps) == 2 && ps[0].Username == ps[1].Username && ps[0].Resource == ps[1].Resource
	pair := func(first, second string) bool {
		return same && ps[0].Access+" "+ps[0].Action == first && ps[1].Access+" "+ps[1].Action == second
	}
	if pair("allow write", "deny read") {
		ps[0], ps[1] = ps[1], ps[0]
	}
	readOnly := false
	if same {
		every := findResource(env.Resources, ps[0].Resource).actionNames()
		from0, until0 := span(ps[0], env.Now)
		from1, until1 := span(ps[1], env.Now)
		// An allow and a block that cover the same action at the same moment:
		// the newer answers there, so the other line would be false (rules-1).
		// The block on read and the allow on write are the one pair that may.
		if ps[0].Access != ps[1].Access && !pair("deny read", "allow write") && from0.Before(until1) && from1.Before(until0) &&
			intersects(covered(ps[0].Action, ps[0].Access, every), covered(ps[1].Action, ps[1].Access, every)) {
			reason := "the two presets allow and block the same action at the same time. Ask the owner which one holds when, and give the later one a from where the other ends"
			if ps[0].Action == "" || ps[1].Action == "" { // the block of every action
				reason += ". " + blockFirst
			}
			return nil, []Failure{{Part: "presets", Reason: reason}}
		}
		// The block drops "or write" only when the allow on write answers write
		// for all of the block's time: it starts no later and ends no earlier.
		readOnly = pair("deny read", "allow write") && !from1.After(from0) && !until1.Before(until0)
	}

	// Edit on a saved rule (04 open point 5): the card replaces it, and Accept
	// revokes it with the grants it made in the step that saves the new rows,
	// so the notes below leave it and its grants out.
	lead := []string{}
	if old := ruleOf(env.Rules, env.Replaces, env.Now); old != nil {
		card.Replaces = old.ID
		lead = append(lead, sentences.Replaces(sentenceOf(old).Text))
		madeBy := func(g *repository.Grant) bool { return g.RuleID != nil && *g.RuleID == old.ID }
		if slices.ContainsFunc(env.Grants, madeBy) {
			lead = append(lead, sentences.GrantEndsWithIt(personOf(old), old.Resource))
		}
		env.Rules = slices.DeleteFunc(slices.Clone(env.Rules), func(r *repository.RuleWithNames) bool { return r == old })
		env.Grants = slices.DeleteFunc(slices.Clone(env.Grants), madeBy)
	}

	added := rowsOf(ps, env)
	for i, p := range ps {
		r := findResource(env.Resources, p.Resource)
		every := r.actionNames()
		act, before := sentences.RuleAction(p.Action, every, p.Access == "deny" && p.Action == "read" && !readOnly && slices.Contains(every, "write"))
		from, until := moments(p)
		card.Sentences = append(card.Sentences, sentences.Card(personOf(added[i]), p.Access == "allow", act, before, p.Resource, from, until))
		if a := r.find(p.Action); a != nil && !a.On {
			card.Warnings = appendOnce(card.Warnings, sentences.ActionOff(a.Name, r.Name))
		}
	}
	card.Notes = append(lead, grantNotes(added, env)...)
	for i := range added {
		for _, n := range overlapNotes(added[i], env) {
			card.Notes = appendOnce(card.Notes, n)
		}
	}
	return card, nil
}

// notOneCard is the answer for a count of presets to add that one card does
// not hold, and blockFirst how two cards make "only this action".
const (
	notOneCard = "one card holds one or two rules to add, not %d. Hand over one or two, and tell the owner to ask for the others once this card is saved. " + blockFirst
	blockFirst = `For "this action and nothing else", make the block first and the allow after: hand over only the block of every action now, and tell the owner to ask for the allow once it is saved, since the newer rule answers`
)

// removeCard writes a remove card: each rule in its fixed wording, as saved,
// and under it what follows (01-policy-addition.md, "Intents come first"):
// the grant it made ends with it, or the person's requests come to the owner
// again; and an older rule that still covers its time answers again.
func removeCard(card *Card, env Env) {
	var removing []*repository.RuleWithNames
	for _, p := range card.Presets {
		removing = append(removing, ruleNamed(env.Rules, p.Rule, env.Now))
	}
	for _, r := range removing {
		card.Sentences = append(card.Sentences, sentenceOf(r))
		p := personOf(r)
		var older []string
		for _, o := range env.Rules {
			if o.ID < r.ID && !slices.Contains(removing, o) && sameGroup(o, r) && live(o, env.Now) &&
				intersects(covered(o.Action, o.Access, r.Actions), covered(r.Action, r.Access, r.Actions)) &&
				overlap(o, r, env.Now) {
				older = append(older, sentences.OlderAnswersAgain(sentenceOf(o).Text))
			}
		}
		switch {
		case slices.ContainsFunc(env.Grants, func(g *repository.Grant) bool { return g.RuleID != nil && *g.RuleID == r.ID }):
			card.Notes = appendOnce(card.Notes, sentences.GrantEndsWithIt(p, r.Resource))
		case older == nil:
			card.Notes = appendOnce(card.Notes, sentences.ComeAgain(p))
		}
		for _, n := range older {
			card.Notes = appendOnce(card.Notes, n)
		}
	}
}

// grantNotes are the card's lines on what the new deny rules do to the live
// grants they cover (decision 12, 04 "Rules and grants that already exist"):
// each grant ends where the rules, the new ones among them, first answer
// deny for its action, as Accept will end or cut it.
func grantNotes(added []*repository.RuleWithNames, env Env) []string {
	notes := []string{}
	for _, n := range added {
		if n.Access != "deny" {
			continue
		}
		spans := append(activeAbout(env.Rules, n, env.Now), added...)
		for _, g := range env.Grants {
			if g.Holder.Username != n.Username || g.ResourceID != n.ResourceID || !repository.Covers(n, g.Action) ||
				(g.EndsAt != nil && !g.EndsAt.After(env.Now)) {
				continue
			}
			from := repository.DenyFrom(sameAbout(spans, n), g.Action, env.Now)
			holder := wire.Person{Username: g.Holder.Username, Name: user.DisplayName(g.Holder.Name)}
			switch {
			case from == nil:
			case !from.After(env.Now) && g.EndsAt == nil:
				notes = appendOnce(notes, sentences.GrantEndsNowNoEnd(holder, g.Action, g.ResourceName))
			case !from.After(env.Now):
				notes = appendOnce(notes, sentences.GrantEndsNow(holder, g.Action, g.ResourceName, g.EndsAt.Sub(env.Now)))
			case g.EndsAt == nil || g.EndsAt.After(*from):
				notes = appendOnce(notes, sentences.GrantCut(holder, g.Action, g.ResourceName, *from))
			}
		}
	}
	return notes
}

// overlapNotes are the card's lines on an older rule whose answer the new
// one changes (decision 16, 01 "When rules overlap"): an older rule of the
// other access about the same person and resource that covers an action the
// new one covers, in time they share from now on. The older rule itself is
// not changed.
func overlapNotes(n *repository.RuleWithNames, env Env) []string {
	var notes []string
	for _, o := range env.Rules {
		if !sameGroup(o, n) || !live(o, env.Now) || o.Access == n.Access ||
			!intersects(covered(o.Action, o.Access, n.Actions), covered(n.Action, n.Access, n.Actions)) || !overlap(o, n, env.Now) {
			continue
		}
		start := latest(env.Now, o.StartsAt, n.StartsAt)
		end := n.EndsAt
		if end == nil || (o.EndsAt != nil && o.EndsAt.Before(*end)) {
			end = o.EndsAt
		}
		notes = append(notes, sentences.Overrides(sentences.OverlapLead(env.Now, start, end), o.Access == "allow", personOf(n), o.EndsAt))
	}
	return notes
}

// rowsOf is an add card's presets as Accept will save them at now: ids after
// every rule the owner has, in the card's order, an empty From at now, and
// forever with no end.
func rowsOf(ps []preset.Preset, env Env) []*repository.RuleWithNames {
	var top int64
	for _, r := range env.Rules {
		top = max(top, r.ID)
	}
	var out []*repository.RuleWithNames
	for i, p := range ps {
		res := findResource(env.Resources, p.Resource)
		r := &repository.RuleWithNames{ID: top + int64(i) + 1, Username: p.Username, ResourceID: res.ID, Resource: res.Name,
			Actions: res.actionNames(), Action: p.Action, Access: p.Access, StartsAt: env.Now, Status: "active"}
		for _, c := range env.Connections {
			if c.Username == p.Username {
				r.Name = c.Name
			}
		}
		from, until := moments(p)
		if from != nil {
			r.StartsAt = *from
		}
		r.EndsAt = until
		out = append(out, r)
	}
	return out
}

// moments is a checked preset's From and Until: nil for a rule that starts
// at Accept, and for forever.
func moments(p preset.Preset) (from, until *time.Time) {
	if p.From != "" {
		t, _ := time.Parse(time.RFC3339, p.From) // Check parsed it
		from = &t
	}
	if p.Until != preset.Forever {
		t, _ := time.Parse(time.RFC3339, p.Until)
		until = &t
	}
	return from, until
}

// span is when a checked preset answers: an empty From starts at now
// (Accept), and forever ends after every end Check lets through.
func span(p preset.Preset, now time.Time) (from, until time.Time) {
	from, until = now, time.Unix(maxEnd+1, 0)
	f, u := moments(p)
	if f != nil {
		from = *f
	}
	if u != nil {
		until = *u
	}
	return from, until
}

// covered is the actions a rule answers for (docs/internals.md, 5.4 step
// 11): every action when it names none, write too for a deny on read.
func covered(action, access string, every []string) []string {
	switch {
	case action == "":
		return every
	case action == "read" && access == "deny":
		return []string{"read", "write"}
	}
	return []string{action}
}

func intersects(a, b []string) bool {
	return slices.ContainsFunc(a, func(x string) bool { return slices.Contains(b, x) })
}

// overlap is whether two rules both answer at some moment from now on.
func overlap(a, b *repository.RuleWithNames, now time.Time) bool {
	start := latest(now, a.StartsAt, b.StartsAt)
	return (a.EndsAt == nil || a.EndsAt.After(start)) && (b.EndsAt == nil || b.EndsAt.After(start))
}

func latest(ts ...time.Time) time.Time {
	return slices.MaxFunc(ts, time.Time.Compare)
}

func sameGroup(a, b *repository.RuleWithNames) bool {
	return a.Username == b.Username && a.ResourceID == b.ResourceID
}

// activeAbout is the owner's live rules about n's person and resource.
func activeAbout(rules []*repository.RuleWithNames, n *repository.RuleWithNames, now time.Time) []*repository.RuleWithNames {
	var out []*repository.RuleWithNames
	for _, r := range rules {
		if sameGroup(r, n) && live(r, now) {
			out = append(out, r)
		}
	}
	return out
}

func sameAbout(rules []*repository.RuleWithNames, n *repository.RuleWithNames) []*repository.RuleWithNames {
	return slices.DeleteFunc(slices.Clone(rules), func(r *repository.RuleWithNames) bool { return !sameGroup(r, n) })
}

// personOf is the person a rule is about, named as the card names them: the
// display name through user.DisplayName, or the username alone.
func personOf(r *repository.RuleWithNames) wire.Person {
	return wire.Person{Username: r.Username, Name: user.DisplayName(r.Name)}
}

func appendOnce(list []string, s string) []string {
	if slices.Contains(list, s) {
		return list
	}
	return append(list, s)
}

// partsJSON is a sentence's parts as the rules table keeps them.
func partsJSON(s sentences.Sentence) string {
	b, err := json.Marshal(s.Parts)
	if err != nil {
		panic(err) // a slice of this package's own type always encodes
	}
	return string(b)
}
