package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// The client's API (docs/internals.md, part 4) and the janitor (part 2).

// A name taken by another device's resource gets a number; a
// key the client keeps is the same resource, with its switches; an action
// that goes takes its grants with it; a resource that leaves the list goes.
func TestResourceSync(t *testing.T) {
	w := newWorld(t, nil)
	held := w.sync(w.home, folder("project-atlas"), files("client-notes.md"))
	check(t, "the second name", held[1].Name, "client-notes.md (2)")
	w.on("client-notes.md", "read")
	cal := calendar()
	cal[0].Actions = append(cal[0].Actions, wire.Action{Name: "book a slot", Needs: wire.Needs{Kind: "nothing"}, Gives: wire.Gives{Kind: "text"}})
	w.sync(w.mac, files("client-notes.md", "resume-2026.pdf", "design-drafts"), cal)
	w.on("Calendar", "book a slot")
	w.allowed("dev", "Calendar", "book a slot", map[string]any{"period": "forever"})

	// The MacBook renames its file and the Calendar drops an action: the same
	// key keeps its switches.
	renamed := files("design-drafts", "resume-2026.pdf")
	renamed = append(renamed, wire.ClientResource{Key: "client-notes.md", Name: "notes-2026.md", Kind: "file", About: "File · 15 KB",
		Actions: fileActions()})
	w.sync(w.mac, renamed, calendar())
	res := w.as("maya").get("/api/v1/resources").body["resources"].([]any)
	byName := map[string]map[string]any{}
	for _, x := range res {
		byName[x.(map[string]any)["name"].(string)] = x.(map[string]any)
	}
	notes := byName["notes-2026.md"]
	if notes == nil || notes["id"] != w.resource["client-notes.md"] || notes["about"] != "File · 15 KB" || len(notes["actions"].([]any)) != 3 ||
		notes["actions"].([]any)[0].(map[string]any)["on"] != true || len(byName["Calendar"]["actions"].([]any)) != 1 {
		t.Errorf("the renamed file: %v", notes)
	}
	// Two files trade names in one list: each keeps its resource and gets the
	// other's name, whole.
	file := func(key, name string) wire.ClientResource {
		return wire.ClientResource{Key: key, Name: name, Kind: "file", About: "File · 15 KB", Actions: fileActions()}
	}
	before := w.sync(w.mac, files("design-drafts"), []wire.ClientResource{file("resume-2026.pdf", "resume-2026.pdf"), file("client-notes.md", "notes-2026.md")}, calendar())
	traded := w.sync(w.mac, files("design-drafts"), []wire.ClientResource{file("resume-2026.pdf", "notes-2026.md"), file("client-notes.md", "resume-2026.pdf")}, calendar())
	check(t, "traded names", []any{traded[1].ID, traded[1].Name, traded[2].ID, traded[2].Name}, []any{before[1].ID, "notes-2026.md", before[2].ID, "resume-2026.pdf"})
	// One that only carries a number keeps it when another of that name comes
	// first in the list.
	w.sync(w.mac, []wire.ClientResource{file("one", "project-atlas")}) // the Home server has the plain name
	both := w.sync(w.mac, []wire.ClientResource{file("two", "project-atlas"), file("one", "project-atlas")})
	check(t, "names that carry a number", []any{both[0].Name, both[1].Name}, []any{"project-atlas (3)", "project-atlas (2)"})
	// A folder whose own name ends in a number in brackets trades with the one of
	// the plain name. By name, as a hop folder is listed, each has the other's at
	// once; the other way round the numbered one has it at the next list.
	w.sync(w.mac, []wire.ClientResource{file("one", "drafts"), file("two", "drafts (2)")})
	numbers := func(what string, a, b wire.ClientResource, want ...any) {
		t.Helper()
		got := w.sync(w.mac, []wire.ClientResource{a, b})
		check(t, what, []any{got[0].Name, got[1].Name}, want)
	}
	numbers("drafts and drafts (2) traded", file("two", "drafts"), file("one", "drafts (2)"), "drafts", "drafts (2)")
	numbers("traded back, the numbered one first", file("two", "drafts (2)"), file("one", "drafts"), "drafts (2) (2)", "drafts")
	numbers("the next list", file("two", "drafts (2)"), file("one", "drafts"), "drafts (2)", "drafts")
	w.sync(w.mac, renamed, calendar())
	check(t, "the dropped action's grant", w.one(`SELECT end_reason FROM grants WHERE holder_id = ?`, w.p["dev"].id), "gone")
	// The Home server drops its copy: it leaves the list.
	w.sync(w.home, folder("project-atlas"))
	if _, ok := byName["client-notes.md (2)"]; !ok {
		t.Error("the Home server's copy was not listed before")
	}
	after := w.as("maya").get("/api/v1/resources").body["resources"].([]any)
	check(t, "resources", len(after), 5)
	// A device that is removed takes its resources off the list.
	w.as("maya").post("/api/v1/devices/remove", map[string]string{"id": w.home.id})
	check(t, "after the Home server is removed", len(w.as("maya").get("/api/v1/resources").body["resources"].([]any)), 4)
	if r := w.as("maya").post("/api/v1/devices/remove", map[string]string{"id": w.home.id}); r.status != http.StatusNotFound || r.text != "device not found" {
		t.Errorf("a second remove: %d %q", r.status, r.text)
	}
}

