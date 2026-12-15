package rules

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/user"
)

// Done is Hop's reply after Accept and after a revoke: "Done." and what the
// rules will answer from now on (01-policy-addition.md, "After Accept"), for
// the person and resource of each rule in about, in about's order. rules are
// the owner's rules as RuleRepository.List returns them. It repeats the
// person's name, never writes he, she, his or her, and adds no "After that I
// will ask you again" (12-rule-flow.md, "Accept, Edit and give up"). Each
// moment is a token, as on the card.
func Done(rules, about []*repository.RuleWithNames, now time.Time) string {
	out := []string{"Done."}
	var seen []string
	for _, a := range about {
		if key := a.Username + " " + a.ResourceType; !slices.Contains(seen, key) {
			seen = append(seen, key)
			out = append(out, fromNow(rules, a, now)...)
		}
	}
	return strings.Join(out, " ")
}

// fromNow is what the rules answer about the person and resource of a: one
// sentence for each stretch of time in which every permission gets the same
// answer. Answers change only where a rule starts or ends, so the answer at a
// stretch's start holds for the whole stretch. A stretch where no rule
// answers is left out: the owner is asked then, as without rules. The person
// is named as on the card: the display name, or the username when
// user.DisplayName drops the display name.
func fromNow(rules []*repository.RuleWithNames, a *repository.RuleWithNames, now time.Time) []string {
	name, resource, perms := cmp.Or(user.DisplayName(a.Name), a.Username), a.ResourceType, permissions(a.ResourceType)
	cuts := []time.Time{now}
	for _, r := range rules {
		if r.Username == a.Username && r.ResourceType == resource && r.Status == "active" {
			if r.StartsAt.After(now) {
				cuts = append(cuts, r.StartsAt)
			}
			if r.EndsAt != nil && r.EndsAt.After(now) {
				cuts = append(cuts, *r.EndsAt)
			}
		}
	}
	slices.SortFunc(cuts, time.Time.Compare)
	cuts = slices.CompactFunc(cuts, time.Time.Equal)

	type stretch struct {
		from, to time.Time // to is zero for no end
		answers  []string  // allow, deny or "" for each of perms
	}
	var stretches []stretch
	for i, c := range cuts {
		s := stretch{from: c}
		if i+1 < len(cuts) {
			s.to = cuts[i+1]
		}
		for _, p := range perms {
			answer := ""
			if r := repository.AnswerAt(rules, a.Username, resource, p, c); r != nil {
				answer = r.Access
			}
			s.answers = append(s.answers, answer)
		}
		if n := len(stretches); n > 0 && slices.Equal(stretches[n-1].answers, s.answers) {
			stretches[n-1].to = s.to
		} else {
			stretches = append(stretches, s)
		}
	}

	verb := map[string]string{"allow": "approve", "deny": "refuse"}
	var out []string
	named := false // a sentence before named the person and the resource
	for _, s := range stretches {
		var order []string // the answers given, by first permission
		for _, answer := range s.answers {
			if answer != "" && !slices.Contains(order, answer) {
				order = append(order, answer)
			}
		}
		if order == nil {
			continue
		}
		var lead string
		switch {
		case !s.from.After(now) && s.to.IsZero():
			lead = "From now on"
		case !s.from.After(now):
			lead = "Until " + token(s.to)
		case s.to.IsZero():
			lead = "From " + token(s.from) + " on"
		default:
			lead = "From " + token(s.from) + " to " + token(s.to)
		}
		var clauses []string
		if named && len(order) == 1 && !slices.Contains(s.answers, "") {
			clauses = []string{verb[order[0]] + " them"}
			if len(perms) > 1 {
				clauses[0] += " all"
			}
		} else {
			for _, answer := range order {
				var these []string
				for i, p := range perms {
					if s.answers[i] == answer {
						these = append(these, p)
					}
				}
				if named {
					clauses = append(clauses, fmt.Sprintf("%s %s's %s requests", verb[answer], name, strings.Join(these, " and ")))
				} else {
					clauses = append(clauses, fmt.Sprintf("%s %s's %s %s requests for you", verb[answer], name, resource, strings.Join(these, " and ")))
					named = true
				}
			}
		}
		out = append(out, lead+" I will "+strings.Join(clauses, " and ")+".")
	}
	if out == nil {
		return []string{"From now on I will ask you about " + name + "'s " + resource + " requests."}
	}
	return out
}
