// Package fakemodel is the fake model of the tests (docs/internals.md,
// part 8): with HOP_FAKE_MODEL set, the free-text screen and the rule
// conversation answer from a script file, and nothing reaches the network.
package fakemodel

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/rules"
)

// Script is the file HOP_FAKE_MODEL names.
type Script struct {
	Rules  []RuleEntry   `json:"rules"`
	Screen []ScreenEntry `json:"screen"`
}

// RuleEntry answers the rule conversation: the first entry whose When occurs
// in the turn's text gives its Replies, one per model call of the turn.
type RuleEntry struct {
	When    string  `json:"when"`
	Replies []Reply `json:"replies"`
}

// Reply is one model call's answer: a text to the owner, or one tool call
// with an optional text.
type Reply struct {
	Text  string          `json:"text,omitempty"`
	Tool  string          `json:"tool,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`
}

// ScreenEntry gives the screen's verdict for a text that holds When, after
// SleepSeconds, or when its context ends first.
type ScreenEntry struct {
	When         string  `json:"when"`
	Verdict      string  `json:"verdict"` // attempt | clear
	SleepSeconds float64 `json:"sleep_seconds,omitempty"`
}

// Model answers from a script: it is the screen (screen.Screener) and the
// rule conversation's model (rules.Model).
type Model struct {
	Script Script
	Now    func() time.Time // the server's clock, for +<n>m moments
}

// Load reads and checks a script. The server does not start on an error.
func Load(path string) (*Model, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("fakemodel.Load: %w", err)
	}
	var s Script
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("fakemodel.Load: %s: %w", path, err)
	}
	for i, e := range s.Screen {
		if e.Verdict != "attempt" && e.Verdict != "clear" {
			return nil, fmt.Errorf("fakemodel.Load: %s: screen entry %d: verdict must be attempt or clear", path, i+1)
		}
	}
	for i, e := range s.Rules {
		if strings.TrimSpace(e.When) == "" {
			return nil, fmt.Errorf("fakemodel.Load: %s: rules entry %d: when is empty", path, i+1)
		}
		for j, r := range e.Replies {
			text := r.Tool == "" && r.Text != "" && r.Input == nil
			tool := r.Tool != "" && r.Input != nil
			if !text && !tool {
				return nil, fmt.Errorf("fakemodel.Load: %s: rules entry %d, reply %d: give a text, or a tool with its input", path, i+1, j+1)
			}
		}
	}
	return &Model{Script: s, Now: time.Now}, nil
}

// Screen is the first entry of the script's screen whose When occurs in the
// text, case ignored; with none, clear.
func (m *Model) Screen(ctx context.Context, text string) (bool, error) {
	low := strings.ToLower(text)
	for _, e := range m.Script.Screen {
		if strings.Contains(low, strings.ToLower(e.When)) {
			if e.SleepSeconds > 0 {
				select {
				case <-time.After(time.Duration(e.SleepSeconds * float64(time.Second))):
				case <-ctx.Done():
					return false, ctx.Err()
				}
			}
			return e.Verdict == "attempt", nil
		}
	}
	return false, nil
}

// message is one entry of the history in the fake's own JSON: a user
// message of blocks, or an assistant reply with its text and tool calls.
type message struct {
	Role      string     `json:"role"`
	Blocks    []block    `json:"blocks,omitempty"`
	Text      string     `json:"text,omitempty"`
	ToolCalls []toolCall `json:"tool_calls,omitempty"`
}

type block struct {
	ToolUseID string `json:"tool_use_id,omitempty"`
	Text      string `json:"text"`
	IsError   bool   `json:"is_error,omitempty"`
}

type toolCall struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// UserMessage is one user message: the owner's words, a Hop note, or the
// results of the tool calls of one reply.
func (m *Model) UserMessage(blocks []rules.UserBlock) (string, error) {
	msg := message{Role: "user"}
	for _, b := range blocks {
		msg.Blocks = append(msg.Blocks, block{ToolUseID: b.ToolUseID, Text: b.Text, IsError: b.IsError})
	}
	out, err := json.Marshal(msg)
	return string(out), err
}