// "drafts 2" is what Finder calls a real second folder: it keeps its name when
// another device has a drafts too, and the drafts beside it gets the number.
func TestResourceSyncARealSecondFolder(t *testing.T) {
	w := newWorld(t, nil)
	w.sync(w.home, files("drafts"))
	list := files("drafts", "drafts 2")
	first := w.sync(w.mac, list)
	check(t, "names", []string{first[0].Name, first[1].Name}, []string{"drafts (2)", "drafts 2"})
	check(t, "the same list again", w.sync(w.mac, list), first)
}

// Names of one device that differ only by accents or case are two resources:
// the keys are compared exactly, and the names are not, so the second one
// gets a number.
func TestResourceSyncAccentsAndCase(t *testing.T) {
	w := newWorld(t, nil)
	list := files("resume.md", "résumé.md", "Resume.md")
	first := w.sync(w.mac, list)
	check(t, "names", []string{first[0].Name, first[1].Name, first[2].Name},
		[]string{"resume.md", "résumé.md (2)", "Resume.md (3)"})
	check(t, "keys", []string{first[0].Key, first[1].Key, first[2].Key}, []string{"resume.md", "résumé.md", "Resume.md"})
	if first[0].ID == first[1].ID || first[0].ID == first[2].ID || first[1].ID == first[2].ID {
		t.Errorf("three resources, got the ids %s, %s and %s", first[0].ID, first[1].ID, first[2].ID)
	}
	check(t, "the same list again", w.sync(w.mac, list), first)
	check(t, "one of them alone", w.sync(w.mac, list[1:2])[0].ID, first[1].ID)
	// Names that differ only by the spaces around them, as hop's client sends them.
	list = files("notes.md", "notes.md ")
	list[1].Key = ".item-0123456789abcdef"
	spaces := w.sync(w.mac, list)
	check(t, "names with spaces around them", []string{spaces[0].Name, spaces[1].Name}, []string{"notes.md", "notes.md (2)"})
	check(t, "the same list again", w.sync(w.mac, list), spaces)
}

