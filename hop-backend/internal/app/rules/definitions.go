package rules

import (
	"strings"

	"github.com/conscience-ai/netlayer/internal/app/repository"
	sentences "github.com/conscience-ai/netlayer/internal/app/words"
)

// The definitions file (01-policy-addition.md, "Words used here"): the
// actions of a file or a folder, and the intents. The system prompt reads it;
// the checks and the tools read the owner's own resources (Env.Resources).

// Permission is one action of a resource, with what it allows.
type Permission struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Resource is one of the owner's live resources as the rule conversation
// sees it: its name and its actions. ID is the server's, and never goes to
// the model.
type Resource struct {
	ID          string       `json:"-"`
	Name        string       `json:"name"`
	Permissions []Permission `json:"permissions"`
}

// FileActions are the three actions of a file or a folder in the hop folder,
// with what each does (02-resources.md, "Actions"; the words of the
// resource's page).
var FileActions = []Permission{
	{"read", "Hands over the file itself, to keep."},
	{"ask", "Sends back only an answer. Each person has a weekly budget of questions."},
	{"write", "Saves a new version. Yours is never touched."},
}

// ResourcesOf is the owner's live resources for one turn of the
// conversation. A custom action is described by what it needs and gives.
func ResourcesOf(list []*repository.Resource) []Resource {
	out := []Resource{}
	for _, x := range list {
		r := Resource{ID: x.ID, Name: x.Name}
		for _, a := range x.Actions {
			desc := "Needs " + strings.ToLower(sentences.NeedsWords(a.Needs)) + ". Gives " + sentences.GivesWords(a.Gives) + "."
			if x.Kind != "custom" {
				for _, f := range FileActions {
					if f.Name == a.Name {
						desc = f.Description
					}
				}
			}
			r.Permissions = append(r.Permissions, Permission{a.Name, desc})
		}
		out = append(out, r)
	}
	return out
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
	{"remove_rule", `The sentence talks about a rule itself: "remove my rule about Sara"`, "Not designed yet. A rule can be revoked with its button"},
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
		if strings.EqualFold(rs[i].Name, name) {
			return &rs[i]
		}
	}
	return nil
}

// permissions returns a resource's action names, in order, or nil when the
// owner has no such resource.
func permissions(rs []Resource, resource string) []string {
	r := findResource(rs, resource)
	if r == nil {
		return nil
	}
	out := []string{}
	for _, p := range r.Permissions {
		out = append(out, p.Name)
	}
	return out
}
