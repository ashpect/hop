package server

import (
	"net/http"
	"testing"

	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// linked is a linked folder as a device registers it: a folder that stays
// where it is on its Mac, with read and ask only. Its key is never a path.
func linked(name string) wire.ClientResource {
	return wire.ClientResource{Key: ".link-0123456789abcdef", Name: name, Kind: "folder", About: "Folder · 12 files", Actions: fileActions()[:2]}
}

// A linked folder registers with read and ask, both on, and is offered with
// those two. Nothing in the server knows it is linked: a write on it is
// denied as any action a resource does not have.
func TestLinkedFolderHasReadAndAsk(t *testing.T) {
	w := newWorld(t, nil)
	w.sync(w.mac, files("client-notes.md", "resume-2026.pdf", "design-drafts"), calendar(), []wire.ClientResource{linked("project-atlas-site")})
	list, _ := w.as("maya").get("/api/v1/resources").body["resources"].([]any)
	var acts []any
	for _, x := range list {
		if r := x.(map[string]any); r["name"] == "project-atlas-site" {
			for _, a := range r["actions"].([]any) {
				acts = append(acts, a.(map[string]any)["name"], a.(map[string]any)["on"])
			}
		}
	}
	check(t, "its actions, both on", acts, []any{"read", true, "ask", true})

	_, offers := w.offers("dev", w.p["maya"].username)
	var offered []string
	for _, r := range offers.People[0].Resources {
		for _, a := range r.Actions {
			offered = append(offered, r.Name+" "+a.Action)
		}
	}
	check(t, "offers", offered, []string{"project-atlas-site read", "project-atlas-site ask"})

	got := w.ask("dev", "maya", "project-atlas-site", "write", map[string]any{"instruction": "Add a line."})
	check(t, "a write on it", []any{got.text, got.out.State}, []any{"Denied by the owner.", "denied"})
	check(t, "its reason", w.one(`SELECT reason FROM requests WHERE id = ?`, got.out.RequestID), "action_off")
	check(t, "a read waits for Maya", w.ask("dev", "maya", "project-atlas-site", "read", nil).out.State, "waiting")
}

// A file or folder has read, ask and write, or read and ask: any other set
// is refused, and the list with it. An ordinary folder keeps all three.
func TestLinkedFolderOtherSetsAreRefused(t *testing.T) {
	w := newWorld(t, nil)
	readOnly, readWrite := linked("only-read"), linked("read-write")
	readOnly.Actions = fileActions()[:1]
	readWrite.Actions = []wire.Action{fileActions()[0], fileActions()[2]}
	for _, c := range []struct {
		r    wire.ClientResource
		want string
	}{
		{readOnly, `resource "only-read": a file or folder has the actions read, ask and write, or read and ask`},
		{readWrite, `resource "read-write": a file or folder has the actions read, ask and write, or read and ask`},
	} {
		r := w.dev(w.mac).put("/api/v1/client/resources", wire.SyncResourcesRequest{Resources: []wire.ClientResource{c.r}})
		check(t, c.r.Name, []any{r.status, r.text}, []any{http.StatusBadRequest, c.want})
	}
	check(t, "the list stays", w.one(`SELECT COUNT(*) FROM resources WHERE device_id = ? AND gone_at IS NULL`, w.mac.id), "4")

	held := w.sync(w.mac, folder("project-atlas-copy"), []wire.ClientResource{linked("project-atlas-site")})
	check(t, "an ordinary folder", len(held[0].Actions), 3)
	check(t, "a linked one", len(held[1].Actions), 2)
}
