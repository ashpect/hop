package rules

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/rules/preset"
	"github.com/conscience-ai/netlayer/internal/app/user"
	sentences "github.com/conscience-ai/netlayer/internal/app/words"
)

// Env is what the checks and the card need besides the preset. The caller
// fills it from the login and the conversation; nothing in it comes from the
// model.
type Env struct {
	OwnerWords  []string                         // every message the owner typed in this conversation
	Connections []*repository.ConnectionWithUser // the owner's rows from ConnectionRepository.List; only accepted ones count
	Now         time.Time                        // the server's clock
	Typed       time.Time                        // when the owner's latest message reached the server
	AtAccept    bool                             // the re-check at Accept: a From that has passed is fine
	Resources   []Resource                       // the owner's live resources, read once per turn
	Rules       []*repository.RuleWithNames      // the owner's rules, newest first, read once per turn
	Grants      []*repository.Grant              // the live grants on the owner's resources, read once per turn
	Replaces    int64                            // the saved rule an Edit on it started the conversation from, or 0
}

// Failure is one check that did not pass: which part, why, and the valid
// choices when there are some, so the model can list them to the owner. The
// reason is for the model, not for the owner.
type Failure struct {
	Part    string   `json:"part"` // person | resource | action | time | access | left_over | rule | presets
	Reason  string   `json:"reason"`
	Choices []string `json:"choices,omitempty"`
}

// maxEnd is 2038-01-19 03:14:07 UTC, the last second a TIMESTAMP holds
// (11-data.md, "Known limits"). The database alone is not enough: from the
// year 3001 on FROM_UNIXTIME gives NULL, and an end would be saved as forever.
const maxEnd = 2147483647

