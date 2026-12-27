package client

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/hop-client/internal/agent"
	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

const integrationScript = `{"account": "maya@example.com",
  "connectors": [{"name": "claude.ai Google Calendar", "status": "connected"}, {"name": "claude.ai Google Drive", "status": "needs-auth"}, {"name": "claude.ai Gmail", "status": "connected"}]%s}`

// integrationTest is a door that runs, its watcher registering this device's
// custom resources with the fake server.
type integrationTest struct {
	*doorTest
	c *Customs
}

func newIntegrationTest(t *testing.T, script string) *integrationTest {
	t.Helper()
	dt := newDoorTest(t)
	d := dt.d
	it := &integrationTest{doorTest: dt}
	it.script(t, script)
	d.Config.DeviceID, d.Config.Token = dt.f.id, deviceToken
	if err := SaveConfig(d.Settings.Home, d.Config); err != nil {
		t.Fatal(err)
	}
	it.c = &Customs{Home: d.Settings.Home, DeviceID: dt.f.id, API: d.API}
	d.Settings.Folder = hopFolder(t)
	d.watcher, d.watcherAPI = watcherWith(dt.f, d.Settings.Folder, it.c), d.API
	ctx, stop := context.WithCancel(context.Background())
	d.work = ctx
	t.Cleanup(stop)
	return it
}

// script gives the fake Claude Code its script; the last look is forgotten.
func (it *integrationTest) script(t *testing.T, custom string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "agent.json")
	os.WriteFile(p, []byte(strings.Replace(integrationScript, "%s", custom, 1)), 0o600)
	it.d.mu.Lock()
	it.d.Settings.FakeAgent, it.d.looked = p, connectorLook{}
	it.d.mu.Unlock()
}

func (it *integrationTest) list(t *testing.T) map[string]localIntegration {
	t.Helper()
	code, body, _ := it.call(t, "GET", "/local/v1/integrations", "", nil)
	var out struct {
		Integrations []localIntegration `json:"integrations"`
	}
	if err := json.Unmarshal([]byte(body), &out); code != 200 || err != nil || out.Integrations == nil {
		t.Fatalf("integrations: %d %s", code, body)
	}
	m := map[string]localIntegration{}
	for _, l := range out.Integrations {
		m[l.ID] = l
	}
	return m
}

func (it *integrationTest) add(t *testing.T, body string) (int, string) {
	t.Helper()
	code, text, _ := it.call(t, "POST", "/local/v1/integrations/add", body, nil)
	return code, strings.TrimSpace(text)
}

// settled is an integration once it is no longer being set up.
func (it *integrationTest) settled(t *testing.T, id string) localIntegration {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if l := it.list(t)[id]; l.State != "adding" {
			return l
		}
	}
	t.Fatalf("%s is still being set up", id)
	return localIntegration{}
}

// names are the actions of a card, those picked at first with a star.
func (l localIntegration) names() string {
	var out []string
	for _, a := range l.Actions {
		if a.Picked {
			a.Name += "*"
		}
		out = append(out, a.Name)
	}
	return strings.Join(out, ", ")
}

const (
	clickMaya  = `{"id": "google-calendar", "on": ["find a free slot", "read event titles"], "value": "maya@example.com"}`
	noServer   = "The hop server did not answer. Try again in a moment."
	calendarOf = "claude.ai Google Calendar"
)

// Every draft of hop's own passes the checks a draft of Claude Code passes,
// takes no free text as a param, and fills to the exact call.
func TestIntegrations_DraftsAndTheirCalls(t *testing.T) {
	values := map[string]string{"day": "2026-12-31", "length": "30", "hour": "09"}
	want := map[string]string{
		"find a free slot":  `{"attendeeEmails":["maya+work@example.com"],"durationMinutes":30,"endTime":"2027-01-01T00:00:00","preferences":{"pageSize":20},"startTime":"2026-12-31T00:00:00"}`,
		"read event titles": `{"endTime":"2027-01-01T00:00:00","orderBy":"startTime","pageSize":20,"startTime":"2026-12-31T00:00:00"}`,
		"add an event":      `{"calendarId":"maya+work@example.com","summary":"Added through hop","startTime":"2026-12-31T09:00:00","endTime":"2026-12-31T09:30:00"}`,
		"list recent files": `{"excludeContentSnippets":true,"orderBy":"modifiedTime desc","pageSize":20,"query":"owner = 'me' and mimeType != 'application/vnd.google-apps.folder'"}`,
		"ask about a file":  `{"fileId":"1AbCdEfGhIjKlMn"}`,
	}
	does := map[string]string{
		"find a free slot":  "Returns available time slots for a given date and duration.",
		"read event titles": "Returns event titles and times for a given date.",
		"add an event":      "Creates a 30-minute event at a given date and hour.",
		"list recent files": "Returns the 20 most recently modified files: name, type and date.",
		"ask about a file":  "Answers questions about one selected file.",
	}
	seen := 0
	for i, in := range integrationsOf("") {
		var all []string
		for _, a := range in.draft.Actions {
			all = append(all, a.Name)
		}
		d, on, err := in.drafted(all, []string{"maya+work@example.com", "https://docs.google.com/document/d/1AbCdEfGhIjKlMn/edit?tab=t.0"}[i])
		if err != nil || !slices.Equal(on, all) {
			t.Fatalf("%s: %v %v", in.id, on, err)
		}
		if problem := checkDraft(&d); problem != "" {
			t.Errorf("%s: %s", in.id, problem)
		}
		part, _, _ := splitTool(d.Actions[0].Tool)
		if part != shownPart(in.connector) {
			t.Errorf("%s: its tools are of %s, its connector is %s", in.id, part, in.connector)
		}
		for _, a := range d.Actions {
			seen++
			filled, err := fill(a, values)
			if got := string(filled); err != nil || !sameJSON(filled, json.RawMessage(want[a.Name])) {
				t.Errorf("%s: %s %v\nwant %s", a.Name, got, err, want[a.Name])
			}
			if a.Does != does[a.Name] || a.Changes != (a.Name == "add an event") || a.Question != (a.Name == "ask about a file") || (a.Effect == "put events in your calendar") != a.Changes {
				t.Errorf("%+v", a)
			}
			if !a.Question && (answers[a.answer] == nil || len(a.Fields) != 1) {
				t.Errorf("hop does not write the one field of %s: %+v", a.Name, a)
			}
		}
	}
	if seen != len(want) {
		t.Fatalf("%d actions, want %d", seen, len(want))
	}
}

