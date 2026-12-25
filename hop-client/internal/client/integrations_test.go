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
	"strings"
	"testing"
	"time"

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
	if err := json.Unmarshal([]byte(body), &out); code != 200 || err != nil || len(out.Integrations) != 2 {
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

// Every draft of hop's own passes the checks a draft of Claude Code passes,
// changes nothing, takes no free text, and fills to the exact call.
func TestIntegrations_DraftsAndTheirCalls(t *testing.T) {
	values := map[string]string{"day": "2026-12-31", "length": "30", "kind": "spreadsheet", "changed_since": "2026-12-01"}
	want := map[string]string{
		"find a free slot":       `{"attendeeEmails":["maya+work@example.com"],"durationMinutes":30,"endTime":"2027-01-01T00:00:00","preferences":{"pageSize":20},"startTime":"2026-12-31T00:00:00"}`,
		"read event titles":      `{"endTime":"2027-01-01T00:00:00","orderBy":"startTime","pageSize":20,"startTime":"2026-12-31T00:00:00"}`,
		"list recent files":      `{"excludeContentSnippets":true,"orderBy":"modifiedTime desc","pageSize":20,"query":"owner = 'me' and mimeType != 'application/vnd.google-apps.folder'"}`,
		"find files of one kind": `{"excludeContentSnippets":true,"orderBy":"modifiedTime desc","pageSize":20,"query":"owner = 'me' and mimeType = 'application/vnd.google-apps.spreadsheet' and modifiedTime >= '2026-12-01T00:00:00Z'"}`,
	}
	seen := 0
	for _, in := range integrationsOf("maya+work@example.com") {
		if problem := checkDraft(&in.draft); problem != "" {
			t.Errorf("%s: %s", in.id, problem)
		}
		part, _, _ := splitTool(in.draft.Actions[0].Tool)
		if part != shownPart(in.connector()) {
			t.Errorf("%s: its tools are of %s, its connector is %s", in.id, part, in.connector())
		}
		for _, a := range in.draft.Actions {
			seen++
			filled, err := fill(a, values)
			if got := sortedJSON(filled); err != nil || !sameJSON(filled, json.RawMessage(want[a.Name])) {
				t.Errorf("%s: %s %v\nwant %s", a.Name, got, err, want[a.Name])
			}
			if a.Changes || answers[a.answer] == nil || len(a.Fields) != 1 {
				t.Errorf("%s changes something, or hop does not write its one field: %+v", a.Name, a)
			}
		}
	}
	if seen != len(want) {
		t.Fatalf("%d actions, want %d", seen, len(want))
	}
}

// One click: the draft is tried, sent, approved by that click and registered
// with its actions. The offer shows what the click approves.
func TestIntegration_OneClick(t *testing.T) {
	it := newIntegrationTest(t, `, "custom": [{"when": "find a free slot", "sleep_seconds": 0.3, "other_tools": ["create_event"]}]`)
	got := it.list(t)
	cal, drive := got["google-calendar"], got["google-drive"]
	if cal.State != "offer" || cal.Name != "Google Calendar" || cal.Account == nil || *cal.Account != "maya@example.com" ||
		len(cal.Actions) != 2 || cal.Actions[0].Prompt == "" || !strings.Contains(string(cal.Actions[0].Arguments), "maya@example.com") || cal.Actions[0].Limits["day"].DaysAhead == nil {
		t.Fatalf("the calendar's offer: %+v", cal)
	}
	if drive.State != "not_connected" || drive.Account != nil || len(drive.Actions) != 2 {
		t.Fatalf("a Drive that Claude Code is not signed in to: %+v", drive)
	}
	for range 2 { // the second click changes nothing
		if code, body := it.add(t, `{"id": "google-calendar", "account": "maya@example.com"}`); code != 200 || body != `{"status":"adding"}` {
			t.Fatalf("add: %d %s", code, body)
		}
	}
	if s := it.list(t)["google-calendar"].State; s != "adding" {
		t.Fatalf("while it is set up: %s", s)
	}
	if l := it.settled(t, "google-calendar"); l.State != "added" || l.Problem != "" || l.Actions != nil || *l.Account != "maya@example.com" {
		t.Fatalf("after the click: %+v", l)
	}
	it.f.mu.Lock()
	defer it.f.mu.Unlock()
	if len(it.f.proposalIns) != 1 || len(it.f.decides) != 1 {
		t.Fatalf("%d proposals, %d answers", len(it.f.proposalIns), len(it.f.decides))
	}
	in := it.f.proposalIns[0]
	if want := `{"answer":"approve","proposal_id":"` + in.ID + `"}`; strings.TrimSpace(it.f.decides[0]) != want {
		t.Fatalf("answered %s, want %s", it.f.decides[0], want)
	}
	if in.Name != "Google Calendar" || in.Kind != "add" || in.Server != (wire.ProposalServer{Kind: "connector", Name: "claude.ai Google Calendar"}) {
		t.Fatalf("proposed %+v", in)
	}
	i := slices.IndexFunc(it.f.syncs[len(it.f.syncs)-1], func(r wire.ClientResource) bool { return r.Proposal == in.ID })
	if i < 0 {
		t.Fatal("it was added before it was registered")
	}
	if r := it.f.syncs[len(it.f.syncs)-1][i]; r.Kind != "custom" || len(r.Actions) != 2 {
		t.Fatalf("registered %+v", r)
	}
	live, ok := it.c.Live(in.Key)
	if !ok || !slices.Equal(live.Actions[0].OtherTools, []string{"mcp__claude_ai_Google_Calendar__create_event"}) {
		t.Fatalf("live: %+v", live)
	}
}

// A dry run that goes wrong sends nothing, says so in plain words and keeps
// the account the owner typed; a click tries again.
func TestIntegration_FailedThenTriedAgain(t *testing.T) {
	var log bytes.Buffer
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil))) })
	it := newIntegrationTest(t, `, "custom": [{"when": "read event titles", "dry_args": {"wrong": true}}]`)
	it.add(t, `{"id": "google-calendar", "account": "other@example.com"}`)
	l := it.settled(t, "google-calendar")
	if l.State != "failed" || l.Problem != "hop could not set up Google Calendar. Check that it is connected in Claude Code, then try again." ||
		*l.Account != "other@example.com" || !strings.Contains(string(l.Actions[0].Arguments), "other@example.com") {
		t.Fatalf("%+v", l)
	}
	if st, _ := it.c.read(); len(st.Resources) != 0 || len(it.f.proposalIns) != 0 {
		t.Fatalf("a failed one was kept: %+v", st)
	}
	if !strings.Contains(log.String(), "the dry run of read event titles called list_events with other arguments") || strings.Contains(log.String(), "example.com") {
		t.Fatalf("the log: %s", log.String())
	}
	it.script(t, "")
	it.add(t, `{"id": "google-calendar", "account": "other@example.com"}`)
	if l := it.settled(t, "google-calendar"); l.State != "added" || l.Problem != "" || *l.Account != "other@example.com" {
		t.Fatalf("tried again: %+v", l)
	}
}