// A list over 4 MB is refused whole, and so is a list that breaks a rule.
func TestResourceSyncRefuses(t *testing.T) {
	w := newWorld(t, nil)
	big := files(strings.Repeat("n", 150))
	big[0].About = strings.Repeat("x", 5<<20)
	if r := w.dev(w.mac).put("/api/v1/client/resources", wire.SyncResourcesRequest{Resources: big}); r.status != http.StatusRequestEntityTooLarge {
		t.Errorf("5 MB: %d %q", r.status, r.text)
	}
	if r := w.dev(w.mac).put("/api/v1/client/resources", wire.SyncResourcesRequest{Resources: files("a/b")}); r.status != http.StatusBadRequest ||
		r.text != `resource 1: name must be 1-180 characters with no "/"` {
		t.Errorf("a bad name: %d %q", r.status, r.text)
	}
	check(t, "nothing changed", len(w.as("maya").get("/api/v1/resources").body["resources"].([]any)), 5)
	if r := w.dev(w.mac).put("/api/v1/client/agents", wire.AgentsRequest{Agents: []wire.Agent{{Name: "Claude Code", State: "connected"}}}); r.status != http.StatusOK {
		t.Errorf("agents: %d %q", r.status, r.text)
	}
	agents := map[string]any{}
	for _, d := range w.as("maya").get("/api/v1/devices").body["devices"].([]any) {
		agents[d.(map[string]any)["name"].(string)] = d.(map[string]any)["agents"]
	}
	check(t, "agents", agents, map[string]any{"MacBook": []any{map[string]any{"name": "Claude Code", "state": "connected"}}, "Home server": []any{}})
}

// A result must fit what its action gives, comes once, and a run that fails
// tells the asker it could not be completed.
func TestClientResults(t *testing.T) {
	w := newWorld(t, nil)
	w.on("client-notes.md", "ask", "write")
	w.allowed("ashish", "client-notes.md", "ask", map[string]any{"question": "When?", "period": "forever"})
	work := func() wire.Run {
		t.Helper()
		var got wire.Work
		for range 20 {
			r := w.dev(w.mac).get("/api/v1/client/work?wait=1&max=4")
			json.Unmarshal([]byte(r.text), &got)
			if len(got.Runs) > 0 {
				return got.Runs[0]
			}
		}
		t.Fatal("no run")
		return wire.Run{}
	}
	run := work()
	path := "/api/v1/client/results/" + run.RequestID
	for body, want := range map[string]string{
		`{"outcome": "done"}`:                                "outcome must be ran or failed",
		`{"outcome": "ran", "kind": "version", "name": "x"}`: "kind does not fit what ask gives",
	} {
		if r := w.dev(w.mac).post(path, json.RawMessage(body)); r.status != http.StatusBadRequest || r.text != want {
			t.Errorf("%s: %d %q", body, r.status, r.text)
		}
	}
	if r := w.dev(w.mac).post(path, wire.Result{Outcome: "failed", Reason: "timeout", Detail: "The run took more than 2 minutes."}); r.status != http.StatusOK {
		t.Fatalf("failed: %d %q", r.status, r.text)
	}
	if r := w.dev(w.mac).post(path, wire.Result{Outcome: "ran", Kind: "text", Text: "late"}); r.status != http.StatusConflict || r.text != "this run already has its result" {
		t.Errorf("a second result: %d %q", r.status, r.text)
	}
	check(t, "the asker", w.ask("ashish", "maya", "client-notes.md", "ask", map[string]any{"question": "When?"}).text,
		"The request ran out of time on the owner's device. Nothing was sent.")
	check(t, "the reason", w.one(`SELECT reason FROM requests WHERE id = ?`, run.RequestID), "timeout")

	// A write's file must be valid base64, and a run past its deadline fails.
	w.allowed("ashish", "client-notes.md", "write", map[string]any{"instruction": "Add a line", "period": "forever"})
	run = work()
	if r := w.dev(w.mac).post("/api/v1/client/results/"+run.RequestID, wire.Result{Outcome: "ran", Kind: "file", Name: "x", DataBase64: "!!"}); r.status != http.StatusBadRequest {
		t.Errorf("a file for a write: %d %q", r.status, r.text)
	}
	// A result's name goes into hop's own sentence and into the download's header.
	for _, name := range []string{"", "../../evil.md", "a\r\nX-Injected: 1", strings.Repeat("a", 256)} {
		if r := w.dev(w.mac).post("/api/v1/client/results/"+run.RequestID, wire.Result{Outcome: "ran", Kind: "version", Name: name}); r.status != http.StatusBadRequest || r.text != "kind does not fit what write gives" {
			t.Errorf("a version named %q: %d %q", name, r.status, r.text)
		}
	}
	w.exec(`UPDATE requests SET sent_at = NOW() - INTERVAL 151 SECOND WHERE id = ?`, run.RequestID)
	w.e.server.requests.Sweep()
	check(t, "past the deadline", w.one(`SELECT CONCAT(state, ' ', reason) FROM requests WHERE id = ?`, run.RequestID), "failed timeout")
}

