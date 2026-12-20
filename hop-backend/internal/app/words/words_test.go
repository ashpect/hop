package words

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/wire"
)

var (
	dev    = wire.Person{Username: "dev", Name: "Dev Mehta"}
	sana   = wire.Person{Username: "sana", Name: "Sana Kapoor"}
	aditya = wire.Person{Username: "aditya", Name: "Aditya Rao"}
	priya  = wire.Person{Username: "priya", Name: "Priya Nair"}
	ashish = wire.Person{Username: "ashish", Name: "Ashish Gupta"}
	bare   = wire.Person{Username: "sana"}
)

// Every example of docs/internals.md, part 7, word for word.
func TestTheContractsExamples(t *testing.T) {
	at := time.Date(2026, 12, 10, 14, 43, 0, 0, time.UTC)
	later := at.Add(2 * time.Hour)
	for got, want := range map[string]string{
		Request(dev, "read", "project-atlas", "span", 3600).Text:                           "Dev Mehta's agent is requesting to read project-atlas for 1 hour",
		Request(priya, "get ride status", "Uber", "once", 0).Text:                          "Priya Nair's agent is requesting to get ride status on Uber once",
		Request(ashish, "ask", "client-notes.md", "forever", 0).Text:                       "Ashish Gupta's agent is requesting to ask about client-notes.md forever",
		Open(aditya, "read event titles", "Calendar").Text:                                 "Aditya Rao can read event titles on your Calendar",
		Allowed(false, priya, "get ride status", "Uber").Text:                              "You allowed Priya Nair to get ride status on Uber",
		Allowed(true, aditya, "read event titles", "Calendar").Text:                        "Your rule allowed Aditya Rao to read event titles on Calendar",
		Allowed(false, dev, "read", "project-atlas").Text:                                  "You allowed Dev Mehta to read project-atlas",
		Denied(false, dev, "write", "project-atlas").Text:                                  "You denied Dev Mehta write on project-atlas",
		Denied(true, sana, "read", "project-atlas").Text:                                   "Your rule denied Sana Kapoor read on project-atlas",
		AskedIn(priya, "get ride status", "Uber").Text:                                     "Priya Nair's agent asked to get ride status on your Uber",
		AskedIn(ashish, "ask", "client-notes.md").Text:                                     "Ashish Gupta's agent asked to ask about your client-notes.md",
		AskedOut("Claude Code", ashish, "ask", "design-notes.md").Text:                     "Your Claude Code asked to ask about Ashish Gupta's design-notes.md",
		AskedOut("", ashish, "read", "design-notes.md").Text:                               "Your agent asked to read Ashish Gupta's design-notes.md",
		Card(dev, true, "read", " your ", "project-atlas", nil, &at).Text:                  "Dev Mehta (dev) can read your project-atlas until [[2026-12-10T14:43:00Z]].",
		Card(sana, false, "read or write", " your ", "project-atlas", nil, nil).Text:       "Sana Kapoor (sana) cannot read or write your project-atlas, with no end.",
		Card(aditya, true, "read event titles", " on your ", "Calendar", &at, &later).Text: "Aditya Rao (aditya) can read event titles on your Calendar from [[2026-12-10T14:43:00Z]] until [[2026-12-10T16:43:00Z]].",
		Card(bare, false, "read or write", " your ", "project-atlas", nil, nil).Text:       "sana cannot read or write your project-atlas, with no end.",
		ActionOff("write", "project-atlas"):                                                "Write is off on project-atlas, so nobody can request it yet. Save the rule anyway?",
		GrantEndsNow(ashish, "ask", "client-notes.md", 6*24*time.Hour+time.Hour):           "This rule ends Ashish's grant to ask about client-notes.md now. It had 6 days left.",
		GrantCut(dev, "read", "project-atlas", at):                                         "This rule cuts Dev's grant to read project-atlas to end at [[2026-12-10T14:43:00Z]].",
		ComeAgain(sana):                      "Sana's requests will come to you again.",
		GrantEndedWithIt(aditya, "Calendar"): "Aditya's grant on Calendar ended with it.",
		NeedsWords(wire.Needs{Kind: "params", Params: []wire.Param{{Name: "day", Type: "date"},
			{Name: "length", Type: "one_of", Choices: []string{"15 minutes", "30 minutes", "60 minutes"}}}}): "day: a date. length: one of 15 minutes, 30 minutes or 60 minutes",
		NeedsWords(wire.Needs{Kind: "question"}): "A question",
		GivesWords(wire.Gives{Kind: "fields", Fields: []wire.Field{{Name: "slots", About: "a list of start and end times"}}}): "slots: a list of start and end times",
		GivesWords(wire.Gives{Kind: "file"}):                                                                       "A file, to keep",
		RuleName("sana", "project-atlas", "read", "deny", 7):                                                       "sana-project-atlas-read-deny-7",
		RuleName("sara_k", "Calendar", "", "deny", 12):                                                             "sara_k-calendar-all-deny-12",
		TimeWords("span", 5400) + "|" + AllowWords("span", 604800) + "|" + AllowWords("once", 0):                   "for 90 minutes|7 days|once",
		LeftWords(47*time.Minute) + "|" + LeftWords(23*time.Hour+59*time.Minute) + "|" + LeftWords(10*time.Second): "47 minutes|23 hours|1 minute",
	} {
		if got != want {
			t.Errorf("got  %q\nwant %q", got, want)
		}
	}
}

