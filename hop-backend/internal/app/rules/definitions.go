package rules

// The definitions file (01-policy-addition.md, "Words used here"): the
// permissions of each resource and the intents. The checks read it, and the
// rule conversation's system prompt and tools will read it too.

// Permission is one thing that can be done on a resource, with what it
// allows, from 02-onboarding.md.
type Permission struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Resource is one built-in resource and its permissions.
type Resource struct {
	Name        string       `json:"name"`
	Permissions []Permission `json:"permissions"`
}

// Resources is the table in 02-onboarding.md, word for word and in its order.
// Version 1 treats every owner as having all five, and rules cover these only:
// custom kinds made on the Sharing page are not here.
var Resources = []Resource{
	{"calendar", []Permission{
		{"read", "Ask about the owner's schedule: events, free/busy, availability"},
		{"write", "Create or change events on the owner's calendar. Deleting or cancelling an event is refused"},
	}},
	{"documents", []Permission{
		{"read", "Look up and read files in the owner's documents folder"},
		{"write", "Create or edit files in the owner's documents folder"},
	}},
	{"reminder", []Permission{
		{"read", "See the owner's existing reminders"},
		{"write", "Add reminders for the owner, or add to existing ones. Existing reminders are never removed"},
	}},
	{"notes", []Permission{
		{"read", "Read the owner's notes"},
		{"write", "Add to or edit the owner's notes"},
	}},
	{"contacts", []Permission{
		{"read", "Look up people in the owner's address book (no `write` by design)"},
	}},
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

// resourceNames returns the built-in resources' names, in the table's order.
func resourceNames() []string {
	var out []string
	for _, r := range Resources {
		out = append(out, r.Name)
	}
	return out
}

// permissions returns a built-in resource's permission names, read before
// write, or nil when there is no such resource.
func permissions(resource string) []string {
	for _, r := range Resources {
		if r.Name == resource {
			var out []string
			for _, p := range r.Permissions {
				out = append(out, p.Name)
			}
			return out
		}
	}
	return nil
}
