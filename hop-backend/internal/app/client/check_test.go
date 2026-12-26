package client

import (
	"strings"
	"testing"

	"github.com/conscience-ai/netlayer/internal/app/wire"
)

func file(key, name string) wire.ClientResource {
	return wire.ClientResource{Key: key, Name: name, Kind: "file", Actions: append([]wire.Action(nil), FileActions...)}
}

func custom(name string, actions ...wire.Action) wire.ClientResource {
	return wire.ClientResource{Key: name, Name: name, Kind: "custom", Actions: actions}
}

var slot = wire.Action{Name: "find a free slot",
	Needs: wire.Needs{Kind: "params", Params: []wire.Param{{Name: "day", Type: "date"}, {Name: "length", Type: "one_of", Choices: []string{"15 minutes"}}}},
	Gives: wire.Gives{Kind: "fields", Fields: []wire.Field{{Name: "slots", About: "a list of start and end times"}}}}

// askFile is an ask of a custom resource: a question, answered in text.
var askFile = wire.Action{Name: "ask about a file", Needs: wire.Needs{Kind: "question"}, Gives: wire.Gives{Kind: "text"}}

// The rules of part 2 for a device's list: the first problem refuses the
// whole body, with the contract's words.
func TestCheckTheList(t *testing.T) {
	if p := Check([]wire.ClientResource{file("a", "notes.md"), custom("Calendar", slot, askFile)}); p != "" {
		t.Fatalf("a good list: %s", p)
	}
	readWrite := file("b", "b.md")
	readWrite.Actions = []wire.Action{FileActions[0], FileActions[2]}
	badNeeds := file("c", "c.md")
	badNeeds.Actions[1].Needs.Kind = "nothing"
	free := slot
	free.Needs = wire.Needs{Kind: "question"}
	questionParams := askFile
	questionParams.Needs.Params = slot.Needs.Params
	instruction := askFile
	instruction.Needs.Kind = "instruction"
	upper := slot
	upper.Name = "Find"
	tooMany := make([]wire.ClientResource, MaxResources+1)
	for _, c := range []struct {
		list []wire.ClientResource
		want string
	}{
		{[]wire.ClientResource{file("", "x")}, "resource 1: key is required"},
		{[]wire.ClientResource{file("a", "x"), file("a", "y")}, `resource 2: key "a" is used twice`},
		{[]wire.ClientResource{file("a", "my/notes")}, `resource 1: name must be 1-180 characters with no "/"`},
		{[]wire.ClientResource{file("a", strings.Repeat("n", 181))}, `resource 1: name must be 1-180 characters with no "/"`},
		{[]wire.ClientResource{{Key: "a", Name: "x", Kind: "app"}}, `resource "x": kind must be file, folder or custom`},
		{[]wire.ClientResource{readWrite}, `resource "b.md": a file or folder has the actions read, ask and write, or read and ask`},
		{[]wire.ClientResource{badNeeds}, `resource "c.md": action "ask": must need question and give text`},
		{[]wire.ClientResource{custom("Cal")}, `resource "Cal": a custom resource has 1 to 20 actions`},
		{[]wire.ClientResource{custom("Cal", free)}, `resource "Cal": action "find a free slot": an action that takes a question gives text`},
		{[]wire.ClientResource{custom("Drive", questionParams)}, `resource "Drive": action "ask about a file": an action that takes a question has no params`},
		{[]wire.ClientResource{custom("Drive", instruction)}, `resource "Drive": action "ask about a file": needs must be nothing, params or a question`},
		{[]wire.ClientResource{custom("Cal", upper)}, `resource "Cal": action "Find": the name must be 1-64 characters of a-z, 0-9, spaces, ' and -, starting with a letter`},
		{[]wire.ClientResource{custom("Cal", slot, slot)}, `resource "Cal": action "find a free slot": the name is used twice`},
		{tooMany, "too many resources (at most 5000)"},
	} {
		if got := Check(c.list); got != c.want {
			t.Errorf("got  %q\nwant %q", got, c.want)
		}
	}
	long := []wire.ClientResource{file("a", "x")}
	long[0].About = strings.Repeat("é", 120)
	if Check(long); len([]rune(long[0].About)) != 100 {
		t.Errorf("about is cut to 100 characters: %d", len([]rune(long[0].About)))
	}
}

// A linked folder has read and ask only; a file or folder of the hop folder
// still has all three. Any other set is refused with one sentence.
func TestCheckLinkedFolder(t *testing.T) {
	folder := func(actions ...wire.Action) wire.ClientResource {
		return wire.ClientResource{Key: ".link-0123456789abcdef", Name: "project-atlas-site", Kind: "folder", Actions: actions}
	}
	read, ask, write := FileActions[0], FileActions[1], FileActions[2]
	for _, ok := range [][]wire.Action{{read, ask}, {ask, read}, {read, ask, write}} {
		if p := Check([]wire.ClientResource{folder(ok...)}); p != "" {
			t.Errorf("%v: %s", ok, p)
		}
	}
	const want = `resource "project-atlas-site": a file or folder has the actions read, ask and write, or read and ask`
	for _, bad := range [][]wire.Action{{read}, {read, write}, {ask, write}, {read, read}, {read, ask, ask}, {read, ask, write, write}, {}} {
		if p := Check([]wire.ClientResource{folder(bad...)}); p != want {
			t.Errorf("%v: %q", bad, p)
		}
	}
}
