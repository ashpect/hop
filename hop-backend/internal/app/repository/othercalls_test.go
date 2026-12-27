package repository

import (
	"encoding/json"
	"testing"

	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// The one comparison of a change: which actions make another call, so that
// what was given on them ends. A prompt, words, what comes back and the way a
// JSON is written are not a call.
func TestOtherCalls(t *testing.T) {
	n := func(v int) *int { return &v }
	body := func(s wire.ProposalServer, a wire.ProposalAction) []byte {
		b, _ := json.Marshal(map[string]any{"server": s, "actions": []wire.ProposalAction{a}, "on": []string{"a"}})
		return b
	}
	base := func() (wire.ProposalServer, wire.ProposalAction) {
		return wire.ProposalServer{Kind: "url", URL: "https://mcp.example.com#3f9a1c2b"}, wire.ProposalAction{Name: "a", Prompt: "p", Does: "d", Tool: "t",
			Arguments: json.RawMessage(`{"chat": 9007199254740993, "x": {"b": 1, "a": "{day}"}}`),
			Needs:     wire.Needs{Kind: "params", Params: []wire.Param{{Name: "day", Type: "date"}, {Name: "to", Type: "one_of", Choices: []string{"mom"}}}},
			Limits:    map[string]wire.Limit{"day": {DaysBack: n(0), DaysAhead: n(60)}}, Gives: wire.Gives{Kind: "fields", Fields: []wire.Field{{Name: "f", About: "x"}}}}
	}
	s0, a0 := base()
	for _, c := range []struct {
		name  string
		do    func(*wire.ProposalServer, *wire.ProposalAction)
		other bool
	}{
		{"nothing", func(*wire.ProposalServer, *wire.ProposalAction) {}, false},
		{"key order", func(_ *wire.ProposalServer, a *wire.ProposalAction) {
			a.Arguments = json.RawMessage(`{"x":{"a":"{day}","b":1},"chat":9007199254740993}`)
		}, false},
		{"prompt, words, fields, changes", func(_ *wire.ProposalServer, a *wire.ProposalAction) {
			a.Prompt, a.Does, a.Changes, a.Effect, a.Gives.Fields = "q", "e", true, "z", []wire.Field{{Name: "g", About: "y"}}
		}, false},
		{"another server", func(s *wire.ProposalServer, _ *wire.ProposalAction) {
			*s = wire.ProposalServer{Kind: "connector", Name: "claude.ai WhatsApp"}
		}, true},
		{"another address on the same host", func(s *wire.ProposalServer, _ *wire.ProposalAction) { s.URL = "https://mcp.example.com#00000000" }, true},
		{"the whole address of an older hop", func(s *wire.ProposalServer, _ *wire.ProposalAction) { s.URL = "https://mcp.example.com/mcp?key=k" }, true},
		{"tool", func(_ *wire.ProposalServer, a *wire.ProposalAction) { a.Tool = "u" }, true},
		{"a long id one off", func(_ *wire.ProposalServer, a *wire.ProposalAction) {
			a.Arguments = json.RawMessage(`{"chat": 9007199254740992, "x": {"b": 1, "a": "{day}"}}`)
		}, true},
		{"one more choice", func(_ *wire.ProposalServer, a *wire.ProposalAction) {
			a.Needs.Params[1].Choices = []string{"mom", "boss"}
		}, true},
		{"a wider limit", func(_ *wire.ProposalServer, a *wire.ProposalAction) {
			a.Limits["day"] = wire.Limit{DaysBack: n(0), DaysAhead: n(365)}
		}, true},
		{"a new name", func(_ *wire.ProposalServer, a *wire.ProposalAction) { a.Name = "b" }, true},
	} {
		s1, a1 := base()
		c.do(&s1, &a1)
		if got := OtherCalls(body(s0, a0), body(s1, a1)); (len(got) == 1) != c.other {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	for _, c := range []struct {
		was, now string
		other    bool
	}{
		{"claude.ai Gmail#3f9a1c2b", "claude.ai Gmail#3f9a1c2b", false},
		{"claude.ai Gmail#3f9a1c2b", "claude.ai Gmail#00000000", true},
		{"claude.ai Gmail", "claude.ai Gmail#3f9a1c2b", false}, // drafted before there were marks
		{"claude.ai Gmail#3f9a1c2b", "claude.ai Gmail", false}, // the account could not be read
		{"claude.ai Gmail#3f9a1c2b", "claude.ai Google Drive#3f9a1c2b", true},
		{"claude.ai Gmail", "claude.ai Google Drive#3f9a1c2b", true},
	} {
		in := func(name string) []byte { return body(wire.ProposalServer{Kind: "connector", Name: name}, a0) }
		if got := OtherCalls(in(c.was), in(c.now)); (len(got) == 1) != c.other {
			t.Errorf("%s to %s: %v", c.was, c.now, got)
		}
	}
	if got := OtherCalls(nil, body(s0, a0)); len(got) != 1 {
		t.Errorf("nobody knows what ran before: %v", got)
	}
	old := s0
	old.URL = "https://mcp.example.com/mcp?key=k"
	if got := OtherCalls(body(old, a0), body(old, a0)); got != nil {
		t.Errorf("an older hop, the whole address both times: %v", got)
	}
}
