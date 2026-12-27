// Package proposals serves the custom resources an agent on a device drafts
// (the custom resources build, contract part 5): the device sends a draft and
// asks how it was answered; the owner reads it and approves or denies it on
// any device or the web. Approving touches no resource: the device registers
// its own stored draft.
package proposals

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/conscience-ai/netlayer/internal/app/client"
	"github.com/conscience-ai/netlayer/internal/app/wire"
	"github.com/conscience-ai/netlayer/internal/app/words"
)

var uuidRule = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Check returns the first problem of a proposal, or "" (contract 5.3). Like
// client.Check it trims the key and the name in place.
func Check(in *wire.ProposalIn) string {
	switch {
	case !uuidRule.MatchString(in.ID):
		return "id must be a UUID in lower case"
	case in.Agent != "Claude Code":
		return "agent must be Claude Code"
	case in.Kind != "add" && in.Kind != "change":
		return "kind must be add or change"
	}
	s := in.Server
	name, _ := words.CutMark(s.Name)
	connector := s.Kind == "connector" && between(name, 1, 100) && s.URL == ""
	byURL := s.Kind == "url" && between(s.URL, 1, 500) && s.Name == "" &&
		(strings.HasPrefix(s.URL, "https://") || strings.HasPrefix(s.URL, "http://"))
	if !connector && !byURL {
		return "server: a connector has a name of 1-100 characters; a url server has an http or https url of 1-500 characters"
	}
	res := wire.ClientResource{Key: in.Key, Name: in.Name, Kind: "custom", About: "Set up by Claude Code"}
	for _, a := range in.Actions {
		res.Actions = append(res.Actions, wire.Action{Name: a.Name, Needs: a.Needs, Gives: a.Gives})
	}
	list := []wire.ClientResource{res}
	if problem := client.Check(list); problem != "" {
		return problem
	}
	in.Key, in.Name = list[0].Key, list[0].Name
	for _, a := range in.Actions {
		if problem := checkAction(a); problem != "" {
			return fmt.Sprintf("action %q: %s", a.Name, problem)
		}
	}
	return ""
}

// checkAction checks what the server keeps of an action beyond client.Check.
func checkAction(a wire.ProposalAction) string {
	if a.Gives.Kind != "fields" && a.Needs.Kind != "question" { // a question gives text: client.Check
		return "gives must be fields"
	}
	if !between(a.Prompt, 1, 2000) {
		return "the prompt must be 1-2000 characters"
	}
	if !line(a.Does, 160) {
		return "does must be one line of at most 160 characters"
	}
	if !line(a.Effect, 100) {
		return "effect must be one line of at most 100 characters"
	}
	if a.Effect != "" && !a.Changes {
		return "effect goes with changes"
	}
	if !between(a.Tool, 1, 200) {
		return "the tool must be 1-200 characters"
	}
	var args map[string]json.RawMessage
	if len(a.Arguments) > 8192 || json.Unmarshal(a.Arguments, &args) != nil || args == nil {
		return "the arguments must be a JSON object of at most 8192 bytes"
	}
	params := map[string]wire.Param{}
	for _, p := range a.Needs.Params {
		params[p.Name] = p
	}
	for name := range a.Limits {
		if _, ok := params[name]; !ok {
			return "limits name a param it does not have"
		}
	}
	for _, p := range a.Needs.Params {
		l, ok := a.Limits[p.Name]
		switch p.Type {
		case "date":
			if !ok || !days(l.DaysBack) || !days(l.DaysAhead) || l.Least != nil || l.Most != nil {
				return fmt.Sprintf("param %q: a date has days_back and days_ahead from 0 to 3650, and nothing else", p.Name)
			}
		case "number":
			if !ok || l.Least == nil || l.Most == nil || *l.Least > *l.Most || l.DaysBack != nil || l.DaysAhead != nil {
				return fmt.Sprintf("param %q: a number has least and most, least not more than most, and nothing else", p.Name)
			}
		default:
			if ok {
				return fmt.Sprintf("param %q: one_of has no limits", p.Name)
			}
		}
	}
	return ""
}

// between reports whether s has from lo to hi characters.
func between(s string, lo, hi int) bool {
	n := utf8.RuneCountInString(s)
	return n >= lo && n <= hi
}

// line reports whether s has at most hi characters and no control character.
func line(s string, hi int) bool {
	return between(s, 0, hi) && !strings.ContainsFunc(s, unicode.IsControl)
}

func days(n *int) bool { return n != nil && *n >= 0 && *n <= 3650 }
