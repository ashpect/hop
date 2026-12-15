package rules

import (
	"strings"
	"testing"

	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// The actions of a file or a folder are read, ask and write, with the words
// of the resource's page; the intents are the three of
// 01-policy-addition.md.
func TestDefinitionsAreTheNotesTables(t *testing.T) {
	var got []string
	for _, p := range FileActions {
		got = append(got, p.Name+": "+p.Description)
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
}

// The conversation sees the owner's own resources: a file's actions with
// their words, a custom action by what it needs and gives, a name compared
// with case ignored, and never a resource the owner does not have.
func TestResourcesOfTheOwner(t *testing.T) {
	rs := ResourcesOf([]*repository.Resource{
		{ID: "r1", Name: "client-notes.md", Kind: "file", Actions: []repository.Action{{Name: "read"}, {Name: "ask"}, {Name: "write"}}},
		{ID: "r2", Name: "Calendar", Kind: "custom", Actions: []repository.Action{{Name: "find a free slot",
			Needs: wire.Needs{Kind: "params", Params: []wire.Param{{Name: "day", Type: "date"}}},
			Gives: wire.Gives{Kind: "fields", Fields: []wire.Field{{Name: "slots", About: "a list of start and end times"}}}}}},
	})
	if got := strings.Join(resourceNames(rs), " "); got != "client-notes.md Calendar" {
		t.Errorf("names: %q", got)
	}
	if got := strings.Join(permissions(rs, "CLIENT-NOTES.MD"), ","); got != "read,ask,write" {
		t.Errorf("permissions: %q", got)
	}
	if got := rs[1].Permissions[0].Description; got != "Needs day: a date. Gives slots: a list of start and end times." {
		t.Errorf("custom description: %q", got)
	}
	if permissions(rs, "remoteQuery") != nil || findResource(rs, "Calendar").ID != "r2" {
		t.Error("only the owner's own resources are resources")
	}
}