// Check is the one list of checks that valid_preset and the combiner both run
// (01-policy-addition.md, "The checks"). A preset with Rule set is a remove
// preset (checkRemove). For an add preset it returns the preset as it will be
// shown and saved: Username filled when exactly one connection matches,
// Resource and Action in the owner's own spelling, Action read when an allow
// left it out (least access), From and Until kept to the minute, and From
// cleared when it counts as empty. The preset passes when there is no
// failure. Every check runs, so one call reports every problem, in the order
// of the note's table.
func Check(p preset.Preset, env Env) (preset.Preset, []Failure) {
	if p.Rule != "" {
		return checkRemove(p, env)
	}
	var fails []Failure
	fail := func(part, reason string, choices ...string) {
		fails = append(fails, Failure{Part: part, Reason: reason, Choices: choices})
	}

	// Person: every word of the name is a word the owner typed, so with two
	// Saras the model cannot pass by picking one. Then exactly one accepted
	// connection matches, compared in the same words: its username, its full
	// display name, or one word of it (12-rule-flow.md). A bare username can be
	// a word of another's display name, so only "@maya" always settles it: as
	// the owner typed it, or as answered reads a bare answer to Hop's question.
	p.Username = ""
	typed := words(strings.Join(env.OwnerWords, " "))
	if nameWords := words(p.Name); len(nameWords) == 0 ||
		slices.ContainsFunc(nameWords, func(w string) bool { return !slices.Contains(typed, w) }) {
		fail("person", fmt.Sprintf("%q is not a name the owner typed", p.Name))
	} else {
		found := matches(p.Name, env.Connections)
		// Edit puts the rule's sentence in the chat box. Its person goes by the
		// name in it too, or a bare name moves the rule to whoever has it now.
		if old := ruleOf(env.Rules, env.Replaces, env.Now); old != nil {
			if name, _, ok := strings.Cut(old.CardSentence, " ("+old.Username+")"); ok && fits(strings.Join(nameWords, " "), "", name) {
				for _, c := range matches("@"+old.Username, env.Connections) {
					if !slices.Contains(found, c) {
						found = append(found, c)
					}
				}
			}
		}
		switch len(found) {
		case 0:
			fail("person", fmt.Sprintf("no connection is named %q", p.Name))
		case 1:
			p.Username = found[0].Username
		default:
			var who, usernames []string
			for _, c := range found {
				who = append(who, label(c))
				usernames = append(usernames, "@"+c.Username)
			}
			fail("person", fmt.Sprintf("several connections match %q: %s. Ask the owner which one, or copy the @username they typed", p.Name, strings.Join(who, ", ")), usernames...)
		}
	}

	// Resource and action. Least access (01, "When something is left out"):
	// an action left out of a deny is every action of the resource; left out
	// of an allow it is read, and on a resource with no read Hop asks which
	// action is meant. An unclear access keeps no action: it fails anyway.
	if r := findResource(env.Resources, p.Resource); r == nil {
		fail("resource", fmt.Sprintf("%q is not one of the owner's resources", p.Resource), similar(env.Resources, p.Resource)...)
	} else {
		p.Resource = r.Name
		switch a := r.find(p.Action); {
		case p.Action == "" && p.Access == "allow" && r.find("read") != nil:
			p.Action = "read"
		case p.Action == "" && p.Access == "allow":
			fail("action", fmt.Sprintf("%s has no read, so an allow must name its action. Ask the owner which one is meant", r.Name), r.actionNames()...)
		case p.Action == "":
		case a == nil:
			fail("action", fmt.Sprintf("%s does not have %q", r.Name, p.Action), r.actionNames()...)
		default:
			p.Action = a.Name
		}
	}

	// Time. From and Until are kept to the minute, as the card and the Done
	// sentence show them, so what is saved is what the owner read (01 line
	// 11). start is when the rule starts at the earliest: Accept, so now, or a
	// later From.
	now, last := utc(env.Now), utc(time.Unix(maxEnd, 0))
	start := env.Now
	if p.From != "" {
		t, err := time.Parse(time.RFC3339, p.From)
		if t = t.Truncate(time.Minute); err == nil {
			p.From = t.Format(time.RFC3339)
		}
		switch {
		case err != nil:
			fail("time", fmt.Sprintf("from %q is not an RFC 3339 moment", p.From))
		case t.Equal(env.Typed.Truncate(time.Minute)):
			p.From = "" // the moment the owner typed counts as empty (01 line 94), to the minute
		case t.Unix() > maxEnd:
			fail("time", fmt.Sprintf("from %s is too far away. The latest moment is %s", utc(t), last))
		case !env.AtAccept && t.Before(env.Now):
			fail("time", fmt.Sprintf("from %s is already past. It is now %s. Leave from empty to start when the owner accepts", utc(t), now))
		case t.After(start):
			start = t
		}
	}
	switch p.Until {
	case "":
		fail("time", `until is empty, so no time was given. Ask the owner "For how long?". Write "forever" only when the owner said always, never or forever`)
	case preset.Forever:
	default:
		t, err := time.Parse(time.RFC3339, p.Until)
		if t = t.Truncate(time.Minute); err == nil {
			p.Until = t.Format(time.RFC3339)
		}
		switch {
		case err != nil:
			fail("time", fmt.Sprintf("until %q is not an RFC 3339 moment or %q", p.Until, preset.Forever))
		case !t.After(env.Now):
			fail("time", fmt.Sprintf("until %s is already past. It is now %s. Ask whether today or tomorrow is meant", utc(t), now))
		case t.Unix() > maxEnd:
			fail("time", fmt.Sprintf("until %s is too far away. The latest end is %s, or %q", utc(t), last, preset.Forever))
		case !t.After(start):
			fail("time", fmt.Sprintf("until %s is not after from %s", utc(t), utc(start)))
		}
	}

	// An unclear value never passes (01 line 101).
	if p.Access != "allow" && p.Access != "deny" {
		fail("access", fmt.Sprintf("access must be allow or deny, not %q. Ask the owner", p.Access), "allow", "deny")
	}

	if left := strings.TrimSpace(p.LeftOver); left != "" {
		fail("left_over", fmt.Sprintf("%q fits no field", left))
	}
	return p, fails
}

// checkRemove passes a remove preset when its rule is the name of an active
// rule of this owner that has not ended (01, "Intents come first"). Only the
// rule counts: the preset comes back as the rule's name and its person's
// username.
func checkRemove(p preset.Preset, env Env) (preset.Preset, []Failure) {
	name := strings.ToLower(strings.TrimSpace(p.Rule))
	if r := ruleNamed(env.Rules, name, env.Now); r != nil {
		return preset.Preset{Rule: name, Username: r.Username}, nil
	}
	return preset.Preset{Rule: name}, []Failure{{Part: "rule",
		Reason: fmt.Sprintf("no active rule of the owner is named %q. Call fetch_rule and copy a name from it", p.Rule)}}
}