// One set up for the wrong account is changed by a click with another; the
// same resource, so its switches and grants stay.
func TestIntegration_AnotherAccount(t *testing.T) {
	it := newIntegrationTest(t, "")
	for _, account := range []string{"wrong@example.com", "maya@example.com", "maya@example.com"} {
		it.add(t, `{"id": "google-calendar", "account": "`+account+`"}`)
		if l := it.settled(t, "google-calendar"); l.State != "added" || *l.Account != account {
			t.Fatalf("%s: %+v", account, l)
		}
	}
	ins := it.f.proposalIns
	if len(ins) != 2 || ins[1].Kind != "change" || ins[1].Key != ins[0].Key {
		t.Fatalf("proposed %+v", ins)
	}
	if st, _ := it.c.read(); len(st.Resources) != 1 {
		t.Fatalf("the store: %+v", st)
	}
	byClaude := liveOf(t, calendarDraft, "p-claude") // Claude Code's change waits on Home: a click never takes its place
	it.f.set(func() { it.f.proposals["p-claude"], it.f.proposalKeys["p-claude"] = "waiting", ins[0].Key })
	it.c.update(func(st *customStore) {
		st.Resources[0].Waiting = &Waiting{ProposalID: "p-claude", Kind: "change", Def: byClaude}
	})
	it.add(t, `{"id": "google-calendar", "account": "third@example.com"}`)
	if l := it.settled(t, "google-calendar"); l.State != "added" || l.Problem != "Claude Code is requesting to change Google Calendar. Answer that on Home first." || len(it.f.proposalIns) != 2 {
		t.Fatalf("over Claude Code's change: %+v", l)
	}
	it.c.update(func(st *customStore) { st.Resources[0].Waiting = nil })
	it.script(t, `, "custom": [{"when": "find a free slot", "dry_args": {}}]`) // a change that fails leaves the live one, and says so
	it.add(t, `{"id": "google-calendar", "account": "third@example.com"}`)
	if l := it.settled(t, "google-calendar"); l.State != "added" || l.Problem == "" || *l.Account != "maya@example.com" {
		t.Fatalf("a failed change: %+v", l)
	}
}

