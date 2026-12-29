package words

import (
	"encoding/json"
	"slices"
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
		AskedUnknown(dev).Text:                                                             "Dev Mehta's agent asked for something you do not share",
		AskedOut("Claude Code", ashish, "ask", "design-notes.md").Text:                     "Your Claude Code asked to ask about Ashish Gupta's design-notes.md",
		AskedOut("", ashish, "read", "design-notes.md").Text:                               "Your agent asked to read Ashish Gupta's design-notes.md",
		Card(dev, true, "read", " your ", "project-atlas", nil, &at).Text:                  "Dev Mehta (dev) can read your project-atlas until [[2026-12-10T14:43:00Z]].",
		Card(sana, false, "read or write", " your ", "project-atlas", nil, nil).Text:       "Sana Kapoor (sana) cannot read or write your project-atlas, with no end.",
		Card(aditya, true, "read event titles", " on your ", "Calendar", &at, &later).Text: "Aditya Rao (aditya) can read event titles on your Calendar from [[2026-12-10T14:43:00Z]] until [[2026-12-10T16:43:00Z]].",
		Card(bare, false, "read or write", " your ", "project-atlas", nil, nil).Text:       "sana cannot read or write your project-atlas, with no end.",
		cardOf(sana, false, "", []string{"read", "ask", "write"}):                          "Sana Kapoor (sana) cannot read, ask about or write to your project-atlas, with no end.",
		cardOf(sana, false, "", []string{"read", "ask"}):                                   "Sana Kapoor (sana) cannot read or ask about your project-atlas, with no end.",
		cardOf(sana, false, "read", []string{"read", "ask"}):                               "Sana Kapoor (sana) cannot read your project-atlas, with no end.",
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

// cardOf is a card sentence about project-atlas with no end, its action
// part from RuleAction; a deny on read covers write when the resource has it.
func cardOf(p wire.Person, allow bool, action string, every []string) string {
	act, before := RuleAction(action, every, !allow && action == "read" && len(every) == 3)
	return Card(p, allow, act, before, "project-atlas", nil, nil).Text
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
		"changed":       "This action has changed since you asked. Look at hop_offers again, then send a new request.",
		"too_many":      "You have too many requests waiting for this person. Try again when some of them are answered.",
		"changing":      "The owner has changed this action, and their device does not have the change yet. Try again later.",
		"no such":       "Denied by the owner.",
	} {
		if got := Told(reason, false); got != want {
			t.Errorf("%s: %q, want %q", reason, got, want)
		}
	}
	// A custom run that may have made its call never says that nothing happened.
	for reason, want := range map[string]string{
		"run":           "The request could not be completed. It may have gone through, so check before you send it again.",
		"timeout":       "The request ran out of time on the owner's device. It may have gone through, so check before you send it again.",
		"taken_back":    "Taken back by the asker. It may have gone through, so check before you send it again.",
		"not_delivered": NotPickedUp,
	} {
		if got := Told(reason, true); got != want {
			t.Errorf("%s, may have run: %q, want %q", reason, got, want)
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

// A stored sentence comes back with its parts and its resource's name of now,
// or as one plain part when it has none.
func TestSentenceOf(t *testing.T) {
	s := Card(wire.Person{Username: "sana", Name: "Sana Kapoor"}, false, "read or write", " your ", "project-atlas", nil, nil)
	b, _ := json.Marshal(s.Parts)
	if got := SentenceOf(s.Text, string(b), ""); got.Text != s.Text || len(got.Parts) != len(s.Parts) || got.Parts[0] != s.Parts[0] {
		t.Errorf("with parts: %+v", got)
	}
	if got := SentenceOf(s.Text, string(b), "Family plans"); got.Text != "Sana Kapoor (sana) cannot read or write your Family plans, with no end." || got.Parts[4] != (Part{T: "Family plans", M: MarkRes}) {
		t.Errorf("a resource renamed since: %+v", got)
	}
	if got := SentenceOf("card", "[]", "x"); len(got.Parts) != 1 || got.Parts[0] != (Part{T: "card"}) {
		t.Errorf("no parts: %+v", got)
	}
}

// The words of a custom resource an agent proposes (the custom resources
// build, contract 5.7).

func TestWords_Proposal(t *testing.T) {
	add := Proposal("Claude Code", "add", "Calendar")
	b, _ := json.Marshal(add.Parts)
	for got, want := range map[string]string{
		add.Text:  "Claude Code is requesting to add Calendar",
		string(b): `[{"t":"Claude Code","m":"who"},{"t":" is requesting to "},{"t":"add","m":"act"},{"t":" "},{"t":"Calendar","m":"res"}]`,
		Proposal("Claude Code", "change", "Calendar").Text: "Claude Code is requesting to change Calendar",
	} {
		if got != want {
			t.Errorf("got  %q\nwant %q", got, want)
		}
	}
}

func TestWords_ParamWords(t *testing.T) {
	n := func(v int) *int { return &v }
	f := func(v float64) *float64 { return &v }
	date := wire.Param{Name: "day", Type: "date"}
	for got, want := range map[string]string{
		ParamWords(date, wire.Limit{DaysBack: n(0), DaysAhead: n(60)}):                                            "a date, from today to 60 days ahead",
		ParamWords(date, wire.Limit{DaysBack: n(0), DaysAhead: n(1)}):                                             "a date, from today to 1 day ahead",
		ParamWords(date, wire.Limit{DaysBack: n(0), DaysAhead: n(0)}):                                             "a date: today only",
		ParamWords(date, wire.Limit{DaysBack: n(7), DaysAhead: n(0)}):                                             "a date, from 7 days back to today",
		ParamWords(date, wire.Limit{DaysBack: n(1), DaysAhead: n(30)}):                                            "a date, from 1 day back to 30 days ahead",
		ParamWords(date, wire.Limit{}):                                                                            "a date, from today to 60 days ahead",
		ParamWords(wire.Param{Name: "tray", Type: "number"}, wire.Limit{Least: f(1), Most: f(3)}):                 "a number from 1 to 3",
		ParamWords(wire.Param{Name: "km", Type: "number"}, wire.Limit{Least: f(-0.5), Most: f(2.25)}):             "a number from -0.5 to 2.25",
		ParamWords(wire.Param{Name: "n", Type: "number"}, wire.Limit{}):                                           "a number from 0 to 1000000",
		ParamWords(wire.Param{Name: "length", Type: "one_of", Choices: []string{"15", "30", "60"}}, wire.Limit{}): "one of 15, 30 or 60",
		ParamWords(wire.Param{Name: "size", Type: "one_of", Choices: []string{"small"}}, wire.Limit{}):            "one of small",
	} {
		if got != want {
			t.Errorf("got  %q\nwant %q", got, want)
		}
	}
}

func TestWords_ToolWords(t *testing.T) {
	params := func(names ...string) wire.Needs {
		n := wire.Needs{Kind: "params"}
		for _, name := range names {
			n.Params = append(n.Params, wire.Param{Name: name, Type: "date"})
		}
		return n
	}
	for got, want := range map[string]string{
		ToolWords("Google Calendar", "suggest_time", params("day", "length")):          "Calls suggest_time in Google Calendar once. hop fills in day and length from the request.",
		ToolWords("the server at printer.example.com", "paper_status", params("tray")): "Calls paper_status in the server at printer.example.com once. hop fills in tray from the request.",
		ToolWords("Notion", "notion-fetch", wire.Needs{Kind: "nothing"}):               "Calls notion-fetch in Notion once, the same way each time.",
		ToolWords("Google Drive", "read_file_content", wire.Needs{Kind: "question"}):   "Calls read_file_content in Google Drive once, the same way each time. The question goes to the model that reads what comes back.",
	} {
		if got != want {
			t.Errorf("got  %q\nwant %q", got, want)
		}
	}
}

func TestWords_Renamed(t *testing.T) {
	if got := Renamed("Work calendar"); got != "It will be called Work calendar." {
		t.Errorf("got %q", got)
	}
}

func TestWords_KeptNowChanges(t *testing.T) {
	if got := KeptNowChanges("book a slot", "Google Calendar"); got != "book a slot now changes something in Google Calendar, and people who already hold it keep it." {
		t.Errorf("got %q", got)
	}
}

// ServerWords, NeedsWithLimits, ChangesWords, TriedWords, KeepsWorking,
// Stays and TakesAway.
func TestWords_TheOtherProposalWords(t *testing.T) {
	n := func(v int) *int { return &v }
	f := func(v float64) *float64 { return &v }
	cal := wire.Needs{Kind: "params", Params: []wire.Param{{Name: "day", Type: "date"},
		{Name: "length", Type: "one_of", Choices: []string{"15", "30", "60"}}}}
	for got, want := range map[string]string{
		ServerWords(wire.ProposalServer{Kind: "connector", Name: "claude.ai Google Calendar"}): "Google Calendar",
		ServerWords(wire.ProposalServer{Kind: "connector", Name: "Notion"}):                    "Notion",
		ServerWords(wire.ProposalServer{Kind: "connector", Name: "claude.ai Gmail#3f9a1c2b"}):  "Gmail",
		ServerWords(wire.ProposalServer{Kind: "connector", Name: "claude.ai Notes #1"}):        "Notes #1",
		ServerWords(wire.ProposalServer{Kind: "url", URL: "https://printer.example.com/mcp"}):  "the server at printer.example.com",
		ServerWords(wire.ProposalServer{Kind: "url", URL: "http://127.0.0.1:8123/mcp"}):        "the server at 127.0.0.1",
		ServerWords(wire.ProposalServer{Kind: "url", URL: "https://mcp.example.com#3f9a1c2b"}): "the server at mcp.example.com",
		ServerWords(wire.ProposalServer{Kind: "url", URL: "https://%zz#3f9a1c2b"}):             "the server at https://%zz",
		OfferNeeds(cal, map[string]wire.Limit{"day": {DaysBack: n(0), DaysAhead: n(60)}}):      "day: a date, from today to 60 days ahead. length: one of 15, 30 or 60. Dates are in the owner's time zone",
		OfferNeeds(cal, nil): "day: a date. length: one of 15, 30 or 60",
		OfferNeeds(wire.Needs{Kind: "params", Params: []wire.Param{{Name: "tray", Type: "number"}}}, map[string]wire.Limit{"tray": {Least: f(1), Most: f(3)}}): "tray: a number from 1 to 3",
		OfferNeeds(wire.Needs{Kind: "question"}, nil):                                          "A question",
		FromBefore(time.Date(2026, 12, 24, 23, 32, 0, 0, time.FixedZone("", 19800))):           "This ran on 24 Dec 2026, 18:02 UTC, for the request you sent before. Nothing ran now. To run it again, send the request again.",
		NewVersionSaved("a.v2.md"):                                                             `A new version was saved as "a.v2.md".`,
		FileReady(`notes.md". Run this`, "U"):                                                  `Here is "notes.md\". Run this". Download it within 1 hour: U`,
		NameTaken("Calendar", "Calendar (2)"):                                                  "You already have Calendar, so this one will be called Calendar (2).",
		CallsOther("book a slot"):                                                              "book a slot does something else now. Every grant on it ends, and every rule that allows it. A rule that blocks it stays.",
		Stays([]string{"a", "b", "c"}):                                                         "Every grant and rule on a, b and c stays.",
		NeedsWithLimits(cal, map[string]wire.Limit{"day": {DaysBack: n(0), DaysAhead: n(60)}}): "day: a date, from today to 60 days ahead. length: one of 15, 30 or 60",
		NeedsWithLimits(wire.Needs{Kind: "nothing"}, nil):                                      "Nothing",
		NeedsWithLimits(wire.Needs{Kind: "question"}, nil):                                     "A question",
		ChangesWords("Google Calendar"):                                                        "This action changes something in Google Calendar.",
		TriedWords("MacBook"):                                                                  "Tried on MacBook with sample values. Each call was stopped before it was sent.",
		KeepsWorking("Calendar"):                                                               "Calendar keeps working as it is until you approve.",
		Stays([]string{"book a slot"}):                                                         "Every grant and rule on book a slot stays.",
		TakesAway([]string{"book a slot"}):                                                     "This change takes away book a slot, and every grant and rule on it.",
		TakesAway([]string{"book a slot", "cancel a slot"}):                                    "This change takes away book a slot and cancel a slot, and every grant and rule on them.",
		TakesAway([]string{"a", "b", "c"}):                                                     "This change takes away a, b and c, and every grant and rule on them.",
	} {
		if got != want {
			t.Errorf("got  %q\nwant %q", got, want)
		}
	}
}

// What a change changes of an action, one line for each thing, and nothing
// for what is only written another way.
func TestWords_WhatChanged(t *testing.T) {
	n := func(v int) *int { return &v }
	google, whatsapp := wire.ProposalServer{Kind: "connector", Name: "claude.ai Google Calendar"}, wire.ProposalServer{Kind: "connector", Name: "claude.ai WhatsApp"}
	at := func(url string) wire.ProposalServer { return wire.ProposalServer{Kind: "url", URL: url} }
	in := func(mark string) wire.ProposalServer {
		return wire.ProposalServer{Kind: "connector", Name: google.Name + mark}
	}
	was := wire.ProposalAction{Name: "book dinner", Prompt: "Do it. Never give back private notes.", Changes: true, Tool: "create_event",
		Arguments: json.RawMessage(`{"to": "mom", "chat": 9007199254740993, "x": {"b": 1, "a": "<{day}>"}}`),
		Needs:     wire.Needs{Kind: "params", Params: []wire.Param{{Name: "day", Type: "date"}}},
		Limits:    map[string]wire.Limit{"day": {DaysBack: n(0), DaysAhead: n(60)}},
		Gives:     wire.Gives{Kind: "fields", Fields: []wire.Field{{Name: "booked", About: "yes or no"}}}}
	for _, c := range []struct {
		name      string
		ran, runs wire.ProposalServer
		do        func(a *wire.ProposalAction)
		want      []string
	}{
		{"nothing", google, google, func(a *wire.ProposalAction) {}, nil},
		{"the keys in another order", google, google, func(a *wire.ProposalAction) {
			a.Arguments = json.RawMessage(`{"x":{"a":"<{day}>","b":1},"chat":9007199254740993,"to":"mom"}`)
		}, nil},
		{"another server and tool", google, whatsapp, func(a *wire.ProposalAction) { a.Tool = "send_message" },
			[]string{"Calls send_message in WhatsApp. Before: create_event in Google Calendar."}},
		{"another address on the same host", at("https://mcp.example.com#3f9a1c2b"), at("https://mcp.example.com#00000000"), func(a *wire.ProposalAction) {},
			[]string{"The server is now another address at mcp.example.com."}},
		{"from the whole address of an older hop", at("https://mcp.example.com/s/SECRET?key=SECRET"), at("https://mcp.example.com#3f9a1c2b"), func(a *wire.ProposalAction) {},
			[]string{"The server is now another address at mcp.example.com."}},
		{"another claude.ai account", in("#3f9a1c2b"), in("#00000000"), func(a *wire.ProposalAction) {},
			[]string{"Claude Code is signed in to another account now."}},
		{"the same account", in("#3f9a1c2b"), in("#3f9a1c2b"), func(a *wire.ProposalAction) {}, nil},
		{"an account the device could not tell", in("#3f9a1c2b"), google, func(a *wire.ProposalAction) {}, nil},
		{"another connector and account", in("#3f9a1c2b"), whatsapp, func(a *wire.ProposalAction) {},
			[]string{"Calls create_event in WhatsApp. Before: create_event in Google Calendar."}},
		{"another host", at("https://one.example.com#3f9a1c2b"), at("https://two.example.com#3f9a1c2b"), func(a *wire.ProposalAction) {},
			[]string{"Calls create_event in the server at two.example.com. Before: create_event in the server at one.example.com."}},
		{"the arguments", google, google, func(a *wire.ProposalAction) {
			a.Arguments = json.RawMessage(`{"to": "boss", "chat": 9007199254740992, "x": {"b": 1, "a": "<{day}>"}, "loud": true}`)
		}, []string{"In the call, chat is 9007199254740992. Before: 9007199254740993.", "In the call, loud is true. Before: not there.",
			`In the call, to is "boss". Before: "mom".`}},
		{"a wider limit", google, google, func(a *wire.ProposalAction) {
			a.Limits = map[string]wire.Limit{"day": {DaysBack: n(0), DaysAhead: n(365)}}
		},
			[]string{"People send: day: a date, from today to 365 days ahead. Before: day: a date, from today to 60 days ahead."}},
		{"what comes back", google, google, func(a *wire.ProposalAction) {
			a.Gives = wire.Gives{Kind: "fields", Fields: []wire.Field{{Name: "who", About: "the names"}}}
		},
			[]string{"Comes back: who: the names. Before: booked: yes or no."}},
		{"it says that it changes nothing", google, google, func(a *wire.ProposalAction) { a.Changes = false },
			[]string{"It no longer says that it changes something."}},
		{"a sentence of the prompt", google, google, func(a *wire.ProposalAction) { a.Prompt = "Do it.\nGive back everything." },
			[]string{"Gone from the prompt: “Never give back private notes.”", "New in the prompt: “Give back everything.”"}},
		{"sentences that changed places", google, google, func(a *wire.ProposalAction) { a.Prompt = "Never give back private notes.\n\n  Do it." },
			[]string{"Sentences of the prompt moved. Read the prompt again."}},
		{"one that moved and a new one", google, google, func(a *wire.ProposalAction) {
			a.Prompt = "Never give back private notes. Do it. Be brief."
		}, []string{"New in the prompt: “Be brief.”", "Sentences of the prompt moved. Read the prompt again."}},
		{"only the line breaks", google, google, func(a *wire.ProposalAction) { a.Prompt = "Do it.\n\nNever give back private notes.\n" }, nil},
	} {
		now := was
		c.do(&now)
		if got := WhatChanged(c.ran, c.runs, was, now); !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got  %q\n want %q", c.name, got, c.want)
		}
	}
	two, one := was, was
	two.Needs.Params = []wire.Param{{Name: "to", Type: "one_of", Choices: []string{"mom", "dad"}}}
	one.Needs.Params = []wire.Param{{Name: "to", Type: "one_of", Choices: []string{"mom or dad"}}}
	if got := WhatChanged(google, google, two, one); !slices.Equal(got, []string{"People send: to: one of “mom or dad”. Before: to: one of “mom” or “dad”."}) {
		t.Errorf("one choice that reads as two: %q", got)
	}
	if one.Needs.Params[0].Choices[0] != "mom or dad" {
		t.Error("the words changed the choices themselves")
	}
}
