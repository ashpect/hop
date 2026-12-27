package words

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// Stretches is what the rules answer from now on about one person and one
// resource: steps 2 to 4 of the comment above (docs/internals.md, part 7).
// cuts are step 1: now and every start and end after now of that person's
// active rules on that resource, sorted, each once, now first. answer gives
// the newest active rule's access ("allow", "deny" or "") for an action at a
// moment; actions are the resource's, in its order.
func Stretches(now time.Time, p wire.Person, resource string, actions []string, cuts []time.Time,
	answer func(action string, at time.Time) string) string {
	type stretch struct {
		from    time.Time
		to      *time.Time // nil: no end
		answers []string   // allow, deny or "" for each action
	}
	var all []stretch
	for i, c := range cuts {
		s := stretch{from: c}
		if i+1 < len(cuts) {
			s.to = &cuts[i+1]
		}
		for _, a := range actions {
			s.answers = append(s.answers, answer(a, c))
		}
		if n := len(all); n > 0 && slices.Equal(all[n-1].answers, s.answers) {
			all[n-1].to = s.to
			continue
		}
		all = append(all, s)
	}
	all = slices.DeleteFunc(all, func(s stretch) bool {
		return !slices.ContainsFunc(s.answers, func(a string) bool { return a != "" })
	})
	if len(all) == 0 {
		return ComeAgain(p)
	}
	verbs := map[string]string{"allow": "approve", "deny": "refuse"}
	first := true // the group's first clause names the resource
	var out []string
	for _, s := range all {
		lead := ""
		if len(all) > 1 || s.from.After(now) {
			lead = OverlapLead(now, s.from, s.to)
		}
		var clauses, order []string // order: the answers given, by their first action
		for _, a := range s.answers {
			if a != "" && !slices.Contains(order, a) {
				order = append(order, a)
			}
		}
		for _, a := range order {
			var these []string
			for i, action := range actions {
				if s.answers[i] == a {
					these = append(these, action)
				}
			}
			clause := verbs[a] + " " + First(p) + "'s " + listWith(these, " and ") + " requests"
			if first {
				clause += " on " + resource + " for you"
				first = false
			}
			clauses = append(clauses, clause)
		}
		out = append(out, lead+"hop will "+strings.Join(clauses, " and ")+".")
	}
	return strings.Join(out, " ")
}

// SentenceOf is a rule's stored sentence and its parts, with its resource by
// the name it has now: a renamed resource keeps its rules (02 open point 8). A
// sentence stored with no parts shows as it is, as one plain part.
func SentenceOf(text, parts, resource string) Sentence {
	var ps []Part
	if json.Unmarshal([]byte(parts), &ps) != nil || len(ps) == 0 {
		return Sentence{Text: text, Parts: []Part{{T: text}}}
	}
	for i := range ps {
		if ps[i].M == MarkRes && resource != "" {
			ps[i].T = resource
		}
	}
	return join(ps...)
}
