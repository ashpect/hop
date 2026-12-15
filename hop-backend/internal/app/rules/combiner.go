package rules

import (
	"fmt"
	"slices"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/rules/preset"
	"github.com/conscience-ai/netlayer/internal/app/user"
)

// Card is what the combiner puts in the chat: one sentence per preset, in
// fixed wording, and the presets exactly as Accept will save them, in the
// order it saves them. Sentences[i] belongs to Presets[i], so each row keeps
// its own sentence. ID is given when the card is shown; Accept and Edit name
// it.
type Card struct {
	ID        string          `json:"id"`
	Sentences []string        `json:"sentences"`
	Presets   []preset.Preset `json:"presets"`
}

// Combine checks each preset again with Check and, when every one passes,
// writes the card (01-policy-addition.md, "The flow" step 2). It never adds a
// preset: a deny on read stays one preset and one row. On a failure the card
// is nil and the failures go back to the model; with two presets each reason
// says which one.
func Combine(presets []preset.Preset, env Env) (*Card, []Failure) {
	if len(presets) < 1 || len(presets) > 2 {
		return nil, []Failure{{Part: "presets", Reason: fmt.Sprintf("hand over one or two presets, not %d", len(presets))}}
	}
	card := &Card{}
	var fails []Failure
	for i, p := range presets {
		checked, fs := Check(p, env)
		for _, f := range fs {
			if len(presets) > 1 {
				f.Reason = fmt.Sprintf("preset %d: %s", i+1, f.Reason)
			}
			fails = append(fails, f)
		}
		card.Presets = append(card.Presets, checked)
	}
	if fails != nil {
		return nil, fails
	}

	// "Maya can add reminders but cannot read them" is a block on read and an
	// allow on write for the same person and resource. The card says exactly
	// that, and the block comes first, so Accept saves it first and the newer
	// allow answers write requests: both lines are true (Ashish, 2026-11-24).
	ps := card.Presets
	pair := func(first, second string) bool {
		return len(ps) == 2 && ps[0].Username == ps[1].Username && ps[0].Resource == ps[1].Resource &&
			ps[0].Access+" "+ps[0].Permission == first && ps[1].Access+" "+ps[1].Permission == second
	}
	if pair("allow write", "deny read") {
		ps[0], ps[1] = ps[1], ps[0]
	}
	readOnly := false
	if len(ps) == 2 && ps[0].Username == ps[1].Username && ps[0].Resource == ps[1].Resource {
		from0, until0 := span(ps[0], env.Now)
		from1, until1 := span(ps[1], env.Now)
		// An allow and a block on the same permission at the same moment: the
		// newer answers there, so the other line would be false (rules-1).
		if ps[0].Permission == ps[1].Permission && ps[0].Access != ps[1].Access && from0.Before(until1) && from1.Before(until0) {
			return nil, []Failure{{Part: "presets", Reason: "the two presets allow and block the same permission at the same time. Ask the owner which one holds when, and give the later one a from where the other ends"}}
		}
		// The block drops "or write" only when the allow on write answers write
		// for all of the block's time: it starts no later and ends no earlier.
		readOnly = pair("deny read", "allow write") && !from1.After(from0) && !until1.Before(until0)
	}

	for _, p := range ps {
		name := ""
		for _, c := range env.Connections {
			if c.Username == p.Username {
				name = c.Name
			}
		}
		card.Sentences = append(card.Sentences, sentence(p, name, readOnly, slices.Contains(permissions(env.Resources, p.Resource), "write")))
	}
	return card, nil
}

// sentence is the card's fixed wording for one checked preset: the card table
// of 12-rule-flow.md, with each moment as a token. The person is named by
// display name and username, or by username alone when user.DisplayName drops
// the display name. A deny on read says "read or write" when the resource has
// write, because blocking read blocks write (01 line 110), unless the card
// also allows write for all of the block's time (readOnly).
func sentence(p preset.Preset, name string, readOnly, hasWrite bool) string {
	who := p.Username
	if name = user.DisplayName(name); name != "" {
		who = name + " (" + p.Username + ")"
	}
	what := p.Permission
	if p.Access == "deny" && p.Permission == "read" && !readOnly && hasWrite {
		what = "read or write"
	}
	what += " your " + p.Resource
	if p.Resource == "reminder" {
		what += "s" // "your reminders", as the web app says it (rtPhrase in hop-frontend/src/lib/format.ts)
	}
	verb, verbForever := "cannot", "can never"
	if p.Access == "allow" {
		verb, verbForever = "can", "can always"
	}
	at := func(moment string) string {
		t, _ := time.Parse(time.RFC3339, moment) // Check parsed it
		return token(t)
	}
	switch {
	case p.Until == preset.Forever && p.From == "":
		return who + " " + verbForever + " " + what
	case p.Until == preset.Forever:
		return who + " " + verbForever + " " + what + " from " + at(p.From) + " on"
	case p.From == "":
		return who + " " + verb + " " + what + " until " + at(p.Until)
	}
	return who + " " + verb + " " + what + " from " + at(p.From) + " to " + at(p.Until)
}

// span is when a checked preset answers: an empty From starts at now
// (Accept), and forever ends after every end Check lets through.
func span(p preset.Preset, now time.Time) (from, until time.Time) {
	from, until = now, time.Unix(maxEnd+1, 0)
	if p.From != "" {
		from, _ = time.Parse(time.RFC3339, p.From) // Check parsed it
	}
	if p.Until != preset.Forever {
		until, _ = time.Parse(time.RFC3339, p.Until)
	}
	return from, until
}

// token writes a moment the one way every sentence the server writes does:
// the exact moment in UTC, to the second, between double square brackets, as
// [[2026-11-24T12:30:00Z]]. The web app finds each token and shows it in the
// viewer's own time zone and words, so the server needs no time zone and a
// stored sentence never goes stale (Ashish, 2026-11-24: "time conversion
// should be done on frontend"). The form is fixed for the server and the web
// app.
func token(t time.Time) string { return "[[" + t.UTC().Format(time.RFC3339) + "]]" }
