// Package words holds every sentence hop's server writes for an owner or an
// asker (docs/internals.md, part 7). The notes are the source of the words.
package words

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// What the asker's agent is told: 04-grants.md, "What the person asking
// sees", and its open point 4, word for word.
const (
	NotApprovedYet    = "Access request not approved yet."
	DeniedByOwner     = "Denied by the owner."
	NotConnected      = "You are not connected to this person."
	QuestionRefused   = "The question was refused."
	NoQuestionsLeft   = "No questions left this week."
	DeviceUnreachable = "The owner's device cannot be reached right now."
	CouldNotComplete  = "The request could not be completed."
)

// Not in the notes: proposed in proposed-note-edits.md.
const (
	StillRunning    = "The request is still running. Send the same request again to get the result."
	TooManyRequests = "You have sent too many requests in the last 24 hours. Try again later."
	TooManyWaiting  = "You have too many requests waiting for this person. Try again when some of them are answered."
	ActionChanged   = "This action has changed since you asked. Look at hop_offers again, then send a new request."
	ActionChanging  = "The owner has changed this action, and their device does not have the change yet. Try again later."
	// NoWordsBack is said of a run whose every field came back empty. It may
	// have changed something, or not: only that it ran is known.
	NoWordsBack = "It ran on the owner's device, and gave back no words. Sending it again would run it again."
)

// The request's limits and the asker's take back: drafts of the build, in
// proposed-note-edits.md.
const (
	TakenBack       = "Taken back by the asker."
	RanOutOfTime    = "The request ran out of time on the owner's device. Nothing was sent."
	NotPickedUp     = "The result was not picked up within 24 hours."
	NoAnswerInTime  = "The owner did not answer in time. Nothing was shared."
	WaitingForTurn  = "Allowed. Waiting for its turn on the owner's device."
	RunningOnDevice = "Allowed. Running on the owner's device."
	WasTakenBack    = "The request was taken back."
	MayHaveRun      = "It may have gone through, so check before you send it again."
)

// NewVersionSaved is the asker's result of a write (02-resources.md, open
// point 7). The name is the owner's text, so it is in quotes it cannot close.
func NewVersionSaved(name string) string {
	return fmt.Sprintf("A new version was saved as %q.", name)
}

// FromBefore is said with a result that waited for the asker: it answers the
// request sent before, and this call ran nothing.
func FromBefore(ran time.Time) string {
	return "This ran on " + ran.UTC().Format("2 Jan 2006, 15:04 UTC") + ", for the request you sent before. Nothing ran now. To run it again, send the request again."
}

// FileReady is the asker's result of a read: one link that works for an hour.
func FileReady(name, url string) string {
	return fmt.Sprintf("Here is %q. Download it within 1 hour: %s", name, url)
}

// Told is the sentence for a request that did not go through, by its reason
// (docs/internals.md, part 2). mayHaveRun is requests.may_have_run, a custom
// run that may have made its call: then it never says that nothing was sent.
func Told(reason string, mayHaveRun bool) string {
	if mayHaveRun {
		switch reason {
		case "run", "timeout", "taken_back":
			return strings.TrimSuffix(Told(reason, false), " Nothing was sent.") + " " + MayHaveRun
		}
	}
	switch reason {
	case "screen":
		return QuestionRefused
	case "budget":
		return NoQuestionsLeft
	case "not_connected", "connection_removed":
		return NotConnected
	case "too_many":
		return TooManyWaiting
	case "unreachable":
		return DeviceUnreachable
	case "run", "screen_error":
		return CouldNotComplete
	case "taken_back":
		return TakenBack
	case "timeout":
		return RanOutOfTime
	case "not_delivered":
		return NotPickedUp
	case "changed":
		return ActionChanged
	case "changing":
		return ActionChanging
	}
	return DeniedByOwner // owner, rule, action_off, gone, revoked
}

// The rule conversation's own lines.
const (
	GiveUp     = "I could not understand the policy, sorry" // 01, "The flow", step 5
	CannotYet  = "Sorry, I can't do that yet"               // 01, decision 8: said by the model, held in its prompt
	TurnFailed = "Something went wrong on my side. Please try again."
	OnlyRules  = "I can only help with access rules."
)

