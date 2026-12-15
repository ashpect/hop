package rules

import (
	"strings"
	"testing"
)

// The built-in resources are the table of 02-onboarding.md lines 5-15, in its
// order and with every description; the intents are the three of
// 01-policy-addition.md lines 59-63.
func TestDefinitionsAreTheNotesTables(t *testing.T) {
	// The "What it allows" column of 02-onboarding.md lines 7-15.
	described := map[string]string{
		"calendar read":   "Ask about the owner's schedule: events, free/busy, availability",
		"calendar write":  "Create or change events on the owner's calendar. Deleting or cancelling an event is refused",
		"documents read":  "Look up and read files in the owner's documents folder",
		"documents write": "Create or edit files in the owner's documents folder",
		"reminder read":   "See the owner's existing reminders",
		"reminder write":  "Add reminders for the owner, or add to existing ones. Existing reminders are never removed",
		"notes read":      "Read the owner's notes",
		"notes write":     "Add to or edit the owner's notes",
		"contacts read":   "Look up people in the owner's address book (no `write` by design)",
	}
	var got []string
	for _, r := range Resources {
		got = append(got, r.Name+":"+strings.Join(permissions(r.Name), ","))
		for _, p := range r.Permissions {
			if want := described[r.Name+" "+p.Name]; p.Description != want {
				t.Errorf("%s %s: description %q, want %q", r.Name, p.Name, p.Description, want)
			}
		}
	}
	if want := "calendar:read,write documents:read,write reminder:read,write notes:read,write contacts:read"; strings.Join(got, " ") != want {
		t.Errorf("resources: got %q, want %q", strings.Join(got, " "), want)
	}
	if got := strings.Join(resourceNames(), " "); got != "calendar documents reminder notes contacts" {
		t.Errorf("resource names: %q", got)
	}
	if permissions("remoteQuery") != nil || permissions("Calendar") != nil {
		t.Error("only the five identifiers are resources (00-overview.md line 24)")
	}
	var names []string
	for _, i := range Intents {
		names = append(names, i.Name)
	}
	if got := strings.Join(names, " "); got != "add_rule remove_rule something_else" {
		t.Errorf("intents: %q", got)
	}
}
