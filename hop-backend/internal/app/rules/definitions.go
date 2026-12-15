package rules

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/conscience-ai/netlayer/internal/app/repository"
	sentences "github.com/conscience-ai/netlayer/internal/app/words"
)

// The definitions file (01-policy-addition.md, "Words used here"): the
// actions of a file or a folder, and the intents. The system prompt reads it;
// the checks and the tools read the owner's own resources (Env.Resources).

// Action is one action of a resource: its name, what it does, and its
// switch.
type Action struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	On          bool   `json:"on"`
}

// Resource is one of the owner's live resources as the rule conversation
// sees it: its name and its actions, in order. ID is the server's, and never
// goes to the model.
type Resource struct {
	ID      string   `json:"-"`
	Name    string   `json:"name"`
	Actions []Action `json:"actions"`
}

// FileActions are the three actions of a file or a folder in the hop folder,
// with what each does (02-resources.md, "Actions"; the words of the
// resource's page).
var FileActions = []Action{
	{Name: "read", Description: "Hands over the file itself, to keep."},
	{Name: "ask", Description: "Sends back only an answer. Each person has a weekly budget of questions."},
	{Name: "write", Description: "Saves a new version. Yours is never touched."},
}

// ResourcesOf is the owner's live resources for one turn of the
// conversation. A custom action is described by what it needs and gives:
// "Needs day: a date. Gives slots: a list of start and end times."
func ResourcesOf(list []*repository.Resource) []Resource {
	out := []Resource{}
	for _, x := range list {
		r := Resource{ID: x.ID, Name: x.Name}
		for _, a := range x.Actions {
			desc := "Needs " + lowerFirst(sentences.NeedsWords(a.Needs)) + ". Gives " + lowerFirst(sentences.GivesWords(a.Gives)) + "."
			if x.Kind != "custom" {
				for _, f := range FileActions {
					if f.Name == a.Name {
						desc = f.Description
					}
				}
			}
			r.Actions = append(r.Actions, Action{Name: a.Name, Description: desc, On: a.On})
		}
		out = append(out, r)
	}
	return out
}

func lowerFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToLower(r)) + s[n:]
}

// Intent is what the owner wants from a message: its name, when it applies,
// and what happens (01-policy-addition.md, "Intents come first").
type Intent struct {
	Name string `json:"name"`
	When string `json:"when"`
	Then string `json:"then"`
}

// Intents is the note's table. "Don't let Sara see my calendar" is always
// add_rule with deny, never remove_rule.
var Intents = []Intent{
	{"add_rule", "The owner wants to allow or block someone", "Fill the preset"},
	{"remove_rule", `The sentence talks about a rule itself: "remove my rule about Sara"`,
		"Fetch the rules with fetch_rule, fill a remove preset for each rule meant, and hand them over"},
	{"something_else", "A question, or anything not about rules", "Hop says what it can do"},
}

// resourceNames returns the names of the owner's resources, in their order.
func resourceNames(rs []Resource) []string {
	var out []string
	for _, r := range rs {
		out = append(out, r.Name)
	}
	return out
}

// findResource is the owner's resource with this name, case ignored as the
// database compares names, or nil.
func findResource(rs []Resource, name string) *Resource {
	for i := range rs {
		if strings.EqualFold(rs[i].Name, strings.TrimSpace(name)) {
			return &rs[i]
		}
	}
	return nil
}

// find is the resource's action with this name, case ignored, or nil.
func (r *Resource) find(action string) *Action {
	for i := range r.Actions {
		if strings.EqualFold(r.Actions[i].Name, strings.TrimSpace(action)) {
			return &r.Actions[i]
		}
	}
	return nil
}

// actionNames returns a resource's action names, in order.
func (r *Resource) actionNames() []string {
	out := []string{}
	for _, a := range r.Actions {
		out = append(out, a.Name)
	}
	return out
}

// nameWords splits a resource or rule name into its words, lowercase:
// "project-atlas" is project and atlas, "client-notes.md" client, notes and md.
func nameWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// holdsAWord is whether a name holds one of the words of text; "" holds all.
func holdsAWord(name, text string) bool {
	want := nameWords(text)
	if len(want) == 0 {
		return true
	}
	low := strings.ToLower(name)
	return slices.ContainsFunc(want, func(w string) bool { return strings.Contains(low, w) })
}

// maxNames is the most names a tool or a check lists to the model.
const maxNames = 200

// similar is the failure choices for a resource the owner does not have: up
// to 10 names that share a word with it, or all of them when none does
// (impl/21-contract.md, 6.3), at most maxNames.
func similar(rs []Resource, name string) []string {
	want := nameWords(name)
	var out []string
	for _, r := range rs {
		if len(out) < 10 && slices.ContainsFunc(nameWords(r.Name), func(w string) bool { return slices.Contains(want, w) }) {
			out = append(out, r.Name)
		}
	}
	if out == nil {
		out = resourceNames(rs)
	}
	return out[:min(len(out), maxNames)]
}