// Marks for the parts of a sentence (hop-design.md 5.2).
const (
	MarkWho  = "who"
	MarkAct  = "act"
	MarkRes  = "res"
	MarkTime = "time"
	MarkRule = "rule" // "Your rule": a link to the rule
)

// Part is a piece of a sentence. M is empty for joining words.
type Part struct {
	T string `json:"t"`
	M string `json:"m,omitempty"`
}

// Sentence is a sentence with its parts. Text is the parts joined.
type Sentence struct {
	Text  string `json:"text"`
	Parts []Part `json:"parts"`
}

func plain(t string) Part   { return Part{T: t} }
func mark(m, t string) Part { return Part{T: t, M: m} }
func join(ps ...Part) Sentence {
	var b strings.Builder
	for _, p := range ps {
		b.WriteString(p.T)
	}
	return Sentence{Text: b.String(), Parts: ps}
}

// Joiner is the word between an action and a resource: "read project-atlas",
// "ask about client-notes.md", "write to project-atlas", "get ride status on Uber".
func Joiner(action string) string {
	switch action {
	case "read":
		return ""
	case "ask":
		return "about"
	case "write":
		return "to"
	}
	return "on"
}

// ActPhrase is the action with its joiner: "read", "ask about", "write to",
// "get ride status on".
func ActPhrase(action string) string {
	if j := Joiner(action); j != "" {
		return action + " " + j
	}
	return action
}

// between is what stands between the action and the resource, with spaces.
func between(action, your string) string {
	if j := Joiner(action); j != "" {
		return " " + j + " " + your
	}
	return " " + your
}

// Name is how a sentence names a person: the display name, or the username.
func Name(p wire.Person) string {
	if p.Name != "" {
		return p.Name
	}
	return p.Username
}

// First is the first word of the display name, or the username.
func First(p wire.Person) string {
	if f := strings.Fields(p.Name); len(f) > 0 {
		return f[0]
	}
	return p.Username
}

// plural is "1 hour" or "2 hours".
func plural(n int64, unit string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", unit)
	}
	return fmt.Sprintf("%d %ss", n, unit)
}

// SpanWords is a span the asker named: days when it is whole days, else hours
// when whole hours, else minutes. "1 hour", "90 minutes", "7 days".
func SpanWords(seconds int64) string {
	switch {
	case seconds%86400 == 0:
		return plural(seconds/86400, "day")
	case seconds%3600 == 0:
		return plural(seconds/3600, "hour")
	}
	return plural(seconds/60, "minute")
}

// TimeWords is the end of a request sentence: "for 1 hour", "once", "forever".
func TimeWords(period string, seconds int64) string {
	if period == "span" {
		return "for " + SpanWords(seconds)
	}
	return period
}

// AllowWords is what the Allow button carries: "1 hour", "once", "forever".
func AllowWords(period string, seconds int64) string {
	if period == "span" {
		return SpanWords(seconds)
	}
	return period
}

// LeftWords is time left, rounded down: "6 days", "23 hours", "47 minutes".
func LeftWords(d time.Duration) string {
	switch {
	case d >= 24*time.Hour:
		return plural(int64(d/(24*time.Hour)), "day")
	case d >= time.Hour:
		return plural(int64(d/time.Hour), "hour")
	}
	return plural(max(int64(d/time.Minute), 1), "minute")
}

// Token is a moment inside a sentence, shown by the app in the viewer's time.
func Token(t time.Time) string { return "[[" + t.UTC().Format(time.RFC3339) + "]]" }

// Request is the owner's request card (04, "What the owner is asked"):
// "Dev Mehta's agent is requesting to read project-atlas for 1 hour".
func Request(asker wire.Person, action, resource, period string, seconds int64) Sentence {
	ps := []Part{mark(MarkWho, Name(asker)), plain("'s agent is requesting to "),
		mark(MarkAct, action), plain(between(action, "")), mark(MarkRes, resource)}
	if period == "span" {
		ps = append(ps, plain(" for "), mark(MarkTime, SpanWords(seconds)))
	} else {
		ps = append(ps, plain(" "), mark(MarkTime, period))
	}
	return join(ps...)
}

// Open is a live grant (hop-design.md 3.1): "Aditya Rao can read event titles on your Calendar".
func Open(holder wire.Person, action, resource string) Sentence {
	return join(mark(MarkWho, Name(holder)), plain(" can "), mark(MarkAct, action),
		plain(between(action, "your ")), mark(MarkRes, resource))
}