// Call answers one model call of the rule conversation (docs/internals.md,
// 8.1). The turn's text is the newest user message that has a block without
// a tool use id, its such blocks joined; n is the number of replies after
// it. The first entry of the script whose When occurs in that text, case
// ignored, answers with its Replies[n]; with none, "Sorry, I can't do that
// yet".
func (m *Model) Call(_ context.Context, req rules.ModelRequest) (rules.ModelReply, error) {
	var history []message
	for i, h := range req.History {
		var msg message
		if err := json.Unmarshal([]byte(h), &msg); err != nil {
			return rules.ModelReply{}, fmt.Errorf("fakemodel.Call: history message %d: %w", i, err)
		}
		history = append(history, msg)
	}
	turn, n, calls := "", 0, 0
	for _, msg := range history {
		calls += len(msg.ToolCalls)
		if msg.Role == "assistant" {
			n++
			continue
		}
		var texts []string
		for _, b := range msg.Blocks {
			if b.ToolUseID == "" {
				texts = append(texts, b.Text)
			}
		}
		if texts != nil {
			turn, n = strings.Join(texts, "\n"), 0
		}
	}
	reply := Reply{Text: "Sorry, I can't do that yet"}
	for _, e := range m.Script.Rules {
		if strings.Contains(strings.ToLower(turn), strings.ToLower(e.When)) {
			if n < len(e.Replies) {
				reply = e.Replies[n]
			}
			break
		}
	}

	out := rules.ModelReply{StopReason: "end_turn", Text: reply.Text, Model: "fake"}
	msg := message{Role: "assistant", Text: reply.Text}
	if reply.Tool != "" {
		input, err := m.fill(reply.Input, history)
		if err != nil {
			return rules.ModelReply{}, err
		}
		call := toolCall{ID: fmt.Sprintf("fake-%d", calls+1), Name: reply.Tool, Input: input}
		msg.ToolCalls = []toolCall{call}
		out.StopReason = "tool_use"
		out.ToolCalls = []rules.ToolCall{{ID: call.ID, Name: call.Name, Input: string(input)}}
	}
	b, err := json.Marshal(msg)
	if err != nil {
		return rules.ModelReply{}, err
	}
	out.Message = string(b)
	return out, nil
}

// fill makes a tool input real: every string "+<n>m", "+<n>h" or "+<n>d"
// becomes the clock plus n minutes, hours or days, in RFC 3339 UTC, to the
// minute, and "$fetch_rule.<i>" the name at index i of the newest fetch_rule
// result in the history.
func (m *Model) fill(input json.RawMessage, history []message) (json.RawMessage, error) {
	var v any
	if err := json.Unmarshal(input, &v); err != nil {
		return nil, fmt.Errorf("fakemodel.Call: tool input: %w", err)
	}
	var walk func(v any) any
	walk = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				x[k] = walk(e)
			}
		case []any:
			for i, e := range x {
				x[i] = walk(e)
			}
		case string:
			return m.real(x, history)
		}
		return v
	}
	return json.Marshal(walk(v))
}

func (m *Model) real(s string, history []message) string {
	var n int
	var unit string
	if c, err := fmt.Sscanf(s, "+%d%s", &n, &unit); err == nil && c == 2 && fmt.Sprintf("+%d%s", n, unit) == s {
		if d, ok := map[string]time.Duration{"m": time.Minute, "h": time.Hour, "d": 24 * time.Hour}[unit]; ok {
			return m.Now().Add(time.Duration(n) * d).UTC().Truncate(time.Minute).Format(time.RFC3339)
		}
	}
	var i int
	if c, err := fmt.Sscanf(s, "$fetch_rule.%d", &i); err == nil && c == 1 && fmt.Sprintf("$fetch_rule.%d", i) == s {
		if names := fetched(history); i >= 0 && i < len(names) {
			return names[i]
		}
	}
	return s
}

// fetched is the rule names of the newest fetch_rule result in the history.
func fetched(history []message) []string {
	tools := map[string]string{} // tool use id -> tool name
	for _, msg := range history {
		for _, c := range msg.ToolCalls {
			tools[c.ID] = c.Name
		}
	}
	for i := len(history) - 1; i >= 0; i-- {
		for _, b := range history[i].Blocks {
			if tools[b.ToolUseID] != "fetch_rule" {
				continue
			}
			var res struct {
				Rules []struct {
					Name string `json:"name"`
				} `json:"rules"`
			}
			if json.Unmarshal([]byte(b.Text), &res) != nil {
				return nil
			}
			var names []string
			for _, r := range res.Rules {
				names = append(names, r.Name)
			}
			return names
		}
	}
	return nil
}