// ruleNamed is the owner's active rule with this name that has not ended at
// now, or nil.
func ruleNamed(rules []*repository.RuleWithNames, name string, now time.Time) *repository.RuleWithNames {
	for _, r := range rules {
		if live(r, now) && ruleName(r) == name {
			return r
		}
	}
	return nil
}

// ruleOf is the owner's rule with this id while it still answers: active, not
// ended at now, its resource still there. nil for 0, and for another owner's.
func ruleOf(rules []*repository.RuleWithNames, id int64, now time.Time) *repository.RuleWithNames {
	for _, r := range rules {
		if r.ID == id && live(r, now) {
			return r
		}
	}
	return nil
}

// live is whether a rule still answers: active, not ended at now, and its
// resource still there.
func live(r *repository.RuleWithNames, now time.Time) bool {
	return r.Status == "active" && !r.ResourceGone && (r.EndsAt == nil || r.EndsAt.After(now))
}

// ruleName is a rule's name in English words (01, remove_rule).
func ruleName(r *repository.RuleWithNames) string {
	return sentences.RuleName(r.Username, r.Resource, r.Action, r.Access, r.ID)
}

// matches returns the accepted connections a name fits. A username match is
// one among the others, so a name that is one person's username and a word of
// another's display name names both, and Hop asks (01 line 102). Check's
// person check and the tool check_if_connection both use it, so they never
// disagree.
func matches(name string, conns []*repository.ConnectionWithUser) []*repository.ConnectionWithUser {
	key := strings.Join(words(name), " ")
	if key == "" {
		return nil
	}
	var out []*repository.ConnectionWithUser
	for _, c := range conns {
		if c.Status != db.ConnectionStatusAccepted {
			continue
		}
		if fits(key, c.Username, c.Name) {
			out = append(out, c)
		}
	}
	return out
}

// fits is whether a name, joined from its words, names a person: it is their
// username, their full display name or one word of it (12-rule-flow.md), and
// after an @ their username only.
func fits(key, username, display string) bool {
	if at, ok := strings.CutPrefix(key, "@"); ok {
		return strings.EqualFold(username, at)
	}
	names := words(display)
	return strings.EqualFold(username, key) || strings.Join(names, " ") == key || slices.Contains(names, key)
}

// answered is the owner's text as the name check reads it: when it is nothing
// but a username that the question it answers listed with an @, it is that
// username with the @. Any more words could be a name ("Maya Iyer"), so they
// stay as typed.
func answered(question, text string) string {
	if w := words(text); len(w) == 1 && slices.Contains(words(question), "@"+w[0]) {
		return "@" + w[0]
	}
	return text
}

// label names a connection to the model: the username with its @, and the
// display name through user.DisplayName unless nothing usable is left. A
// display name is chosen by that person, so it could otherwise carry words
// aimed at the model (10-plan.md, step 5).
func label(c *repository.ConnectionWithUser) string {
	if name := user.DisplayName(c.Name); name != "" {
		return "@" + c.Username + " (" + name + ")"
	}
	return "@" + c.Username
}

// apostrophes are the other characters typed for ', as a phone types ’, so
// "D’Souza" is the same word as "D'Souza".
var apostrophes = strings.NewReplacer("’", "'", "‘", "'", "ʼ", "'")

// words splits text into lowercase words. A word may hold letters, marks,
// digits, "_", ".", "-" and apostrophes, so "Sara Khan", sara_k, "D'Souza"
// and "राहुल" are words the owner can type (12-rule-flow.md, "The preset and
// the checks"), and "Don't" never yields the words "don" and "t". A "." or
// apostrophe at either end and a final "'s" are dropped, so "block Sara."
// and "Sara's agent" still name Sara. An @ starts a word and stays on it, so
// "@maya" is never the word "maya".
func words(text string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ReplaceAll(apostrophes.Replace(strings.ToLower(text)), "@", " @"), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsDigit(r) && !strings.ContainsRune("_.-'@", r)
	}) {
		if w = strings.TrimSuffix(strings.Trim(w, ".'"), "'s"); w != "" {
			out = append(out, w)
		}
	}
	return out
}

func utc(t time.Time) string { return t.UTC().Format(time.RFC3339) }