// When the server does not take the yes, the proposal waits on Home; when it
// did not take the draft either, the owner is told, and a click tries again.
func TestIntegration_TheServerDoesNotAnswer(t *testing.T) {
	it := newIntegrationTest(t, "")
	click := `{"id": "google-calendar", "account": "maya@example.com"}`
	it.f.set(func() { it.f.decideStatus, it.f.proposalStatus = http.StatusBadGateway, http.StatusBadGateway })
	it.add(t, click)
	if l := it.settled(t, "google-calendar"); l.State != "failed" || l.Problem != "The hop server did not answer. Try again in a moment." {
		t.Fatalf("%+v", l)
	}
	it.f.set(func() { it.f.proposalStatus = 0 })
	it.add(t, click)
	if l := it.settled(t, "google-calendar"); l.State != "waiting" || l.Problem != "" {
		t.Fatalf("%+v", l)
	}
	id := it.f.proposalIns[1].ID
	it.d.mu.Lock() // an old problem goes once it is solved
	it.d.adds[it.f.id+" google-calendar"] = adding{account: "maya@example.com", problem: "The hop server did not answer. Try again in a moment."}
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
	if l := got["google-calendar"]; l.State != "added" || l.Account != nil || l.Actions != nil || got["google-drive"].State != "not_connected" {
		t.Fatalf("%+v", got)
	}
	it.add(t, `{"id": "google-calendar", "account": "maya@example.com"}`)
	if l := it.settled(t, "google-calendar"); l.State != "added" || len(it.f.proposalIns) != 0 {
		t.Fatalf("added a second one: %+v, %d proposals", l, len(it.f.proposalIns))
	}
	it.c.update(func(st *customStore) {
		st.Resources = []customEntry{{Key: ".custom-2", Name: "Google Calendar", Live: &printer}}
	})
	it.add(t, `{"id": "google-calendar", "account": "maya@example.com"}`)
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
	it.add(t, `{"id": "google-calendar", "account": "maya@example.com"}`)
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
	refused(`{"id": "gmail"}`, 400, "unknown integration")
	refused(`not json`, 400, "Invalid JSON payload")
	for _, account := range []string{"", "maya", "{day}@example.com", `m\"@example.com`, "a@b@c"} {
		refused(`{"id": "google-calendar", "account": "`+account+`"}`, 400, "Type the address of the Google account this calendar is in.")
	}
	it.list(t)
	it.d.Settings.FakeAgent = "" // the real one, disconnected right after a look
	refused(`{"id": "google-drive"}`, 409, "Claude Code is not connected on this device.")
	if code, body, _ := it.call(t, "GET", "/local/v1/integrations", "", nil); code != 409 || strings.TrimSpace(body) != "Claude Code is not connected on this device." {
		t.Errorf("not connected: %d %s", code, body)
	}
	it.script(t, "")
	ended, stop := context.WithCancel(context.Background())
	stop()
	it.d.work = ended
	refused(`{"id": "google-drive"}`, 409, "hop is starting again on this Mac. Try again in a moment.")
	if len(it.f.proposalIns) != 0 {
		t.Fatal("a refused click sent a proposal")
	}
}

// A sign out, a Change server or a quit in the middle keeps and sends nothing.
func TestIntegration_StopsWithTheWork(t *testing.T) {
	it := newIntegrationTest(t, `, "custom": [{"when": "find a free slot", "sleep_seconds": 30}]`)
	ctx, stop := context.WithCancel(context.Background())
	it.d.work = ctx
	it.add(t, `{"id": "google-calendar", "account": "maya@example.com"}`)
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
	it.add(t, `{"id": "google-calendar", "account": "maya@example.com"}`)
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
