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
		for _, a := range r.Actions {
			x.Actions = append(x.Actions, repository.Action{Name: a.Name, Needs: wire.Needs{Kind: "nothing"}, Gives: wire.Gives{Kind: "text"}, On: a.On})
		}
		out = append(out, x)
	}
	return out, nil
}

// ruleList and grantList are an owner's rules and live grants, with no
// database.
type ruleList []*repository.RuleWithNames

func (l ruleList) List(string) ([]*repository.RuleWithNames, error) { return l, nil }

type grantList []*repository.Grant

func (l grantList) List(string, repository.GrantFilter) ([]*repository.Grant, error) { return l, nil }

// on is a test action that is switched on.
func on(name, description string) Action {
	return Action{Name: name, Description: description, On: true}
}

// Resources is the owner's resources in these tests: the five resources of
// the notes before Version 1, as custom resources, each with read and write
// (contacts with read only), and Uber, with no read (02-resources.md). Every
// action is on. Their ids are their names, so a rule row of these tests can
// name its resource by either.
var Resources = []Resource{
	{"calendar", "calendar", []Action{
		on("read", "Ask about the owner's schedule: events, free/busy, availability"),
		on("write", "Create or change events on the owner's calendar. Deleting or cancelling an event is refused"),
	}},
	{"documents", "documents", []Action{
		on("read", "Look up and read files in the owner's documents folder"),
		on("write", "Create or edit files in the owner's documents folder"),
	}},
	{"reminder", "reminder", []Action{
		on("read", "See the owner's existing reminders"),
		on("write", "Add reminders for the owner, or add to existing ones. Existing reminders are never removed"),
	}},
	{"notes", "notes", []Action{
		on("read", "Read the owner's notes"),
		on("write", "Add to or edit the owner's notes"),
	}},
	{"contacts", "contacts", []Action{
		on("read", "Look up people in the owner's address book (no `write` by design)"),
	}},
	{"uber", "Uber", []Action{
		on("get ride status", "Needs nothing. Gives status: one line of text. eta: minutes."),
		on("book a cab", "Needs pickup: one of Home, Office or Airport. Gives fare: an amount."),
	}},
}

// resourceNamesOfAll is every test resource's name, in order.
var resourceNamesOfAll = []string{"calendar", "documents", "reminder", "notes", "contacts", "Uber"}

// actionsOf is a test resource's action names, in order.
func actionsOf(name string) []string { return findResource(Resources, name).actionNames() }
