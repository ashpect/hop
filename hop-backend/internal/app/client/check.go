package client

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// MaxResources is how many resources one device may register.
const MaxResources = 5000

// FileActions are the three actions of a file or a folder, with what each
// needs and gives (docs/internals.md, part 2). A linked folder, which stays
// where it is on its Mac, has the first two only.
var FileActions = []wire.Action{
	{Name: "read", Needs: wire.Needs{Kind: "nothing"}, Gives: wire.Gives{Kind: "file"}},
	{Name: "ask", Needs: wire.Needs{Kind: "question"}, Gives: wire.Gives{Kind: "text"}},
	{Name: "write", Needs: wire.Needs{Kind: "instruction"}, Gives: wire.Gives{Kind: "version"}},
}

var (
	actionName = regexp.MustCompile(`^[a-z][a-z0-9 '-]{0,63}$`)
	fieldName  = regexp.MustCompile(`^[a-z0-9_]{1,40}$`)
)

// Check checks a device's whole list against the rules of part 2 and
// returns the first problem, or "". It trims names and keys and cuts what
// a resource is to 100 characters, in place.
func Check(list []wire.ClientResource) string {
	if len(list) > MaxResources {
		return fmt.Sprintf("too many resources (at most %d)", MaxResources)
	}
	keys := map[string]bool{}
	for i := range list {
		c := &list[i]
		n := i + 1
		c.Key, c.Name, c.About = strings.TrimSpace(c.Key), strings.TrimSpace(c.Name), strings.TrimSpace(c.About)
		switch {
		case c.Key == "":
			return fmt.Sprintf("resource %d: key is required", n)
		case len(c.Key) > 255:
			return fmt.Sprintf("resource %d: key must be 1-255 characters", n)
		case keys[c.Key]:
			return fmt.Sprintf("resource %d: key %q is used twice", n, c.Key)
		}
		keys[c.Key] = true
		if badName(c.Name, 180) {
			return fmt.Sprintf(`resource %d: name must be 1-180 characters with no "/"`, n)
		}
		if r := []rune(c.About); len(r) > 100 {
			c.About = string(r[:100])
		}
		res := fmt.Sprintf("resource %q: ", c.Name)
		switch c.Kind {
		case "file", "folder":
			names := make([]string, 0, len(c.Actions))
			for _, a := range c.Actions {
				names = append(names, a.Name)
			}
			if slices.Sort(names); !slices.Equal(names, []string{"ask", "read", "write"}) && !slices.Equal(names, []string{"ask", "read"}) {
				return res + "a file or folder has the actions read, ask and write, or read and ask"
			}
			for _, a := range c.Actions {
				want := FileActions[slices.IndexFunc(FileActions, named(a.Name))]
				if a.Needs.Kind != want.Needs.Kind || a.Gives.Kind != want.Gives.Kind || a.Needs.Params != nil || a.Gives.Fields != nil {
					return res + fmt.Sprintf("action %q: must need %s and give %s", a.Name, want.Needs.Kind, want.Gives.Kind)
				}
			}
		case "custom":
			if len(c.Actions) < 1 || len(c.Actions) > 20 {
				return res + "a custom resource has 1 to 20 actions"
			}
			seen := map[string]bool{}
			for _, a := range c.Actions {
				if problem := checkAction(a); problem != "" {
					return res + fmt.Sprintf("action %q: %s", a.Name, problem)
				}
				if seen[a.Name] {
					return res + fmt.Sprintf("action %q: the name is used twice", a.Name)
				}
				seen[a.Name] = true
			}
		default:
			return res + "kind must be file, folder or custom"
		}
	}
	return ""
}

// badName says whether a name is empty, longer than most characters, or holds
// a "/" or a control character.
func badName(s string, most int) bool {
	n := utf8.RuneCountInString(s)
	return n < 1 || n > most || strings.Contains(s, "/") || strings.ContainsFunc(s, unicode.IsControl)
}

func named(name string) func(wire.Action) bool {
	return func(a wire.Action) bool { return a.Name == name }
}

// checkAction checks one custom action: its name, what it needs (a free text
// only as the question of an ask, never as a param) and what it gives.
func checkAction(a wire.Action) string {
	if !actionName.MatchString(a.Name) || strings.Contains(a.Name, "  ") || strings.HasSuffix(a.Name, " ") {
		return "the name must be 1-64 characters of a-z, 0-9, spaces, ' and -, starting with a letter"
	}
	switch a.Needs.Kind {
	case "nothing":
		if a.Needs.Params != nil {
			return "an action that needs nothing has no params"
		}
	case "params":
		if len(a.Needs.Params) < 1 || len(a.Needs.Params) > 8 {
			return "an action has 1 to 8 params"
		}
		names := map[string]bool{}
		for _, p := range a.Needs.Params {
			if !fieldName.MatchString(p.Name) || names[p.Name] {
				return fmt.Sprintf("param %q: a name is 1-40 characters of a-z, 0-9 and _, used once", p.Name)
			}
			names[p.Name] = true
			switch p.Type {
			case "date", "number":
				if p.Choices != nil {
					return fmt.Sprintf("param %q: only one_of has choices", p.Name)
				}
			case "one_of":
				if len(p.Choices) < 1 || len(p.Choices) > 20 {
					return fmt.Sprintf("param %q: one_of has 1 to 20 choices", p.Name)
				}
				for _, c := range p.Choices {
					if l := utf8.RuneCountInString(c); l < 1 || l > 60 || strings.TrimSpace(c) != c {
						return fmt.Sprintf("param %q: a choice is 1-60 characters", p.Name)
					}
				}
			default:
				return fmt.Sprintf("param %q: type must be date, number or one_of", p.Name)
			}
		}
	case "question":
		if a.Needs.Params != nil {
			return "an action that takes a question has no params"
		}
		if a.Gives.Kind != "text" {
			return "an action that takes a question gives text"
		}
	default:
		return "needs must be nothing, params or a question"
	}
	switch a.Gives.Kind {
	case "text", "file":
		if a.Gives.Fields != nil {
			return "only gives fields has fields"
		}
	case "fields":
		if len(a.Gives.Fields) < 1 || len(a.Gives.Fields) > 12 {
			return "gives fields has 1 to 12 fields"
		}
		names := map[string]bool{}
		for _, f := range a.Gives.Fields {
			if l := utf8.RuneCountInString(f.About); !fieldName.MatchString(f.Name) || names[f.Name] || l < 1 || l > 100 {
				return fmt.Sprintf("field %q: a name is 1-40 characters of a-z, 0-9 and _, used once, and about is 1-100 characters", f.Name)
			}
			names[f.Name] = true
		}
	default:
		return "gives must be text, file or fields"
	}
	return ""
}
