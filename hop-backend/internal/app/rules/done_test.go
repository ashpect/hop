package rules

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/rules/preset"
)

// nov20 is 10:00 on Fri 20 Nov for an owner in India: "now" in the overlap
// example (01:149, 01:171-174).
var nov20 = time.Date(2026, 11, 20, 4, 30, 0, 0, time.UTC)

var noEnd = math.Inf(1)

// row is one of the owner's active rules as List returns it: the person by
// username and display name (from conns), from and until hours after nov20,
// with no end when until is noEnd.
func row(id int64, username, resource, action, access string, from, until float64) *repository.RuleWithNames {
	hours := func(h float64) time.Time { return nov20.Add(time.Duration(h * float64(time.Hour))) }
	r := &repository.RuleWithNames{ID: id, Username: username, ResourceID: resource, Resource: resource, Actions: actionsOf(resource), Action: action,
		Access: access, StartsAt: hours(from), Status: "active"}
	for _, c := range conns {
		if c.Username == username {
			r.Name = c.Name
		}
	}
	if !math.IsInf(until, 1) {
		end := hours(until)
		r.EndsAt = &end
	}
	return r
}

func revoked(r *repository.RuleWithNames) *repository.RuleWithNames {
	r.Status = "revoked"
	return r
}

// saidLate is r as saved when the owner gave its length late after r's
// start: the model writes the owner's time plus the length, with seconds,
// and r's end is what Check keeps of that.
func saidLate(r *repository.RuleWithNames, late time.Duration) *repository.RuleWithNames {
	p, _ := Check(preset.Preset{Name: r.Name, Resource: r.Resource, Action: r.Action, Access: r.Access,
		Until: r.EndsAt.Add(late).In(ist).Format(time.RFC3339)}, Env{Resources: Resources, OwnerWords: []string{r.Name}, Connections: conns, Now: r.StartsAt.Add(late)})
	end, _ := time.Parse(time.RFC3339, p.Until)
	r.EndsAt = &end
	return r
}

