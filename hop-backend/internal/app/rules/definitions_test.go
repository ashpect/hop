package rules

import (
	"strings"
	"testing"

	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// The actions of a file or a folder are read, ask and write, with the words
// of the resource's page; the intents are the three of
// 01-policy-addition.md, with remove_rule built on fetch_rule.
func TestDefinitionsAreTheNotesTables(t *testing.T) {
	var got []string
	for _, a := range FileActions {
		got = append(got, a.Name+": "+a.Description)
	}
	if want := "read: Hands over the file itself, to keep.|ask: Sends back only an answer. Each person has a weekly budget of questions.|" +
		"write: Saves a new version. Yours is never touched."; strings.Join(got, "|") != want {
		t.Errorf("file actions: %q", strings.Join(got, "|"))
	}
	var names []string
	for _, i := range Intents {
		names = append(names, i.Name)
	}
	if got := strings.Join(names, " "); got != "add_rule remove_rule something_else" {
		t.Errorf("intents: %q", got)
	}
	if !strings.Contains(Intents[1].Then, "fetch_rule") {
		t.Errorf("remove_rule: %q", Intents[1].Then)
	}
}

// The conversation sees the owner's own resources: a file's actions with
// their words and switches, a custom action by what it needs and gives, a
// name compared with case ignored, and never a resource the owner does not
// have.
func TestResourcesOfTheOwner(t *testing.T) {
	rs := ResourcesOf([]*repository.Resource{
		{ID: "r1", Name: "client-notes.md", Kind: "file", Actions: []repository.Action{{Name: "read"}, {Name: "ask", On: true}, {Name: "write"}}},
		{ID: "r2", Name: "Calendar", Kind: "custom", Actions: []repository.Action{{Name: "find a free slot",
			Needs: wire.Needs{Kind: "params", Params: []wire.Param{{Name: "day", Type: "date"}}},
			Gives: wire.Gives{Kind: "fields", Fields: []wire.Field{{Name: "slots", About: "a list of start and end times"}}}}}},
		{ID: "r3", Name: "Uber", Kind: "custom", Actions: []repository.Action{{Name: "get ride status",
			Needs: wire.Needs{Kind: "nothing"}, Gives: wire.Gives{Kind: "text"}}}},
	})
	if got := strings.Join(resourceNames(rs), " "); got != "client-notes.md Calendar Uber" {
		t.Errorf("names: %q", got)
	}
	notes := findResource(rs, "CLIENT-NOTES.MD")
	if got := strings.Join(notes.actionNames(), ","); got != "read,ask,write" {
		t.Errorf("actions: %q", got)
	}
	if notes.Actions[0].Description != "Hands over the file itself, to keep." || notes.Actions[0].On || !notes.Actions[1].On {
		t.Errorf("a file's actions: %+v", notes.Actions)
	}
	if got := rs[1].Actions[0].Description; got != "Needs day: a date. Gives slots: a list of start and end times." {
		t.Errorf("custom description: %q", got)
	}
	if got := rs[2].Actions[0].Description; got != "Needs nothing. Gives an answer in text." {
		t.Errorf("custom description, needs nothing: %q", got)
	}
	if findResource(rs, "remoteQuery") != nil || findResource(rs, "Calendar").ID != "r2" || notes.find("ASK").Name != "ask" || notes.find("edit") != nil {
		t.Error("only the owner's own resources and actions are found")
	}
}

// The failure choices for a resource the owner does not have: the names that
// share a word with it, up to 10, or every name when none does
// (impl/21-contract.md, 6.3).
func TestSimilarResources(t *testing.T) {
	rs := []Resource{{Name: "project-atlas"}, {Name: "client-notes.md"}, {Name: "notes.md"}, {Name: "Calendar"}}
	for _, tc := range []struct{ name, want string }{
		{"atlas", "project-atlas"},
		{"my notes", "client-notes.md notes.md"},
		{"meetings", "project-atlas client-notes.md notes.md Calendar"},
		{"", "project-atlas client-notes.md notes.md Calendar"},
	} {
		if got := strings.Join(similar(rs, tc.name), " "); got != tc.want {
			t.Errorf("%q: %q, want %q", tc.name, got, tc.want)
		}
	}
	var many []Resource
	for range 30 {
		many = append(many, Resource{Name: "notes"})
	}
	if got := len(similar(many, "notes")); got != 10 {
		t.Errorf("%d names that share a word, want 10", got)
	}
}
