package rules

import (
	"slices"
	"strings"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/repository"
	sentences "github.com/conscience-ai/netlayer/internal/app/words"
)

// Done is Hop's line after Accept and after a revoke (01-policy-addition.md,
// "After Accept"): for each person and resource the rules in about touch, in
// about's order, what the rules answer from now on (sentences.Stretches).
// rules are the owner's rules as RuleRepository.List returns them, after the
// change. ended is, for a revoke, how many live grants ended with each rule
// of about: such a rule's line starts with "Aditya's grant on Calendar ended
// with it." The person is named by the first word of their display name,
// never he, she, his or her, and each moment is a token.
func Done(rules, about []*repository.RuleWithNames, ended []int64, now time.Time) string {
	var out []string
	var seen []*repository.RuleWithNames // one rule of each group already said
	for _, a := range about {
		if slices.ContainsFunc(seen, func(s *repository.RuleWithNames) bool { return sameGroup(s, a) }) {
			continue
		}
		seen = append(seen, a)
		for i, r := range about {
			if sameGroup(r, a) && i < len(ended) && ended[i] > 0 {
				out = append(out, sentences.GrantEndedWithIt(personOf(r), r.Resource))
			}
		}
		out = append(out, fromNow(rules, a, now))
	}
	return strings.Join(out, " ")
}

// fromNow is what the rules answer about the person and resource of a, from
// now on: the cuts are now and every start and end after now of that
// person's active rules on that resource, and each action's answer at a cut
// is the newest active rule that covers it then (repository.AnswerAt, the
// answer query in Go).
func fromNow(rules []*repository.RuleWithNames, a *repository.RuleWithNames, now time.Time) string {
	cuts := []time.Time{now}
	for _, r := range rules {
		if sameGroup(r, a) && r.Status == "active" {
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
	return sentences.Stretches(now, personOf(a), a.Resource, a.Actions, cuts, func(action string, at time.Time) string {
		if r := repository.AnswerAt(rules, a.Username, a.ResourceID, action, at); r != nil {
			return r.Access
		}
		return ""
	})
}