// The line after Accept and after a revoke (01, "After Accept";
// impl/21-contract.md, part 7, Stretches), worked out from the rule rows,
// with each moment as a token in UTC (D1). The overlap example says what the
// note says, in the contract's words, with its two times as tokens:
// [[2026-11-20T05:30:00Z]] is 11:00 and [[2026-11-20T07:30:00Z]] is 13:00 in
// India. One stretch that starts now has no lead.
func TestDone(t *testing.T) {
	// The overlap example as stored (01, "How rules are stored"): 10:00 to 13:00 and 10:00 to 11:00.
	denyThree := func() *repository.RuleWithNames { return row(1, "ashish", "calendar", "read", "deny", 0, 3) }
	allowOne := func() *repository.RuleWithNames { return row(2, "ashish", "calendar", "read", "allow", 0, 1) }
	const note = "Until [[2026-11-20T05:30:00Z]] hop will approve Ashish's read requests on calendar for you and refuse Ashish's write requests. " +
		"From [[2026-11-20T05:30:00Z]] to [[2026-11-20T07:30:00Z]] hop will refuse Ashish's read and write requests."
	const refusedThreeHours = "hop will refuse Ashish's read and write requests on calendar for you."
	for _, tc := range []struct {
		name  string
		rules []*repository.RuleWithNames // in id order
		about []int64                     // the ids Done is about: the rules just saved, or the one revoked
		ended []int64                     // for a revoke: live grants that ended with each
		now   float64                     // hours after nov20
		want  string
	}{
		{name: "01 the overlap example", rules: []*repository.RuleWithNames{denyThree(), allowOne()}, about: []int64{2}, want: note},
		{name: "01 said in the other order, refused for all three hours",
			rules: []*repository.RuleWithNames{row(1, "ashish", "calendar", "read", "allow", 0, 1), row(2, "ashish", "calendar", "read", "deny", 0, 3)},
			about: []int64{2}, want: refusedThreeHours},
		{name: "01 after the allow is revoked, the older rule answers again",
			rules: []*repository.RuleWithNames{denyThree(), revoked(allowOne())}, about: []int64{2}, want: refusedThreeHours},
		{name: "04 after the allow is revoked, its grant ended with it", rules: []*repository.RuleWithNames{denyThree(), revoked(allowOne())},
			about: []int64{2}, ended: []int64{1}, want: "Ashish's grant on calendar ended with it. " + refusedThreeHours},
		{name: "01 after the deny is revoked", rules: []*repository.RuleWithNames{revoked(denyThree()), allowOne()}, about: []int64{1},
			want: "hop will approve Ashish's read requests on calendar for you."},
		{name: "04 after the last rule is revoked, the requests come to the owner", rules: []*repository.RuleWithNames{revoked(denyThree()), revoked(allowOne())},
			about: []int64{2}, want: "Ashish's requests will come to you again."},
		{name: "01 at 11:15 the allow has ended", rules: []*repository.RuleWithNames{denyThree(), allowOne()}, about: []int64{2}, now: 1.25,
			want: refusedThreeHours},
		{name: "01 said with durations at 10:00:15 and 12:00:40: both ends are kept to the minute, the owner's 13:00, so no stretch from 13:00 to 13:00",
			rules: []*repository.RuleWithNames{saidLate(row(1, "ashish", "calendar", "read", "deny", 0, 3), 15*time.Second),
				saidLate(row(2, "ashish", "calendar", "read", "allow", 2, 3), 40*time.Second)},
			about: []int64{2}, now: 2,
			want: "hop will approve Ashish's read requests on calendar for you and refuse Ashish's write requests."},
		{name: "rules about another person or resource, an ended rule and a revoked rule are left out",
			rules: []*repository.RuleWithNames{denyThree(), allowOne(),
				row(3, "sara_k", "calendar", "read", "allow", 0, 3), row(4, "ashish", "notes", "read", "allow", 0, 3),
				row(5, "ashish", "calendar", "read", "allow", -3, -1), revoked(row(6, "ashish", "calendar", "read", "allow", 0, 3))},
			about: []int64{2}, want: note},
		{name: "01 never", rules: []*repository.RuleWithNames{row(1, "sara_k", "calendar", "read", "deny", 0, noEnd)}, about: []int64{1},
			want: "hop will refuse Sara's read and write requests on calendar for you."},
		{name: "01 always", rules: []*repository.RuleWithNames{row(1, "dana_m", "notes", "read", "allow", 0, noEnd)}, about: []int64{1},
			want: "hop will approve Dana's read requests on notes for you."},
		{name: "01 a deny on read, on a resource with read only", rules: []*repository.RuleWithNames{row(1, "sara_k", "contacts", "read", "deny", 0, 8)},
			about: []int64{1}, want: "hop will refuse Sara's read requests on contacts for you."},
		{name: "01 a deny on every action", rules: []*repository.RuleWithNames{row(1, "sara_k", "uber", "", "deny", 0, noEnd)},
			about: []int64{1}, want: "hop will refuse Sara's get ride status and book a cab requests on uber for you."},
		{name: "01 a rule that starts later", rules: []*repository.RuleWithNames{row(1, "dana_m", "calendar", "write", "allow", 11, 20)},
			about: []int64{1}, want: "From [[2026-11-20T15:30:00Z]] to [[2026-11-21T00:30:00Z]] hop will approve Dana's write requests on calendar for you."},
		{name: "01 two rules from one card",
			rules: []*repository.RuleWithNames{row(1, "sara_k", "documents", "read", "allow", 0, noEnd), row(2, "sara_k", "documents", "write", "deny", 0, noEnd)},
			about: []int64{1, 2}, want: "hop will approve Sara's read requests on documents for you and refuse Sara's write requests."},
		{name: "01 a newer allow over an older block",
			rules: []*repository.RuleWithNames{row(1, "ashish", "calendar", "read", "deny", -10, noEnd), allowOne()}, about: []int64{2},
			want: "Until [[2026-11-20T05:30:00Z]] hop will approve Ashish's read requests on calendar for you and refuse Ashish's write requests. " +
				"From [[2026-11-20T05:30:00Z]] on hop will refuse Ashish's read and write requests."},
		{name: "01 an ended rule adds no stretch before now",
			rules: []*repository.RuleWithNames{row(1, "ashish", "calendar", "read", "deny", -10, noEnd), allowOne(), row(3, "ashish", "calendar", "read", "allow", -3, -1)},
			about: []int64{2},
			want: "Until [[2026-11-20T05:30:00Z]] hop will approve Ashish's read requests on calendar for you and refuse Ashish's write requests. " +
				"From [[2026-11-20T05:30:00Z]] on hop will refuse Ashish's read and write requests."},
		{name: "01 a rule that repeats an older one", rules: []*repository.RuleWithNames{denyThree(), row(2, "ashish", "calendar", "read", "deny", 0, 3)},
			about: []int64{2}, want: refusedThreeHours},
		{name: "12:270 a newer allow on write wins over a deny on read",
			rules: []*repository.RuleWithNames{denyThree(), row(2, "ashish", "calendar", "write", "allow", 0, 2)}, about: []int64{2},
			want: "Until [[2026-11-20T06:30:00Z]] hop will refuse Ashish's read requests on calendar for you and approve Ashish's write requests. " +
				"From [[2026-11-20T06:30:00Z]] to [[2026-11-20T07:30:00Z]] hop will refuse Ashish's read and write requests."},
		{name: "12:270 a newer allow on write that starts later, over an older deny on read with no end",
			rules: []*repository.RuleWithNames{row(1, "ashish", "calendar", "read", "deny", -10, noEnd), row(2, "ashish", "calendar", "write", "allow", 1, 2)},
			about: []int64{2},
			want: "Until [[2026-11-20T05:30:00Z]] hop will refuse Ashish's read and write requests on calendar for you. " +
				"From [[2026-11-20T05:30:00Z]] to [[2026-11-20T06:30:00Z]] hop will refuse Ashish's read requests and approve Ashish's write requests. " +
				"From [[2026-11-20T06:30:00Z]] on hop will refuse Ashish's read and write requests."},
		{name: "11-data:95 an older allow on write loses to a newer deny on read",
			rules: []*repository.RuleWithNames{row(1, "ashish", "calendar", "write", "allow", 0, 2), row(2, "ashish", "calendar", "read", "deny", 0, 3)},
			about: []int64{2}, want: refusedThreeHours},
		{name: "a resource with one action",
			rules: []*repository.RuleWithNames{row(1, "ashish", "contacts", "read", "deny", 0, 3), row(2, "ashish", "contacts", "read", "allow", 0, 1)},
			about: []int64{2}, want: "Until [[2026-11-20T05:30:00Z]] hop will approve Ashish's read requests on contacts for you. " +
				"From [[2026-11-20T05:30:00Z]] to [[2026-11-20T07:30:00Z]] hop will refuse Ashish's read requests."},
		{name: "a time with no rule is not spoken (16 answer 7)",
			rules: []*repository.RuleWithNames{row(1, "ashish", "calendar", "read", "allow", 0, 1), row(2, "ashish", "calendar", "read", "deny", 2, 3)},
			about: []int64{2}, want: "Until [[2026-11-20T05:30:00Z]] hop will approve Ashish's read requests on calendar for you. " +
				"From [[2026-11-20T06:30:00Z]] to [[2026-11-20T07:30:00Z]] hop will refuse Ashish's read and write requests."},
		{name: "a later stretch where one action has no rule names the actions",
			rules: []*repository.RuleWithNames{row(1, "ashish", "calendar", "read", "allow", 0, 1), row(2, "ashish", "calendar", "write", "allow", 2, 3)},
			about: []int64{2}, want: "Until [[2026-11-20T05:30:00Z]] hop will approve Ashish's read requests on calendar for you. " +
				"From [[2026-11-20T06:30:00Z]] to [[2026-11-20T07:30:00Z]] hop will approve Ashish's write requests."},
		{name: "D1 a later day", rules: []*repository.RuleWithNames{row(1, "dana_m", "notes", "read", "allow", 0, 7*24)}, about: []int64{1},
			want: "hop will approve Dana's read requests on notes for you."},
		{name: "00 decision 9: two people from one card, in the card's order (my pick)",
			rules: []*repository.RuleWithNames{row(1, "sara_k", "calendar", "read", "deny", 0, 8), row(2, "dana_m", "calendar", "read", "deny", 0, 8)},
			about: []int64{1, 2},
			want: "hop will refuse Sara's read and write requests on calendar for you. " +
				"hop will refuse Dana's read and write requests on calendar for you."},
		{name: "no display name: the username", rules: []*repository.RuleWithNames{row(1, "kim_t", "notes", "write", "deny", 0, 8)}, about: []int64{1},
			want: "hop will refuse kim_t's write requests on notes for you."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var about []*repository.RuleWithNames
			for _, id := range tc.about {
				about = append(about, tc.rules[slices.IndexFunc(tc.rules, func(r *repository.RuleWithNames) bool { return r.ID == id })])
			}
			now := nov20.Add(time.Duration(tc.now * float64(time.Hour)))
			// List gives the rules newest first; the order must not matter.
			newestFirst := slices.Clone(tc.rules)
			slices.Reverse(newestFirst)
			for _, rules := range [][]*repository.RuleWithNames{newestFirst, tc.rules} {
				got := Done(rules, about, tc.ended, now)
				if got != tc.want {
					t.Errorf("\n got  %s\n want %s", got, tc.want)
				}
				timesAreTokens(t, got)
				// P25 (10-plan.md, "What was settled"): the name, never a pronoun.
				for _, w := range words(got) {
					if slices.Contains([]string{"he", "she", "his", "her", "him"}, w) {
						t.Errorf("%q in %q", w, got)
					}
				}
			}
		})
	}
}