// The janitor: a request that waits 24 hours lapses, an allowed one nothing
// took in 10 minutes fails as unreachable, and a read's file goes when it
// expires.
func TestJanitorSweeps(t *testing.T) {
	w := newWorld(t, nil)
	w.on("project-atlas", "read")
	home := w.serve(w.home)
	waits := w.ask("dev", "maya", "project-atlas", "read", nil)
	w.exec(`UPDATE requests SET created_at = NOW() - INTERVAL 25 HOUR WHERE id = ?`, waits.out.RequestID)
	w.e.server.requests.Sweep()
	check(t, "lapsed", w.one(`SELECT state FROM requests WHERE id = ?`, waits.out.RequestID), "lapsed")
	again := w.ask("dev", "maya", "project-atlas", "read", nil)
	if again.out.RequestID == waits.out.RequestID || again.out.State != "waiting" {
		t.Errorf("after a lapse the same request is a new one: %+v", again.out)
	}
	w.decide(w.as("maya"), again.out.RequestID, "allow")
	got := w.ask("dev", "maya", "project-atlas", "read", nil)
	if got.out.State != "ran" || home.count() != 1 {
		t.Fatalf("ran: %+v", got.out)
	}
	w.exec(`UPDATE result_files SET expires_at = NOW() - INTERVAL 1 SECOND WHERE request_id = ?`, again.out.RequestID)
	w.e.server.requests.Sweep()
	resp, err := http.Get(w.e.url + strings.TrimPrefix(got.out.Result.URL, gateBase))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	check(t, "an expired link", resp.StatusCode, http.StatusNotFound)
	check(t, "the file is gone", w.one(`SELECT COUNT(*) FROM result_files WHERE request_id = ?`, again.out.RequestID), "0")
}

// The owner's API: Allow and Deny's errors, the log's filters and errors,
// and when each connection last asked.
func TestOwnerRoutes(t *testing.T) {
	w := newWorld(t, nil)
	w.on("project-atlas", "read")
	for body, want := range map[string]string{
		`{"answer": "allow"}`:                       "request_id is required",
		`{"request_id": "x", "answer": "maybe"}`:    "answer must be allow or deny",
		`{"request_id": "nope", "answer": "allow"}`: "request not found",
	} {
		r := w.as("maya").post("/api/v1/requests/decide", json.RawMessage(body))
		if r.text != want {
			t.Errorf("%s: %d %q", body, r.status, r.text)
		}
	}
	asked := w.ask("dev", "maya", "project-atlas", "read", nil)
	if r := w.decide(w.as("dev"), asked.out.RequestID, "allow"); r.status != http.StatusNotFound {
		t.Errorf("someone else's request: %d %q", r.status, r.text)
	}
	for query, want := range map[string]string{"side=up": "side must be in, out or all", "limit=0": "limit must be 1 to 200",
		"since=yesterday": "since and before must be RFC 3339 moments"} {
		if r := w.as("maya").get("/api/v1/activity?" + query); r.status != http.StatusBadRequest || r.text != want {
			t.Errorf("%s: %d %q", query, r.status, r.text)
		}
	}
	future := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	check(t, "since the future", len(w.activity("since="+future)), 0)
	check(t, "before the future", len(w.activity("before="+future)), 1)
	check(t, "by state", len(w.activity("state=ran,denied")), 0)
	check(t, "Dev's side", len(w.activity("side=all&person="+w.p["dev"].username)), 1)
	conns := w.as("maya").get("/api/v1/connections").body["connections"].([]any)
	asked2 := map[string]bool{}
	for _, c := range conns {
		asked2[c.(map[string]any)["username"].(string)] = c.(map[string]any)["last_asked_at"] != nil
	}
	check(t, "last asked", []bool{asked2[w.p["dev"].username], asked2[w.p["sana"].username]}, []bool{true, false})
}