// What the asker's agent is told, by the reason a request did not go
// through (docs/internals.md, part 2).
func TestTold(t *testing.T) {
	for reason, want := range map[string]string{
		"owner": DeniedByOwner, "rule": DeniedByOwner, "action_off": DeniedByOwner, "gone": DeniedByOwner, "revoked": DeniedByOwner,
		"screen": "The question was refused.", "budget": "No questions left this week.",
		"not_connected": NotConnected, "connection_removed": NotConnected,
		"unreachable": "The owner's device cannot be reached right now.",
		"run":         "The request could not be completed.", "screen_error": "The request could not be completed.",
		"taken_back":    "Taken back by the asker.",
		"timeout":       "The request ran out of time on the owner's device. Nothing was sent.",
		"not_delivered": "The result was not picked up within 24 hours.",
		"no such":       "Denied by the owner.",
	} {
		if got := Told(reason); got != want {
			t.Errorf("%s: %q, want %q", reason, got, want)
		}
	}
}

// An activity item's line, by side, state and basis (3.9).
func TestLine(t *testing.T) {
	for _, c := range []struct{ side, state, basis, want string }{
		{"out", "ran", "", "Your Claude Code asked to read Dev Mehta's project-atlas"},
		{"in", "waiting", "", "Dev Mehta's agent is requesting to read project-atlas for 1 hour"},
		{"in", "ran", "owner", "You allowed Dev Mehta to read project-atlas"},
		{"in", "failed", "owner", "You allowed Dev Mehta to read project-atlas"},
		{"in", "denied", "owner", "You denied Dev Mehta read on project-atlas"},
		{"in", "allowed", "rule", "Your rule allowed Dev Mehta to read project-atlas"},
		{"in", "denied", "rule", "Your rule denied Dev Mehta read on project-atlas"},
		{"in", "ran", "grant", "Dev Mehta's agent asked to read your project-atlas"},
		{"in", "denied", "", "Dev Mehta's agent asked to read your project-atlas"},
		{"in", "lapsed", "", "Dev Mehta's agent asked to read your project-atlas"},
	} {
		if got := Line(c.side, c.state, c.basis, dev, "Claude Code", "read", "project-atlas", "span", 3600).Text; got != c.want {
			t.Errorf("%s %s %s: %q, want %q", c.side, c.state, c.basis, got, c.want)
		}
	}
}

