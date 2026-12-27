package proposals

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// calendar is the draft of contract 2.2 as the device sends it (5.2).
func calendar() wire.ProposalIn {
	back, ahead := 0, 60
	return wire.ProposalIn{ID: "c2a7f1d4-77a3-4c0b-8f0e-9d0c6b1e2a55", Agent: "Claude Code", Kind: "add", Key: ".custom-5f2c9a1b7e30",
		Name: "Calendar", Server: wire.ProposalServer{Kind: "connector", Name: "claude.ai Google Calendar"},
		Actions: []wire.ProposalAction{{Name: "find a free slot",
			Prompt:  "Find the free times on the day asked that are at least as long as the length asked. Give back only the start and the end of each free time.",
			Changes: false, Tool: "suggest_time",
			Arguments: json.RawMessage(`{"attendeeEmails": ["maya@example.com"], "startTime": "{day}T00:00:00", "endTime": "{day+1}T00:00:00", "durationMinutes": "{length:number}", "preferences": {"pageSize": 8}}`),
			Needs: wire.Needs{Kind: "params", Params: []wire.Param{{Name: "day", Type: "date"},
				{Name: "length", Type: "one_of", Choices: []string{"15", "30", "60"}}}},
			Limits: map[string]wire.Limit{"day": {DaysBack: &back, DaysAhead: &ahead}},
			Gives:  wire.Gives{Kind: "fields", Fields: []wire.Field{{Name: "slots", About: "a list of start and end times"}}}}}}
}

