// Package fakemodel is the fake model of the tests (impl/21-contract.md,
// part 8): with HOP_FAKE_MODEL set, the free-text screen answers from a
// script file, and nothing reaches the network. The rule conversation's part
// of the script ("rules") is read and kept for rules.Model, which the second
// server step builds on it.
package fakemodel

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// Script is the file HOP_FAKE_MODEL names.
type Script struct {
	Rules  []RuleEntry   `json:"rules"`
	Screen []ScreenEntry `json:"screen"`
}

// RuleEntry answers the rule conversation: the first entry whose When occurs
// in the turn's text gives its Replies, one per model call of the turn.
type RuleEntry struct {
	When    string            `json:"when"`
	Replies []json.RawMessage `json:"replies"`
}

// ScreenEntry gives the screen's verdict for a text that holds When.
type ScreenEntry struct {
	When    string `json:"when"`
	Verdict string `json:"verdict"` // attempt | clear
}

// Model answers from a script.
type Model struct {
	Script Script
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
	return &Model{Script: s}, nil
}

// Screen is the first entry of the script's screen whose When occurs in the
// text, case ignored; with none, clear.
func (m *Model) Screen(_ context.Context, text string) (bool, error) {
	low := strings.ToLower(text)
	for _, e := range m.Script.Screen {
		if strings.Contains(low, strings.ToLower(e.When)) {
			return e.Verdict == "attempt", nil
		}
	}
	return false, nil
}