// Stretches writes what the rules answer from now on (docs/internals.md,
// part 7): the contract's two examples, a group with no stretch left, a
// stretch that starts later, a stretch with no end, and a time with no rule
// that is not spoken.
func TestStretches(t *testing.T) {
	now := time.Date(2026, 11, 20, 4, 30, 0, 0, time.UTC) // 10:00 in India
	h := func(n float64) time.Time { return now.Add(time.Duration(n * float64(time.Hour))) }
	dev, ashish := wire.Person{Username: "dev", Name: "Dev Mehta"}, wire.Person{Username: "ashish", Name: "Ashish Gupta"}
	// answers is each action's answer from each cut on, as rules would give it.
	type span struct {
		from    float64
		answers map[string]string
	}
	at := func(spans []span) func(string, time.Time) string {
		return func(action string, t time.Time) string {
			out := ""
			for _, s := range spans {
				if !t.Before(h(s.from)) {
					out = s.answers[action]
				}
			}
			return out
		}
	}
	for _, tc := range []struct {
		name    string
		p       wire.Person
		actions []string
		cuts    []float64
		spans   []span
		want    string
	}{
		{"01 one allow, read: no lead", dev, []string{"read", "ask", "write"}, []float64{0, 24 * 90},
			[]span{{0, map[string]string{"read": "allow"}}, {24 * 90, nil}},
			"hop will approve Dev's read requests on project-atlas for you."},
		{"01 the overlap example", ashish, []string{"read", "write"}, []float64{0, 1, 3},
			[]span{{0, map[string]string{"read": "allow", "write": "deny"}}, {1, map[string]string{"read": "deny", "write": "deny"}}, {3, nil}},
			"Until [[2026-11-20T05:30:00Z]] hop will approve Ashish's read requests on project-atlas for you and refuse Ashish's write requests. " +
				"From [[2026-11-20T05:30:00Z]] to [[2026-11-20T07:30:00Z]] hop will refuse Ashish's read and write requests."},
		{"a group with no stretch left: the requests come to the owner", dev, []string{"read", "ask", "write"}, []float64{0}, nil,
			"Dev's requests will come to you again."},
		{"a rule that starts later", dev, []string{"read", "ask", "write"}, []float64{0, 11, 20},
			[]span{{11, map[string]string{"write": "allow"}}, {20, nil}},
			"From [[2026-11-20T15:30:00Z]] to [[2026-11-21T00:30:00Z]] hop will approve Dev's write requests on project-atlas for you."},
		{"a stretch with no end after one that ends", ashish, []string{"read", "ask", "write"}, []float64{0, 1},
			[]span{{0, map[string]string{"read": "allow", "write": "deny"}}, {1, map[string]string{"read": "deny", "ask": "deny", "write": "deny"}}},
			"Until [[2026-11-20T05:30:00Z]] hop will approve Ashish's read requests on project-atlas for you and refuse Ashish's write requests. " +
				"From [[2026-11-20T05:30:00Z]] on hop will refuse Ashish's read, ask and write requests."},
		{"from now on, with no end", dev, []string{"read", "ask", "write"}, []float64{0},
			[]span{{0, map[string]string{"read": "deny", "write": "deny"}}},
			"hop will refuse Dev's read and write requests on project-atlas for you."},
		{"a time with no rule is not spoken, and neighbours with the same answers merge", dev, []string{"read", "ask", "write"}, []float64{0, 1, 2, 3, 4},
			[]span{{0, map[string]string{"read": "allow"}}, {1, nil}, {2, map[string]string{"read": "deny"}}, {3, map[string]string{"read": "deny"}}, {4, nil}},
			"Until [[2026-11-20T05:30:00Z]] hop will approve Dev's read requests on project-atlas for you. " +
				"From [[2026-11-20T06:30:00Z]] to [[2026-11-20T08:30:00Z]] hop will refuse Dev's read requests."},
	} {
		var cuts []time.Time
		for _, c := range tc.cuts {
			cuts = append(cuts, h(c))
		}
		if got := Stretches(now, tc.p, "project-atlas", tc.actions, cuts, at(tc.spans)); got != tc.want {
			t.Errorf("%s:\n got  %q\n want %q", tc.name, got, tc.want)
		}
	}
}

// A stored sentence comes back with its parts, or as one plain part when it
// has none.
func TestSentenceOf(t *testing.T) {
	s := Card(wire.Person{Username: "sana", Name: "Sana Kapoor"}, false, "read or write", " your ", "project-atlas", nil, nil)
	b, _ := json.Marshal(s.Parts)
	if got := SentenceOf(s.Text, string(b)); got.Text != s.Text || len(got.Parts) != len(s.Parts) || got.Parts[0] != s.Parts[0] {
		t.Errorf("with parts: %+v", got)
	}
	if got := SentenceOf("card", "[]"); len(got.Parts) != 1 || got.Parts[0] != (Part{T: "card"}) {
		t.Errorf("no parts: %+v", got)
	}
}