// One case for each line of the table of contract 5.3, and the Calendar
// example passes.
func TestProposalCheck_EachRuleRefuses(t *testing.T) {
	good := calendar()
	if got := Check(&good); got != "" {
		t.Fatalf("the Calendar example: %q", got)
	}
	n := func(v int) *int { return &v }
	f := func(v float64) *float64 { return &v }
	tray := wire.Param{Name: "tray", Type: "number"}
	for _, c := range []struct {
		name   string
		change func(*wire.ProposalIn)
		want   string
	}{
		{"an id in upper case", func(p *wire.ProposalIn) { p.ID = strings.ToUpper(p.ID) }, "id must be a UUID in lower case"},
		{"an id that is no UUID", func(p *wire.ProposalIn) { p.ID = "proposal-1" }, "id must be a UUID in lower case"},
		{"another agent", func(p *wire.ProposalIn) { p.Agent = "Hermes" }, "agent must be Claude Code"},
		{"a kind", func(p *wire.ProposalIn) { p.Kind = "remove" }, "kind must be add or change"},
		{"a connector with a url", func(p *wire.ProposalIn) { p.Server.URL = "https://mcp.example.com" },
			"server: a connector has a name of 1-100 characters; a url server has an http or https url of 1-500 characters"},
		{"a connector with no name", func(p *wire.ProposalIn) { p.Server.Name = "" },
			"server: a connector has a name of 1-100 characters; a url server has an http or https url of 1-500 characters"},
		{"a url server over ftp", func(p *wire.ProposalIn) {
			p.Server = wire.ProposalServer{Kind: "url", URL: "ftp://printer.example.com"}
		},
			"server: a connector has a name of 1-100 characters; a url server has an http or https url of 1-500 characters"},
		{"a url server with a name", func(p *wire.ProposalIn) {
			p.Server = wire.ProposalServer{Kind: "url", URL: "https://printer.example.com/mcp", Name: "Printer"}
		}, "server: a connector has a name of 1-100 characters; a url server has an http or https url of 1-500 characters"},
		{"no actions", func(p *wire.ProposalIn) { p.Actions = nil }, `resource "Calendar": a custom resource has 1 to 20 actions`},
		{"no key", func(p *wire.ProposalIn) { p.Key = " " }, "resource 1: key is required"},
		{"an action name in upper case", func(p *wire.ProposalIn) { p.Actions[0].Name = "Find" },
			`resource "Calendar": action "Find": the name must be 1-64 characters of a-z, 0-9, spaces, ' and -, starting with a letter`},
		{"gives text", func(p *wire.ProposalIn) { p.Actions[0].Gives = wire.Gives{Kind: "text"} }, `action "find a free slot": gives must be fields`},
		{"a question that gives fields", func(p *wire.ProposalIn) { p.Actions[0].Needs = wire.Needs{Kind: "question"} },
			`resource "Calendar": action "find a free slot": an action that takes a question gives text`},
		{"a question with a limit", func(p *wire.ProposalIn) {
			p.Actions[0].Needs, p.Actions[0].Gives = wire.Needs{Kind: "question"}, wire.Gives{Kind: "text"}
		}, `action "find a free slot": limits name a param it does not have`},
		{"a does of 161 characters", func(p *wire.ProposalIn) { p.Actions[0].Does = strings.Repeat("é", 161) },
			`action "find a free slot": does must be one line of at most 160 characters`},
		{"a does of two lines", func(p *wire.ProposalIn) { p.Actions[0].Does = "Returns times.\nAnd titles." },
			`action "find a free slot": does must be one line of at most 160 characters`},
		{"an effect of 101 characters", func(p *wire.ProposalIn) {
			p.Actions[0].Changes, p.Actions[0].Effect = true, strings.Repeat("é", 101)
		}, `action "find a free slot": effect must be one line of at most 100 characters`},
		{"an effect with a control character", func(p *wire.ProposalIn) {
			p.Actions[0].Changes, p.Actions[0].Effect = true, "put events\tin your calendar"
		}, `action "find a free slot": effect must be one line of at most 100 characters`},
		{"an effect of an action that changes nothing", func(p *wire.ProposalIn) { p.Actions[0].Effect = "put events in your calendar" },
			`action "find a free slot": effect goes with changes`},
		{"no prompt", func(p *wire.ProposalIn) { p.Actions[0].Prompt = "" }, `action "find a free slot": the prompt must be 1-2000 characters`},
		{"a prompt of 2001 characters", func(p *wire.ProposalIn) { p.Actions[0].Prompt = strings.Repeat("é", 2001) },
			`action "find a free slot": the prompt must be 1-2000 characters`},
		{"no tool", func(p *wire.ProposalIn) { p.Actions[0].Tool = "" }, `action "find a free slot": the tool must be 1-200 characters`},
		{"arguments that are a list", func(p *wire.ProposalIn) { p.Actions[0].Arguments = json.RawMessage(`[1]`) },
			`action "find a free slot": the arguments must be a JSON object of at most 8192 bytes`},
		{"no arguments", func(p *wire.ProposalIn) { p.Actions[0].Arguments = nil },
			`action "find a free slot": the arguments must be a JSON object of at most 8192 bytes`},
		{"arguments over 8192 bytes", func(p *wire.ProposalIn) {
			p.Actions[0].Arguments = json.RawMessage(`{"day": "{day}", "length": "{length}", "x": "` + strings.Repeat("x", 8192) + `"}`)
		}, `action "find a free slot": the arguments must be a JSON object of at most 8192 bytes`},
		{"a limit of a param it does not have", func(p *wire.ProposalIn) { p.Actions[0].Limits["week"] = wire.Limit{DaysBack: n(0), DaysAhead: n(7)} },
			`action "find a free slot": limits name a param it does not have`},
		{"a date with no limit", func(p *wire.ProposalIn) { p.Actions[0].Limits = nil },
			`action "find a free slot": param "day": a date has days_back and days_ahead from 0 to 3650, and nothing else`},
		{"a date 3651 days ahead", func(p *wire.ProposalIn) { p.Actions[0].Limits["day"] = wire.Limit{DaysBack: n(0), DaysAhead: n(3651)} },
			`action "find a free slot": param "day": a date has days_back and days_ahead from 0 to 3650, and nothing else`},
		{"a date with a least", func(p *wire.ProposalIn) {
			p.Actions[0].Limits["day"] = wire.Limit{DaysBack: n(0), DaysAhead: n(60), Least: f(0)}
		}, `action "find a free slot": param "day": a date has days_back and days_ahead from 0 to 3650, and nothing else`},
		{"a number with its least over its most", func(p *wire.ProposalIn) {
			p.Actions[0].Needs.Params = append(p.Actions[0].Needs.Params, tray)
			p.Actions[0].Limits["tray"] = wire.Limit{Least: f(3), Most: f(1)}
		}, `action "find a free slot": param "tray": a number has least and most, least not more than most, and nothing else`},
		{"a number with no most", func(p *wire.ProposalIn) {
			p.Actions[0].Needs.Params = append(p.Actions[0].Needs.Params, tray)
			p.Actions[0].Limits["tray"] = wire.Limit{Least: f(1)}
		}, `action "find a free slot": param "tray": a number has least and most, least not more than most, and nothing else`},
		{"a one_of with a limit", func(p *wire.ProposalIn) { p.Actions[0].Limits["length"] = wire.Limit{Least: f(15), Most: f(60)} },
			`action "find a free slot": param "length": one_of has no limits`},
	} {
		p := calendar()
		c.change(&p)
		if got := Check(&p); got != c.want {
			t.Errorf("%s:\n got  %q\n want %q", c.name, got, c.want)
		}
	}

	// A question that gives text passes, and so do the longest does and effect.
	ask := calendar()
	ask.Actions = []wire.ProposalAction{{Name: "ask about a file", Prompt: "Answer from the file.", Tool: "read_file_content",
		Does: strings.Repeat("é", 160), Effect: strings.Repeat("é", 100), Changes: true,
		Arguments: json.RawMessage(`{"fileId": "1a2b3c4d5e"}`), Needs: wire.Needs{Kind: "question"}, Gives: wire.Gives{Kind: "text"}}}
	if got := Check(&ask); got != "" {
		t.Errorf("a question: %q", got)
	}

	// The mark of the claude.ai account is not part of the name's length.
	long := calendar()
	long.Server.Name = strings.Repeat("é", 100) + "#3f9a1c2b"
	if got := Check(&long); got != "" {
		t.Errorf("the longest name, with a mark: %q", got)
	}

	// A url server, a number with its limits, and an action that needs
	// nothing pass; the key and the name are trimmed.
	url := calendar()
	url.Name, url.Key = " Office printer ", " .custom-0123456789ab"
	url.Server = wire.ProposalServer{Kind: "url", URL: "https://printer.example.com/mcp"}
	url.Actions = append(url.Actions, wire.ProposalAction{Name: "count pages left", Prompt: "Give back how many pages the tray asked can still print.",
		Tool: "paper_status", Arguments: json.RawMessage(`{"tray": "{tray:number}", "unit": "pages"}`),
		Needs: wire.Needs{Kind: "params", Params: []wire.Param{tray}}, Limits: map[string]wire.Limit{"tray": {Least: f(1), Most: f(3)}},
		Gives: wire.Gives{Kind: "fields", Fields: []wire.Field{{Name: "pages", About: "a whole number"}}}},
		wire.ProposalAction{Name: "say hello", Prompt: "Say hello.", Tool: "hello", Arguments: json.RawMessage(`{}`),
			Needs: wire.Needs{Kind: "nothing"}, Gives: wire.Gives{Kind: "fields", Fields: []wire.Field{{Name: "hello", About: "a word"}}}})
	if got := Check(&url); got != "" || url.Name != "Office printer" || url.Key != ".custom-0123456789ab" {
		t.Errorf("the url server: %q, name %q, key %q", got, url.Name, url.Key)
	}
}