// The owner's value is always text in the call, whatever is in it.
func TestPutOwner(t *testing.T) {
	a := DraftAction{Name: "x", Params: []DraftParam{{Name: "day", Type: "date"}},
		Arguments: json.RawMessage(`{"id": "{owner}", "query": "in:<{owner}> after:{day}", "brace": "{{owner}}", "deep": {"a": {}}}`)}
	if !asks(a) || asks(DraftAction{Arguments: json.RawMessage(`{"brace": "{{owner}}", "day": "{day}"}`)}) {
		t.Fatal("which calls need the value")
	}
	a.Arguments = putOwner(a.Arguments, `{day} "}} {{owner}} \`)
	if problem := checkTemplate(a); problem != "" {
		t.Fatal(problem)
	}
	got, err := fill(a, map[string]string{"day": "2027-01-04"})
	want, _ := json.Marshal(map[string]any{"id": `{day} "}} {{owner}} \`, "query": `in:<{day} "}} {{owner}} \> after:2027-01-04`, "brace": "{owner}", "deep": map[string]any{"a": map[string]any{}}})
	if err != nil || !sameJSON(got, want) {
		t.Fatalf("%s %v\nwant %s", got, err, want)
	}
}

// What the owner pastes, read by app.
func TestValueOf(t *testing.T) {
	const notDrive, notSlack = "That is not the link of a file in Google Drive.", "hop found no channel or canvas in that link."
	const hidden = "That has a character nobody can see, which hop cannot take. Type it without that character, or paste a link."
	const id = "1AbC_dEf-GhIjKlMn"
	cases := []struct{ connector, typed, want, problem string }{
		{"claude.ai Google Calendar", "maya+work@example.com", "maya+work@example.com", ""},
		{"claude.ai Google Calendar", "maya", "", "Type the Google address of your calendar first."},
		{"claude.ai Google Calendar", "{day}@example.com", "", "Type the Google address of your calendar first."},
		{"claude.ai Google Calendar", "a@b@c", "", "Type the Google address of your calendar first."},
		{"claude.ai Google Drive", "https://docs.google.com/document/d/" + id + "/edit?tab=t.0#heading=h.1", id, ""},
		{"claude.ai Google Drive", "docs.google.com/spreadsheets/u/1/d/" + id, id, ""},
		{"claude.ai Google Drive", "https://drive.google.com/file/d/" + id + "/view?usp=sharing", id, ""},
		{"claude.ai Google Drive", "https://drive.google.com/drive/u/0/folders/" + id, id, ""},
		{"claude.ai Google Drive", "https://drive.google.com/open?id=" + id + "&authuser=0", id, ""},
		{"claude.ai Google Drive", id, id, ""},
		{"claude.ai Google Drive", "https://docs.google.com/document/d/e/2PACX-1vQabcdefgh/pub", "", notDrive},
		{"claude.ai Google Drive", "https://docs.google.com/document/d/", "", notDrive},
		{"claude.ai Google Drive", "https://drive.google.com/drive/my-drive", "", notDrive},
		{"claude.ai Google Drive", "https://docs.google.com.example.com/document/d/" + id, "", notDrive},
		{"claude.ai Google Drive", "the launch plan", "", notDrive},
		{"claude.ai Slack", "https://acme.slack.com/archives/C0123ABCDEF/p1700000000000000?thread_ts=1", "C0123ABCDEF", ""},
		{"claude.ai Slack", "https://app.slack.com/client/T0123ABCDEF/C0456GHIJKL", "C0456GHIJKL", ""},
		{"claude.ai Slack", "https://acme.slack.com/docs/T0123ABCDEF/F0789MNOPQR", "F0789MNOPQR", ""},
		{"claude.ai Slack", "C0123ABCDEF", "C0123ABCDEF", ""},
		{"claude.ai Slack", "https://acme.slack.com/home", "", notSlack},
		{"claude.ai Notion", "https://www.notion.so/acme/Launch-1a2b?v=3c", "https://www.notion.so/acme/Launch-1a2b?v=3c", ""},
		{"claude.ai Notion", "Asia/Kolkata", "Asia/Kolkata", ""},
		{"claude.ai Notion", strings.Repeat("é", 500), strings.Repeat("é", 500), ""},
		{"claude.ai Notion", strings.Repeat("é", 501), "", "Paste one line of at most 500 characters."},
		{"claude.ai Notion", "a\nb", "", "Paste one line of at most 500 characters."},
		{"claude.ai Notion", "\ufeff https://notion.so/x\u200b", "https://notion.so/x", ""},
		{"claude.ai Google Drive", "docs.google.com/document/d/" + id + "\u200b", id, ""},
		{"claude.ai Google Calendar", "maya@example.com\u200b", "maya@example.com", ""},
		{"claude.ai Notion", "👩\u200d💻 Engineering", "", hidden},
		{"claude.ai Notion", "می\u200cخواهم", "", hidden},
		{"claude.ai Notion", "👩\u200d💻.md", "", hidden},
		{"claude.ai Notion", "❤\ufe0f Launch", "❤\ufe0f Launch", ""},
	}
	for _, c := range cases {
		in := integration{connector: c.connector, field: integrationsOf("")[0].field}
		got, err := in.valueOf(c.typed)
		problem := ""
		if err != nil {
			problem = err.Error()
		}
		if got != c.want || problem != c.problem {
			t.Errorf("%s %.60q: %q %q", c.connector, c.typed, got, problem)
		}
	}
}

// What a click drafts: the picks on, the others off, and one that needs a
// value nobody gave left out.
func TestDrafted(t *testing.T) {
	apps := integrationsOf("")
	cases := []struct {
		app             int
		on              []string
		typed, all, err string
	}{
		{0, nil, "maya@example.com", "", "Pick an action first."},
		{0, []string{"read event titles", "send mail"}, "", "", "on names an action this app does not have"},
		{0, []string{"find a free slot"}, "", "", "Type the Google address of your calendar first."},
		{0, []string{"add an event"}, "", "", "Type the Google address of your calendar first."},
		{0, []string{"read event titles"}, "", "read event titles", ""},
		{0, []string{"read event titles", "find a free slot", "read event titles"}, "maya@example.com", "find a free slot, read event titles, add an event", ""},
		{1, []string{"ask about a file"}, "", "", "Paste the link of the file first."},
		{1, []string{"ask about a file"}, "the plan", "", "That is not the link of a file in Google Drive."},
		{1, []string{"list recent files"}, "the plan", "list recent files", ""}, // nobody asked for the file
		{1, []string{"list recent files"}, "1AbCdEfGhIjKlMn", "list recent files, ask about a file", ""},
	}
	for _, c := range cases {
		d, on, err := apps[c.app].drafted(c.on, c.typed)
		var names []string
		for _, a := range d.Actions {
			names = append(names, a.Name)
			if asks(a) {
				t.Errorf("%v: %s still asks", c.on, a.Name)
			}
		}
		said := ""
		if err != nil {
			said = err.Error()
		}
		if strings.Join(names, ", ") != c.all || said != c.err {
			t.Errorf("%v %q: %v %q", c.on, c.typed, names, said)
		}
		if err == nil && (len(on) == 0 || slices.ContainsFunc(on, func(n string) bool { return !slices.Contains(c.on, n) }) || len(slices.Compact(slices.Clone(on))) != len(on)) {
			t.Errorf("%v: on %v", c.on, on)
		}
	}
}

// What is picked at first: what is ready as it is and changes nothing, or
// else the first that changes nothing.
func TestPickedAtFirst(t *testing.T) {
	write, ask, plain := DraftAction{Name: "w", Changes: true, Arguments: json.RawMessage(`{}`)}, DraftAction{Name: "a", Arguments: json.RawMessage(`{"id": "{owner}"}`)}, DraftAction{Name: "p", Arguments: json.RawMessage(`{}`)}
	for _, c := range []struct {
		value   string
		actions []DraftAction
		want    string
	}{
		{"", []DraftAction{write, ask, plain}, "w, a, p*"},
		{"x", []DraftAction{write, ask, plain}, "w, a*, p*"},
		{"", []DraftAction{write, ask}, "w, a*"},
		{"", []DraftAction{write}, "w"},
	} {
		in := integration{field: ownerField{Value: c.value}, draft: Draft{Actions: slices.Clone(c.actions)}}
		if got := (localIntegration{Actions: in.actions()}).names(); got != c.want {
			t.Errorf("%q: %s, want %s", c.value, got, c.want)
		}
	}
}

// One click: the draft is tried, sent, approved by that click with its picks,
// and registered. The offer shows what the click approves.
func TestIntegration_OneClick(t *testing.T) {
	it := newIntegrationTest(t, `, "custom": [{"when": "find a free slot", "sleep_seconds": 0.3, "other_tools": ["create_event"]}]`)
	got := it.list(t)
	cal := got["google-calendar"]
	if cal.State != "offer" || cal.By != "hop" || cal.Name != "Google Calendar" || cal.names() != "find a free slot*, read event titles*, add an event" ||
		*cal.Field != (ownerField{"Your calendar", "you@gmail.com", "Type the Google address of your calendar first.", "maya@example.com"}) {
		t.Fatalf("the calendar's offer: %+v", cal)
	}
	if a := cal.Actions[0]; !a.Asks || cal.Actions[1].Asks || !cal.Actions[2].Asks || a.Prompt == "" || !strings.Contains(string(a.Arguments), `["{owner}"]`) || a.Limits["day"].DaysAhead == nil ||
		cal.Actions[2].Effect != "put events in your calendar" || !cal.Actions[2].Changes {
		t.Fatalf("its actions: %+v", cal.Actions)
	}
	if _, ok := got["google-drive"]; ok {
		t.Fatal("a Drive that Claude Code is not signed in to is suggested")
	}
	if g := got["gmail"]; g.State != "unknown" || g.Name != "Gmail" || g.By+g.Problem != "" || g.Actions != nil || g.Field != nil {
		t.Fatalf("an app hop does not know: %+v", g)
	}
	for range 2 { // the second click changes nothing
		if code, body := it.add(t, clickMaya); code != 200 || body != `{"status":"adding"}` {
			t.Fatalf("add: %d %s", code, body)
		}
	}
	if l := it.list(t)["google-calendar"]; l.State != "adding" || l.By != "hop" || l.Actions != nil {
		t.Fatalf("while it is set up: %+v", l)
	}
	l := it.settled(t, "google-calendar")
	if l.State != "added" || l.By+l.Problem != "" || l.Actions != nil || l.Field != nil {
		t.Fatalf("after the click: %+v", l)
	}
	it.f.mu.Lock()
	defer it.f.mu.Unlock()
	if len(it.f.proposalIns) != 1 || len(it.f.decides) != 1 {
		t.Fatalf("%d proposals, %d answers", len(it.f.proposalIns), len(it.f.decides))
	}
	in := it.f.proposalIns[0]
	if l.ResourceID != "id-"+in.Key { // for "Open"
		t.Fatalf("its id: %q", l.ResourceID)
	}
	if want := `{"answer":"approve","on":["find a free slot","read event titles"],"proposal_id":"` + in.ID + `"}`; strings.TrimSpace(it.f.decides[0]) != want {
		t.Fatalf("answered %s, want %s", it.f.decides[0], want)
	}
	if name, _, _ := strings.Cut(in.Server.Name, "#"); in.Name != "Google Calendar" || in.Kind != "add" || name != calendarOf ||
		len(in.Actions) != 3 || in.Actions[2].Name != "add an event" || in.Actions[0].Does == "" || !strings.Contains(string(in.Actions[2].Arguments), `"calendarId":"maya@example.com"`) {
		t.Fatalf("proposed %+v", in)
	}
	i := slices.IndexFunc(it.f.syncs[len(it.f.syncs)-1], func(r wire.ClientResource) bool { return r.Proposal == in.ID })
	if i < 0 {
		t.Fatal("it was added before it was registered")
	}
	if r := it.f.syncs[len(it.f.syncs)-1][i]; r.Kind != "custom" || len(r.Actions) != 3 {
		t.Fatalf("registered %+v", r)
	}
	live, ok := it.c.Live(in.Key)
	if !ok || !slices.Equal(live.Actions[0].OtherTools, []string{"mcp__claude_ai_Google_Calendar__create_event"}) {
		t.Fatalf("live: %+v", live)
	}
}

// A dry run that goes wrong sends nothing, says so in plain words and keeps
// what the owner typed and picked; a click tries again.
func TestIntegration_FailedThenTriedAgain(t *testing.T) {
	var log bytes.Buffer
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil))) })
	it := newIntegrationTest(t, `, "custom": [{"when": "add an event", "dry_no_call": true}]`)
	click := `{"id": "google-calendar", "on": ["add an event"], "value": " other@example.com "}`
	it.add(t, click)
	l := it.settled(t, "google-calendar")
	if l.State != "failed" || l.By != "hop" || l.Problem != "“Add an event”"+notWorking || l.Field.Value != "other@example.com" || l.names() != "find a free slot, read event titles, add an event*" {
		t.Fatalf("%+v", l)
	}
	if st, _ := it.c.read(); len(st.Resources) != 0 || len(it.f.proposalIns) != 0 {
		t.Fatalf("a failed one was kept: %+v", st)
	}
	if !strings.Contains(log.String(), "the dry run of add an event made no call of create_event") || strings.Contains(log.String(), "example.com") {
		t.Fatalf("the log: %s", log.String())
	}
	it.script(t, "")
	it.add(t, click)
	if l := it.settled(t, "google-calendar"); l.State != "added" || l.Problem != "" || !strings.Contains(it.f.decides[0], `"on":["add an event"]`) {
		t.Fatalf("tried again: %+v", l)
	}
	it.d.mu.Lock() // signed in to another account since
	it.d.looked.account = "maya@work.example"
	it.d.mu.Unlock()
	if l := it.list(t)["google-calendar"]; l.State != "added" || l.Problem != "Claude Code is signed in to another claude.ai account than when this was set up. Sign in to that one again, or ask Claude Code to set this up again." {
		t.Fatalf("another account: %+v", l)
	}
}

// Claude Code lists an app as connected that nobody signed in to at claude.ai:
// one real call at the click says it, and that the app has nothing under the
// owner's value. Nothing is sent then.
func TestIntegration_OneRealCallAtTheClick(t *testing.T) {
	const drive = `{"connectors": [{"name": "claude.ai Google Drive", "status": "%s"}], "custom": [%c]}`
	const files, file = `{"id": "google-drive", "on": ["list recent files"], "value": ""}`, `{"id": "google-drive", "on": ["ask about a file"], "value": "1AbCdEfGhIjKlMn"}`
	it := newIntegrationTest(t, "")
	set := func(status, custom string) {
		p := filepath.Join(t.TempDir(), "agent.json")
		os.WriteFile(p, []byte(strings.NewReplacer("%s", status, "%c", custom).Replace(drive)), 0o600)
		it.d.mu.Lock()
		it.d.Settings.FakeAgent, it.d.looked = p, connectorLook{}
		it.d.mu.Unlock()
	}
	for _, c := range [][3]string{
		{files, `{"when": "with the word done", "error": "MCP server \"claude.ai Google Drive\" needs to be connected in claude.ai (run /mcp to connect it)"}`,
			"Google Drive needs to be connected at claude.ai. Connect it there, then add it again."},
		{file, `{"when": "with the word done", "error": "Requested entity was not found."}`, "Google Drive could not open the file under that link. Check the link, then try again."},
	} {
		set("connected", c[1])
		it.add(t, c[0])
		if l := it.settled(t, "google-drive"); l.State != "failed" || l.Problem != c[2] || len(it.f.proposalIns) != 0 {
			t.Fatalf("%s: %+v", c[0], l)
		}
	}
	set("connected", "")
	it.add(t, file)
	if l := it.settled(t, "google-drive"); l.State != "added" || l.Problem != "" {
		t.Fatalf("connected: %+v", l)
	}
	set("needs-auth", "") // signed out at claude.ai since: the card says why its requests fail
	if l := it.list(t)["google-drive"]; l.State != "added" || l.Problem != "Google Drive needs to be connected at claude.ai." {
		t.Fatalf("signed out: %+v", l)
	}
}

// The real call is the smallest that proves the app works with what the owner gave.
func TestIntegration_Tries(t *testing.T) {
	want := map[string]string{
		"claude.ai Google Calendar ":                 "list_events",
		"claude.ai Google Calendar maya@example.com": `suggest_time ["maya@example.com"]`,
		"claude.ai Google Drive ":                    "search_files",
		"claude.ai Google Drive 1AbCdEfGhIjKlMn":     `get_file_metadata "1AbCdEfGhIjKlMn"`,
	}
	for k, w := range want {
		for _, in := range integrationsOf("") {
			typed, ok := strings.CutPrefix(k, in.connector+" ")
			if !ok {
				continue
			}
			sc := &tried{Scoped: &agent.Fake{Connectors: []agent.ServerState{{Name: in.connector, Status: "connected"}}}}
			if err := in.works(context.Background(), sc, adding{value: typed, on: []string{map[bool]string{true: "read event titles", false: map[string]string{"google-calendar": "find a free slot", "google-drive": "ask about a file"}[in.id]}[typed == ""]}}); err != nil || sc.job.Mode != "run" {
				t.Fatalf("%s: %v %+v", k, err, sc.job)
			}
			var a struct {
				AttendeeEmails, FileID json.RawMessage
				StartTime, EndTime     string
			}
			json.Unmarshal(sc.job.Arguments, &a)
			_, short, _ := splitTool(sc.job.Tool)
			if got := strings.TrimSpace(short + " " + string(a.AttendeeEmails) + string(a.FileID)); got != w || strings.Contains(a.StartTime+a.EndTime, "{") {
				t.Errorf("%s: %s %s", k, got, sc.job.Arguments)
			}
		}
	}
}

// An address or a link that no picked action takes is not looked at: its field
// is not even shown then.
func TestIntegration_AValueNobodyTakes(t *testing.T) {
	for i, in := range integrationsOf("") {
		sc := &tried{Scoped: &agent.Fake{Connectors: []agent.ServerState{{Name: in.connector, Status: "connected"}}}}
		on, want := []string{"read event titles", "list recent files"}[i], []string{"list_events", "search_files"}[i]
		err := in.works(context.Background(), sc, adding{value: []string{"another@example.com", "9AbCdEfGhIjKlMn"}[i], on: []string{on}})
		if _, short, _ := splitTool(sc.job.Tool); err != nil || short != want {
			t.Errorf("%s: %v %s", on, err, sc.job.Tool)
		}
	}
}

// tried keeps the last job of a fake Claude Code.
type tried struct {
	agent.Scoped
	job agent.CustomJob
}

func (s *tried) Custom(ctx context.Context, j agent.CustomJob) (agent.Record, error) {
	s.job = j
	return s.Scoped.Custom(ctx, j)
}

// An action the owner did not pick, whose dry run goes wrong, is left out and
// the picked ones are added. When the server confirms nothing then, the click
// is still known as hop's own: approved on Home, its problem is over.
func TestIntegration_OneNotPickedFails(t *testing.T) {
	var log bytes.Buffer
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil))) })
	const script = `, "custom": [{"when": "add an event", "dry_no_call": true}]`
	it := newIntegrationTest(t, script)
	it.add(t, clickMaya)
	if l := it.settled(t, "google-calendar"); l.State != "added" || l.Problem != "" {
		t.Fatalf("%+v", l)
	}
	in := it.f.proposalIns[0]
	live, _ := it.c.Live(in.Key)
	if len(in.Actions) != 2 || in.Actions[1].Name != "read event titles" || len(live.Actions) != 2 || len(live.Draft.Actions) != 2 || !strings.Contains(it.f.decides[0], `"on":["find a free slot","read event titles"]`) {
		t.Fatalf("proposed %+v, live %+v", in.Actions, live)
	}
	if !strings.Contains(log.String(), "left out") || !strings.Contains(log.String(), "the dry run of add an event made no call") || strings.Contains(log.String(), "example.com") {
		t.Fatalf("the log: %s", log.String())
	}

	it = newIntegrationTest(t, script)
	it.f.set(func() { it.f.decideStatus, it.f.proposalStatus = http.StatusBadGateway, http.StatusBadGateway })
	it.add(t, clickMaya)
	if l := it.settled(t, "google-calendar"); l.State != "failed" || l.Problem != noServer {
		t.Fatalf("the server is away: %+v", l)
	}
	id := it.f.proposalIns[0].ID
	it.f.set(func() { it.f.proposals[id] = "approved" })
	it.d.lookNow(context.Background())
	if l := it.list(t)["google-calendar"]; l.State != "added" || l.Problem != "" {
		t.Fatalf("approved on Home: %+v", l)
	}
}

// notStopped is an agent whose dry run of one action called the tool for real.
type notStopped struct {
	agent.Scoped
	action string
}

func (n notStopped) Custom(ctx context.Context, j agent.CustomJob) (agent.Record, error) {
	rec, err := n.Scoped.Custom(ctx, j)
	if j.Action == n.action {
		rec.Calls[0].IsError, rec.Calls[0].Decision, rec.Calls[0].Text = false, "accept", "{}"
	}
	return rec, err
}

// A dry run that was not stopped before the call ends the whole draft, picked
// or not: the ones after it would call too.
func TestTakeDraft_NotStopped(t *testing.T) {
	it := newIntegrationTest(t, "")
	sc, s, err := it.d.scoped()
	if err != nil {
		t.Fatal(err)
	}
	d, on, err := integrationsOf("")[0].drafted([]string{"read event titles"}, "maya@example.com")
	if err != nil {
		t.Fatal(err)
	}
	_, err = takeDraft(context.Background(), s, notStopped{sc, "find a free slot"}, d, on)
	if err == nil || err.Error() != "the dry run of find a free slot was not stopped before the call. hop takes nothing from this draft." || len(it.f.proposalIns) != 0 {
		t.Fatalf("%v, %d proposals", err, len(it.f.proposalIns))
	}
}

// One of hop's own actions, changed into a question with its prompt kept, is
// answered by the model as any question.
func TestIntegration_ChangedIntoAQuestion(t *testing.T) {
	cs := newCustomSetup(t, `{"connectors": [{"name": "claude.ai Google Drive", "status": "connected"}], "custom": [{"when": "list recent files", "fields": {"answer": "Two."}}]}`)
	a := integrationsOf("")[1].draft.Actions[0]
	a.Question, a.Fields = true, nil
	files := Live{ProposalID: "p-files", Server: wire.ProposalServer{Kind: "connector", Name: "claude.ai Google Drive"},
		Draft:   Draft{Name: "Files", Server: DraftServer{Kind: "connector"}, Actions: []DraftAction{a}},
		Actions: []LiveAction{{Name: a.Name, Tool: a.Tool}}}
	cs.c.update(func(st *customStore) {
		st.Resources = append(st.Resources, customEntry{Key: ".custom-files", Name: "Files", Live: &files})
	})
	run := customRun("r1", ".custom-files", files, a.Name, true, nil)
	run.Inputs.Question = "How many are there?"
	if res := cs.r.Handle(context.Background(), true, run); res.Outcome != "ran" || res.Kind != "text" || res.Text != "Two." {
		t.Fatalf("%+v", res)
	}
}

// Google Drive with the question picked: the file of the pasted link, and the
// run answers in text. Without a link only the list is drafted.
func TestIntegration_AskAboutAFile(t *testing.T) {
	it := newIntegrationTest(t, "")
	p := filepath.Join(t.TempDir(), "agent.json")
	os.WriteFile(p, []byte(`{"connectors": [{"name": "claude.ai Google Drive", "status": "connected"}], "custom": [{"when": "ask about a file", "fields": {"answer": "On 4 March."}}]}`), 0o600)
	it.d.Settings.FakeAgent = p
	if l := it.list(t)["google-drive"]; l.State != "offer" || l.names() != "list recent files*, ask about a file" || !l.Actions[1].Asks || l.Actions[1].Needs.Kind != "question" ||
		l.Actions[1].Gives.Kind != "text" || *l.Field != (ownerField{"Link of the file", "Paste it here", "Paste the link of the file first.", ""}) {
		t.Fatalf("%+v", l)
	}
	it.add(t, `{"id": "google-drive", "on": ["list recent files"], "value": ""}`)
	if l := it.settled(t, "google-drive"); l.State != "added" || len(it.f.proposalIns[0].Actions) != 1 {
		t.Fatalf("%+v %+v", l, it.f.proposalIns)
	}
	it.add(t, `{"id": "google-drive", "on": ["ask about a file"], "value": "https://docs.google.com/document/d/1AbCdEfGhIjKlMn/edit"}`)
	if l := it.settled(t, "google-drive"); l.State != "added" || len(it.f.proposalIns) != 2 {
		t.Fatalf("%+v %+v", l, it.f.proposalIns)
	}
	in := it.f.proposalIns[1]
	if in.Kind != "change" || in.Key != it.f.proposalIns[0].Key || len(in.Actions) != 2 || string(in.Actions[1].Arguments) != `{"fileId":"1AbCdEfGhIjKlMn"}` || in.Actions[1].Gives.Kind != "text" {
		t.Fatalf("%+v", in)
	}
	live, _ := it.c.Live(in.Key)
	sc, _, _ := it.d.scoped()
	r := &Runner{TempRoot: filepath.Join(t.TempDir(), "boxes"), Custom: it.c.Live, Scoped: sc, Folder: it.d.folder(), Limit: RunLimit}
	run := customRun("r1", in.Key, live, "ask about a file", true, nil)
	run.Inputs.Question = "When is the launch?"
	if res := r.Handle(context.Background(), true, run); res.Outcome != "ran" || res.Kind != "text" || res.Text != "On 4 March." {
		t.Fatalf("%+v", res)
	}

	// Left out of a change, an action would go with its grants: one that fails
	// ends the change, picked or not.
	it.d.mu.Lock()
	it.d.Settings.FakeAgent = filepath.Join(t.TempDir(), "agent.json")
	os.WriteFile(it.d.Settings.FakeAgent, []byte(`{"connectors": [{"name": "claude.ai Google Drive", "status": "connected"}], "custom": [{"when": "list recent files", "dry_no_call": true}]}`), 0o600)
	it.d.mu.Unlock()
	it.add(t, `{"id": "google-drive", "on": ["ask about a file"], "value": "2AbCdEfGhIjKlMn"}`)
	l := it.settled(t, "google-drive")
	if live, _ := it.c.Live(in.Key); l.State != "added" || l.Problem != "hop could not set up Google Drive. Check that it is connected in Claude Code, then try again." || len(live.Actions) != 2 || len(it.f.proposalIns) != 2 {
		t.Fatalf("a change with one that fails: %+v %+v", l, live)
	}
}

// One set up for the wrong account is changed by a click with another; the
// same resource, so its switches and grants stay.
func TestIntegration_AnotherAccount(t *testing.T) {
	it := newIntegrationTest(t, "")
	click := func(account string) {
		t.Helper()
		it.add(t, `{"id": "google-calendar", "on": ["find a free slot"], "value": "`+account+`"}`)
	}
	runsFor := func(account string) bool {
		st, _ := it.c.read()
		return len(st.Resources) == 1 && strings.Contains(string(st.Resources[0].Live.Draft.Actions[0].Arguments), account)
	}
	for _, account := range []string{"wrong@example.com", "maya@example.com", "maya@example.com"} {
		click(account)
		if l := it.settled(t, "google-calendar"); l.State != "added" || !runsFor(account) {
			t.Fatalf("%s: %+v", account, l)
		}
	}
	ins := it.f.proposalIns
	if len(ins) != 2 || ins[1].Kind != "change" || ins[1].Key != ins[0].Key {
		t.Fatalf("proposed %+v", ins)
	}
	byClaude := liveOf(t, calendarDraft, "p-claude") // Claude Code's change waits on Home: a click never takes its place
	it.f.set(func() { it.f.proposals["p-claude"], it.f.proposalKeys["p-claude"] = "waiting", ins[0].Key })
	it.c.update(func(st *customStore) {
		st.Resources[0].Waiting = &Waiting{ProposalID: "p-claude", Kind: "change", Def: byClaude}
	})
	click("third@example.com")
	if l := it.settled(t, "google-calendar"); l.State != "added" || l.Problem != "Claude Code is requesting to change Google Calendar. Answer that on Home first." || len(it.f.proposalIns) != 2 {
		t.Fatalf("over Claude Code's change: %+v", l)
	}
	it.c.update(func(st *customStore) { st.Resources[0].Waiting = nil })
	it.script(t, `, "custom": [{"when": "find a free slot", "dry_no_call": true}]`) // a change that fails leaves the live one, and says so
	click("third@example.com")
	if l := it.settled(t, "google-calendar"); l.State != "added" || l.Problem != "hop could not set up Google Calendar. Check that it is connected in Claude Code, then try again." || !runsFor("maya@example.com") {
		t.Fatalf("a failed change: %+v", l)
	}
}

// Each reason why this Mac takes no more has its own sentence, before any
// run; and after one, when an agent was first.
func TestIntegration_Full(t *testing.T) {
	it := newIntegrationTest(t, `, "custom": [{"when": "find a free slot", "dry_no_call": true}]`)
	printer := liveOf(t, printerDraft, "p-1")
	holds := func(live, waiting int) {
		it.c.update(func(st *customStore) {
			st.Resources = nil
			for i := range live + waiting {
				e := customEntry{Key: ".custom-" + strconv.Itoa(i), Name: "Printer " + strconv.Itoa(i), Live: &printer}
				if i >= live {
					id := "p-" + strconv.Itoa(i)
					e.Live, e.Waiting = nil, &Waiting{ProposalID: id, Kind: "add", Def: printer}
					it.f.set(func() { it.f.proposals[id] = "waiting" })
				}
				st.Resources = append(st.Resources, e)
			}
		})
	}
	for _, c := range []struct {
		live, waiting int
		want          string
	}{
		{0, 5, "Five requests of your agents wait already. Answer one on Home first."},
		{20, 0, "This Mac has 20 custom resources already."},
		{19, 4, "This Mac has 20 custom resources already."},
		{15, 4, "“Find a free slot”" + notWorking}, // not full: the dry run is what fails
	} {
		holds(c.live, c.waiting)
		it.add(t, clickMaya)
		if l := it.settled(t, "google-calendar"); l.State != "failed" || l.Problem != c.want {
			t.Errorf("%d live, %d waiting: %+v", c.live, c.waiting, l)
		}
	}
	holds(0, 4)
	it.script(t, `, "custom": [{"when": "find a free slot", "sleep_seconds": 0.5}]`)
	it.f.set(func() {
		it.f.proposalStatus, it.f.proposalText = 409, "this device has 5 proposals waiting already. Answer them first."
	})
	it.add(t, clickMaya)
	time.Sleep(100 * time.Millisecond) // the dry run goes on
	it.f.set(func() { it.f.proposals["p-9"] = "waiting" })
	it.c.update(func(st *customStore) {
		st.Resources = append(st.Resources, customEntry{Key: ".custom-9", Name: "Printer 9", Waiting: &Waiting{ProposalID: "p-9", Kind: "add", Def: printer}})
	})
	if l := it.settled(t, "google-calendar"); l.Problem != "Five requests of your agents wait already. Answer one on Home first." {
		t.Errorf("an agent was first: %+v", l)
	}
}

// When the server does not take the yes, the proposal waits on Home; when it
// did not take the draft either, the owner is told, and a click tries again.
func TestIntegration_TheServerDoesNotAnswer(t *testing.T) {
	it := newIntegrationTest(t, "")
	it.f.set(func() { it.f.decideStatus, it.f.proposalStatus = http.StatusBadGateway, http.StatusBadGateway })
	it.add(t, clickMaya)
	if l := it.settled(t, "google-calendar"); l.State != "failed" || l.Problem != noServer {
		t.Fatalf("%+v", l)
	}
	it.f.set(func() { it.f.proposalStatus = 0 })
	it.add(t, clickMaya)
	if l := it.settled(t, "google-calendar"); l.State != "waiting" || l.Problem != "" {
		t.Fatalf("%+v", l)
	}
	id := it.f.proposalIns[1].ID
	st, _ := it.c.read()
	it.d.mu.Lock() // an old problem goes once it is solved
	it.d.adds[it.f.id+" "+calendarOf] = adding{draft: st.Resources[0].Waiting.Def.Draft, problem: noServer}
	it.d.mu.Unlock()
	it.f.set(func() { it.f.proposals[id] = "approved" }) // the owner's yes on Home
	it.d.lookNow(context.Background())
	if l := it.list(t)["google-calendar"]; l.State != "added" || l.Problem != "" {
		t.Fatalf("approved on Home: %+v", l)
	}
	if st, _ := it.c.read(); len(st.Resources) != 1 {
		t.Fatalf("the store: %+v", st)
	}
}

// A calendar Claude Code set up counts, whatever its name, and is never
// changed; another resource of the same name is said.
func TestIntegration_SetUpByHand(t *testing.T) {
	it := newIntegrationTest(t, "")
	cal, printer := liveOf(t, calendarDraft, "p-1"), liveOf(t, printerDraft, "p-2")
	it.c.update(func(st *customStore) {
		st.Resources = []customEntry{{Key: ".custom-1", Name: "Calendar", Live: &cal}, {Key: ".custom-2", Name: "Office printer", Live: &printer}}
	})
	got := it.list(t)
	if l := got["google-calendar"]; l.State != "added" || l.Field != nil || l.Actions != nil || len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	it.add(t, clickMaya)
	if l := it.settled(t, "google-calendar"); l.State != "added" || len(it.f.proposalIns) != 0 {
		t.Fatalf("added a second one: %+v, %d proposals", l, len(it.f.proposalIns))
	}
	it.c.update(func(st *customStore) {
		st.Resources = []customEntry{{Key: ".custom-2", Name: "Google Calendar", Live: &printer}}
	})
	it.add(t, clickMaya)
	if l := it.settled(t, "google-calendar"); l.State != "failed" || l.Problem != "This Mac already has another custom resource named Google Calendar." {
		t.Fatalf("a name that is taken: %+v", l)
	}
}

// A run of an integration sends what hop wrote from the tool's result, never
// the model's words; a result hop cannot read fails the run.
func TestIntegration_HopWritesTheAnswer(t *testing.T) {
	script := `, "custom": [{"when": "read event titles", "fields": {"events": "` + strings.Repeat("Oncologist, City Hospital ", 70) + `"}, "result": %RESULT}]`
	it := newIntegrationTest(t, strings.Replace(script, "%RESULT", `{"timeZone": "Asia/Kolkata", "events": [{"summary": "Oncologist", "visibility": "private", "location": "City Hospital",
	  "start": {"dateTime": "2027-01-04T15:00:00+05:30"}, "end": {"dateTime": "2027-01-04T16:00:00+05:30"}}]}`, 1))
	it.add(t, clickMaya)
	it.settled(t, "google-calendar")
	key := it.f.proposalIns[0].Key
	it.c.update(func(st *customStore) { // an older hop mcp wrote the store: it does not know the answers
		for i := range st.Resources[0].Live.Actions {
			st.Resources[0].Live.Actions[i].Answer = ""
		}
	})
	live, _ := it.c.Live(key)
	run := func() wire.Result {
		sc, _, _ := it.d.scoped()
		r := &Runner{TempRoot: filepath.Join(t.TempDir(), "boxes"), Custom: it.c.Live, Scoped: sc, Folder: it.d.folder(), Limit: RunLimit}
		return r.Handle(context.Background(), true, customRun("r1", key, live, "read event titles", true, map[string]string{"day": tomorrow()}))
	}
	if res := run(); res.Outcome != "ran" || res.Fields["events"] != "15:00 to 16:00: Private\nTimes are in UTC+05:30." {
		t.Fatalf("%+v", res)
	}
	it.script(t, strings.Replace(script, "%RESULT", `{"ok": true}`, 1))
	if res := run(); res.Outcome != "failed" || res.Detail != "list_events gave back something hop cannot read." || res.Fields != nil {
		t.Fatalf("%+v", res)
	}
}

func TestIntegration_Refusals(t *testing.T) {
	it := newIntegrationTest(t, "")
	refused := func(body string, code int, says string) {
		t.Helper()
		if got, text := it.add(t, body); got != code || text != says {
			t.Errorf("%s: %d %q", body, got, text)
		}
	}
	refused(`{"id": "github"}`, 400, "unknown integration")
	refused(`not json`, 400, "Invalid JSON payload")
	refused(`{"id": "google-calendar", "value": "maya@example.com"}`, 400, "Pick an action first.")
	refused(`{"id": "google-calendar", "on": ["send mail"], "value": "maya@example.com"}`, 400, "on names an action this app does not have")
	refused(`{"id": "google-calendar", "on": ["find a free slot"], "value": " "}`, 400, "Type the Google address of your calendar first.")
	refused(`{"id": "google-drive", "on": ["ask about a file"], "value": "https://example.com"}`, 400, "That is not the link of a file in Google Drive.")
	refused(`{"id": "gmail", "on": ["count unread mail"]}`, 400, "The suggested actions are gone. Suggest them again.")
	list := `{"id": "google-drive", "on": ["list recent files"]}`
	it.list(t)
	it.d.Settings.FakeAgent = "" // the real one, disconnected right after a look
	refused(list, 409, "Claude Code is not connected on this device.")
	if code, body, _ := it.call(t, "GET", "/local/v1/integrations", "", nil); code != 409 || strings.TrimSpace(body) != "Claude Code is not connected on this device." {
		t.Errorf("not connected: %d %s", code, body)
	}
	if _, err := os.Stat("/usr/bin/sandbox-exec"); err == nil { // connected, but the test's claude is a script
		writePrivate(filepath.Join(it.d.Settings.Home, "agents.json"), []byte(`{"claude-code": {"key_id": "key-1", "name": "hop"}}`))
		it.d.looked = connectorLook{}
		if code, body, _ := it.call(t, "GET", "/local/v1/integrations", "", nil); code != 500 || strings.TrimSpace(body) != agent.ErrNotNative.Error() {
			t.Errorf("not the native install: %d %s", code, body)
		}
	}
	it.script(t, "")
	ended, stop := context.WithCancel(context.Background())
	stop()
	it.d.work = ended
	refused(list, 409, "hop is starting again on this Mac. Try again in a moment.")
	if len(it.f.proposalIns) != 0 {
		t.Fatal("a refused click sent a proposal")
	}
}

// Claude Code with no connector at all: nothing to suggest.
func TestIntegrations_NoConnector(t *testing.T) {
	it := newIntegrationTest(t, "")
	p := filepath.Join(t.TempDir(), "agent.json")
	os.WriteFile(p, []byte(`{"connectors": [{"name": "hop", "status": "connected"}]}`), 0o600)
	it.d.Settings.FakeAgent = p
	if got := it.list(t); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

// A sign out, a Change server or a quit in the middle keeps and sends nothing.
func TestIntegration_StopsWithTheWork(t *testing.T) {
	it := newIntegrationTest(t, `, "custom": [{"when": "find a free slot", "sleep_seconds": 30}]`)
	ctx, stop := context.WithCancel(context.Background())
	it.d.work = ctx
	it.add(t, clickMaya)
	if s := it.list(t)["google-calendar"].State; s != "adding" {
		t.Fatalf("%s", s)
	}
	stop()
	if l := it.settled(t, "google-calendar"); l.State != "offer" || len(it.f.proposalIns) != 0 {
		t.Fatalf("%+v, %d proposals", l, len(it.f.proposalIns))
	}
}

// A list asked for before a click, and answered after it, knows of the click;
// a poll does not wait for a look that runs; and an approval counts while the
// hop folder is missing.
func TestIntegration_ALookThatIsSlow(t *testing.T) {
	it := newIntegrationTest(t, `, "listing_seconds": 0.5, "custom": [{"when": "find a free slot", "sleep_seconds": 1}]`)
	older := make(chan string, 1)
	go func() { older <- it.list(t)["google-calendar"].State }()
	time.Sleep(100 * time.Millisecond)
	os.RemoveAll(it.d.folder())
	it.add(t, clickMaya)
	if s := <-older; s != "adding" {
		t.Fatalf("the list from before the click: %s", s)
	}
	it.d.lookMu.Lock() // a look that runs
	from := time.Now()
	if s := it.list(t)["google-calendar"].State; s != "adding" || time.Since(from) > 300*time.Millisecond {
		t.Fatalf("a poll: %s after %s", s, time.Since(from))
	}
	it.d.lookMu.Unlock()
	if l := it.settled(t, "google-calendar"); l.State != "added" {
		t.Fatalf("%+v", l)
	}
}