// Allowed is "You allowed Priya Nair to get ride status on Uber", or with
// byRule "Your rule allowed Aditya Rao to read event titles on Calendar" (04).
func Allowed(byRule bool, asker wire.Person, action, resource string) Sentence {
	ps := []Part{plain("You allowed ")}
	if byRule {
		ps = []Part{mark(MarkRule, "Your rule"), plain(" allowed ")}
	}
	return join(append(ps, mark(MarkWho, Name(asker)), plain(" to "), mark(MarkAct, action),
		plain(between(action, "")), mark(MarkRes, resource))...)
}

// Denied is "You denied Dev Mehta write on project-atlas", or with byRule
// "Your rule denied Sana Kapoor read on project-atlas" (decision 20).
func Denied(byRule bool, asker wire.Person, action, resource string) Sentence {
	ps := []Part{plain("You denied ")}
	if byRule {
		ps = []Part{mark(MarkRule, "Your rule"), plain(" denied ")}
	}
	return join(append(ps, mark(MarkWho, Name(asker)), plain(" "), mark(MarkAct, action),
		plain(" on "), mark(MarkRes, resource))...)
}

// AskedIn is a request of someone else that no decision line covers:
// "Priya Nair's agent asked to get ride status on your Uber".
func AskedIn(asker wire.Person, action, resource string) Sentence {
	return join(mark(MarkWho, Name(asker)), plain("'s agent asked to "), mark(MarkAct, action),
		plain(between(action, "your ")), mark(MarkRes, resource))
}

// NotShared stands for a resource or an action the owner does not have.
const NotShared = "something you do not share"

// AskedUnknown is a request of someone else that named nothing the owner
// has. The asker's own words are not repeated: they would read as hop's.
func AskedUnknown(asker wire.Person) Sentence {
	return join(mark(MarkWho, Name(asker)), plain("'s agent asked for "+NotShared))
}

// AskedOut is a request of the owner's own agent: "Your Claude Code asked to
// ask about Ashish Gupta's design-notes.md". agent "" reads "Your agent".
func AskedOut(agent string, owner wire.Person, action, resource string) Sentence {
	if agent == "" {
		agent = "agent"
	}
	return join(plain("Your "+agent+" asked to "), mark(MarkAct, action), plain(between(action, "")),
		mark(MarkWho, Name(owner)), plain("'s "), mark(MarkRes, resource))
}

// Line picks an activity item's line (docs/internals.md, 3.9):
//   side out:                                      AskedOut
//   waiting:                                       Request
//   basis owner, state allowed, ran or failed:     Allowed(false)
//   basis owner, state denied:                     Denied(false)
//   basis rule, state allowed, ran or failed:      Allowed(true)
//   basis rule, state denied:                      Denied(true)
//   anything else:                                 AskedIn

// RuleAction is the action part of a rule sentence and what follows it
// before the resource:
//
//	allow read                     -> "read", " your "
//	deny read on a resource with write, unless the same card allows write
//	for all of the block's time    -> "read or write", " your "
//	ask                            -> "ask", " about your "
//	write                          -> "write", " to your "
//	a custom action A              -> "A", " on your "
//	every action (no action), file or folder -> "read, ask about or write", " to your "
//	every action, linked folder    -> "read or ask about", " your "
//	every action, custom           -> "a1, a2 or a3", " on your " (the actions in order)
//
// every is the resource's actions in order; denyReadCoversWrite is true for a
// deny on read when the resource has write and the card does not also allow
// write for all of the block's time.
func RuleAction(action string, every []string, denyReadCoversWrite bool) (act, before string) {
	if action == "" {
		if slices.Equal(every, []string{"read", "ask", "write"}) {
			return "read, ask about or write", " to your "
		}
		if slices.Equal(every, []string{"read", "ask"}) {
			return "read or ask about", " your "
		}
		return listWith(every, " or "), " on your "
	}
	if action == "read" && denyReadCoversWrite {
		return "read or write", " your "
	}
	return action, between(action, "your ")
}

