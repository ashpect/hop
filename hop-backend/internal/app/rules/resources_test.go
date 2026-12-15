package rules

import (
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// testLister lists Resources as the repository holds them, for a turn that
// runs without a database.
type testLister struct{}

func (testLister) List(string) ([]*repository.Resource, error) {
	var out []*repository.Resource
	for _, r := range Resources {
		x := &repository.Resource{ID: r.ID, Name: r.Name, Kind: "custom"}
		for _, p := range r.Permissions {
			x.Actions = append(x.Actions, repository.Action{Name: p.Name, Needs: wire.Needs{Kind: "nothing"}, Gives: wire.Gives{Kind: "text"}})
		}
		out = append(out, x)
	}
	return out, nil
}

// Resources is the owner's resources in these tests: the five resources of
// the notes before Version 1, as custom resources, each with read and write
// (contacts with read only). Their ids are their names, so a rule row of
// these tests can name its resource by either.
var Resources = []Resource{
	{"calendar", "calendar", []Permission{
		{"read", "Ask about the owner's schedule: events, free/busy, availability"},
		{"write", "Create or change events on the owner's calendar. Deleting or cancelling an event is refused"},
	}},
	{"documents", "documents", []Permission{
		{"read", "Look up and read files in the owner's documents folder"},
		{"write", "Create or edit files in the owner's documents folder"},
	}},
	{"reminder", "reminder", []Permission{
		{"read", "See the owner's existing reminders"},
		{"write", "Add reminders for the owner, or add to existing ones. Existing reminders are never removed"},
	}},
	{"notes", "notes", []Permission{
		{"read", "Read the owner's notes"},
		{"write", "Add to or edit the owner's notes"},
	}},
	{"contacts", "contacts", []Permission{
		{"read", "Look up people in the owner's address book (no `write` by design)"},
	}},
}