// Card is the combiner's fixed sentence (01-policy-addition.md, "The card's
// wording"), the order: the name and username, can or cannot, the action,
// the resource, the end. until is nil for forever; from is nil when the rule
// starts at Accept.
//
//	"Dev Mehta (dev) can read your project-atlas until [[t]]."
//	"Sana Kapoor (sana) cannot read or write your project-atlas, with no end."
//	"Aditya Rao (aditya) can read event titles on your Calendar from [[t1]] until [[t2]]."
//	"Ashish Gupta (ashish) can find a free slot on your Calendar from [[t1]], with no end."
//
// With no display name: "sana cannot read or write your project-atlas, with no end."
func Card(p wire.Person, allow bool, act, before, resource string, from, until *time.Time) Sentence {
	ps := []Part{mark(MarkWho, Name(p))}
	verb := " cannot "
	if allow {
		verb = " can "
	}
	if p.Name != "" {
		ps = append(ps, plain(" ("+p.Username+")"+verb))
	} else {
		ps = append(ps, plain(verb))
	}
	ps = append(ps, mark(MarkAct, act), plain(before), mark(MarkRes, resource))
	if from != nil {
		ps = append(ps, plain(" from "), mark(MarkTime, Token(*from)))
	}
	if until != nil {
		ps = append(ps, plain(" until "), mark(MarkTime, Token(*until)), plain("."))
	} else {
		ps = append(ps, plain(", with "), mark(MarkTime, "no end"), plain("."))
	}
	return join(ps...)
}

// ActionOff is said before the card when a rule names an action that is off
// (01, "The checks"): "Write is off on project-atlas, so nobody can request
// it yet. Save the rule anyway?"
func ActionOff(action, resource string) string {
	return upperFirst(action) + " is off on " + resource + ", so nobody can request it yet. Save the rule anyway?"
}

// Card notes of a new deny rule (decision 12, 04 "Rules and grants that
// already exist"), one for each live grant it covers.
func GrantEndsNow(holder wire.Person, action, resource string, left time.Duration) string {
	return "This rule ends " + First(holder) + "'s grant to " + ActPhrase(action) + " " + resource + " now. It had " + LeftWords(left) + " left."
}
func GrantEndsNowNoEnd(holder wire.Person, action, resource string) string {
	return "This rule ends " + First(holder) + "'s grant to " + ActPhrase(action) + " " + resource + " now. It had no end."
}
func GrantCut(holder wire.Person, action, resource string, at time.Time) string {
	return "This rule cuts " + First(holder) + "'s grant to " + ActPhrase(action) + " " + resource + " to end at " + Token(at) + "."
}

// Overrides is a card note when the new rule changes what an older rule with
// the other access answers (decision 16, 01 "When rules overlap"):
// "Until [[t]] this rule answers, not your rule that blocks Ashish until [[t2]]."
// lead is OverlapLead of the overlap; olderUntil nil is no end.
func Overrides(lead string, olderAllows bool, p wire.Person, olderUntil *time.Time) string {
	verb := "blocks"
	if olderAllows {
		verb = "allows"
	}
	end := "with no end"
	if olderUntil != nil {
		end = "until " + Token(*olderUntil)
	}
	return lead + "this rule answers, not your rule that " + verb + " " + First(p) + " " + end + "."
}

// OverlapLead is where the overlap is: "Until [[e]] ", "From now on ",
// "From [[s]] to [[e]] ", "From [[s]] on ". start not after now counts as now;
// end nil is no end.
func OverlapLead(now, start time.Time, end *time.Time) string {
	switch {
	case !start.After(now) && end != nil:
		return "Until " + Token(*end) + " "
	case !start.After(now):
		return "From now on "
	case end != nil:
		return "From " + Token(start) + " to " + Token(*end) + " "
	}
	return "From " + Token(start) + " on "
}

// Notes of a remove card and the line after a revoke (01, "Intents come first";
// 04, "Revoking").
func GrantEndsWithIt(p wire.Person, resource string) string {
	return First(p) + "'s grant on " + resource + " ends with it."
}
func GrantEndedWithIt(p wire.Person, resource string) string {
	return First(p) + "'s grant on " + resource + " ended with it."
}
func ComeAgain(p wire.Person) string { return First(p) + "'s requests will come to you again." }
func OlderAnswersAgain(sentence string) string {
	return "This older rule answers again: " + sentence
}

// Replaces is the first note of a card made from Edit on a saved rule (04
// open point 5): Accept also revokes that rule.
func Replaces(sentence string) string { return "This replaces your rule: " + sentence }

// What the rules answer from now on, after Accept and after a revoke
// (01, "After Accept"). For each person and resource the change touched:
//
//  1. cuts = now, and every start and end after now of that person's active
//     rules on that resource; sorted, equal moments once.
//  2. Each cut starts a stretch to the next cut (the last has no end). For
//     every action of the resource, in the resource's order, the answer at
//     the stretch's start is the newest active rule that covers it (the
//     answer query of part 5.4, in Go: repository.AnswerAt): allow, deny or
//     none. Neighbouring stretches with the same answers merge. Stretches
//     where every action has none are left out.
//  3. A stretch is one sentence: Lead + "hop will " + clauses joined with
//     " and " + ".". Lead is "" when the group has exactly one stretch and it
//     starts now; otherwise OverlapLead of the stretch. A clause names the
//     actions with the same answer, in order, joined as "read", "read and
//     write", "read, ask and write": the first clause of the group is
//     Verb + " " + First + "'s " + actions + " requests on " + resource +
//     " for you", the later ones Verb + " " + First + "'s " + actions +
//     " requests". Verb is "approve" for allow and "refuse" for deny.
//  4. A group with no stretch left: ComeAgain.
//
// Examples:
//   "hop will approve Dev's read requests on project-atlas for you."
//   "Until [[11:00]] hop will approve Ashish's read requests on calendar for you
//    and refuse Ashish's write requests. From [[11:00]] to [[13:00]] hop will
//    refuse Ashish's read and write requests."
//
// The done message after Accept is the groups' sentences joined with " ".
// The line after a revoke is GrantEndedWithIt (when the rule's grant was
// live) followed by the groups' sentences, joined with " ". The server
// builder writes this as Stretches, with listWith(actions, " and ") for the
// actions of a clause.

// NeedsWords describes what an action needs (02, "What other people see"):
// "Nothing", "A question", "An instruction",
// "day: a date. length: one of 15 minutes, 30 minutes or 60 minutes".
func NeedsWords(n wire.Needs) string {
	switch n.Kind {
	case "question":
		return "A question"
	case "instruction":
		return "An instruction"
	case "params":
		var out []string
		for _, p := range n.Params {
			w := "a date"
			switch p.Type {
			case "number":
				w = "a number"
			case "one_of":
				w = "one of " + listWith(p.Choices, " or ")
			}
			out = append(out, p.Name+": "+w)
		}
		return strings.Join(out, ". ")
	}
	return "Nothing"
}

// GivesWords describes what an action gives back: "An answer in text",
// "A file, to keep", "A new version is saved",
// "slots: a list of start and end times".
func GivesWords(g wire.Gives) string {
	switch g.Kind {
	case "file":
		return "A file, to keep"
	case "version":
		return "A new version is saved"
	case "fields":
		var out []string
		for _, f := range g.Fields {
			out = append(out, f.Name+": "+f.About)
		}
		return strings.Join(out, ". ")
	}
	return "An answer in text"
}

// listWith joins "a", "a or b", "a, b or c" (last " or "), or with " and ".
func listWith(xs []string, last string) string {
	if len(xs) < 2 {
		return strings.Join(xs, "")
	}
	return strings.Join(xs[:len(xs)-1], ", ") + last + xs[len(xs)-1]
}

// FileActionWords are the lines of a file's actions on its page (hop-design.md
// 6.3; the Ask line is the build's own). The app holds them.
//   read  "Hands over the file itself, to keep."
//   ask   "Sends back only an answer. Each person has a weekly budget of questions."
//   write "Saves a new version. Yours is never touched."

// RuleName is a rule's name in English words (01, remove_rule):
// "sana-project-atlas-read-deny-7". action "" is "all".
func RuleName(username, resource, action, access string, id int64) string {
	if action == "" {
		action = "all"
	}
	return fmt.Sprintf("%s-%s-%s-%s-%d", slug(username), slug(resource), slug(action), access, id)
}

func slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_' {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
		} else {
			dash = true
		}
	}
	if b.Len() == 0 {
		return "item" // a name with no letter a-z or digit, such as one in another script
	}
	return b.String()
}

func upperFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}
