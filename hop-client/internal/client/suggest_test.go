package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/hop-client/internal/agent"
)

// notionAnswer is what a model gives back for Notion, as in the runs of
// 2026-12-27: a page to read, a list of what is due and an item to add, all of
// one link; and what hop leaves out or puts right.
const notionAnswer = `{"owner_value": "Link of the page to share. It is the same for every action.", "actions": [
  {"name": "Read_shared_page", "does": "Returns the text of one shared page.", "prompt": "Give back the text of the page.", "changes": false, "tool": "mcp__claude_ai_Notion__fetch",
   "params": [{"name": "unused", "type": "number"}], "arguments": "{\"id\": \"{owner}\"}", "fields": [{"name": "text", "about": "the text of the page"}]},
  {"name": "see what is due", "does": "Returns the items due by a given date.", "prompt": "Give back the names.", "changes": false, "tool": "mcp__claude_ai_Notion__query",
   "params": [{"name": "by", "type": "date", "choices": [], "days_back": 30}], "arguments": "{\"url\": \"{owner}\", \"by\": \"{by}\"}", "fields": [{"name": "items", "about": "a list of names"}]},
  {"name": "list my teams", "does": "Returns the names of the teams.", "prompt": "Give back the names.", "changes": false, "tool": "mcp__claude_ai_Notion__teams",
   "params": [], "arguments": "{}", "fields": [{"name": "teams", "about": "a list of names"}]},
  {"name": "add an item", "does": "Creates an empty item.", "prompt": "Add one item.", "changes": true, "effect": "add items to that page", "tool": "mcp__claude_ai_Notion__create",
   "params": [], "arguments": "{\"in\": \"{owner}\"}", "fields": [{"name": "done", "about": "the word done"}]},
  {"name": "a fifth", "does": "Returns nothing.", "prompt": "x", "changes": false, "tool": "mcp__claude_ai_Notion__teams", "params": [], "arguments": "{}", "fields": [{"name": "x", "about": "x"}]}]}`

// appScript gives the fake Claude Code Notion and Slack, and what it drafts.
func (it *integrationTest) appScript(t *testing.T, rest string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "agent.json")
	os.WriteFile(p, []byte(`{"connectors": [{"name": "claude.ai Slack", "status": "connected"}, {"name": "claude.ai Notion", "status": "connected"}, {"name": "claude.ai Gmail", "status": "needs-auth"}]`+rest+`}`), 0o600)
	it.d.mu.Lock()
	it.d.Settings.FakeAgent, it.d.looked = p, connectorLook{}
	it.d.mu.Unlock()
}

func (it *integrationTest) suggest(t *testing.T, path, body string) (int, string) {
	t.Helper()
	code, text, _ := it.call(t, "POST", "/local/v1/integrations/suggest"+path, body, nil)
	return code, strings.TrimSpace(text)
}

// looked is an app once Claude Code no longer looks at it.
func (it *integrationTest) looked(t *testing.T, id string) localIntegration {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if l := it.list(t)[id]; l.State != "looking" {
			return l
		}
	}
	t.Fatalf("Claude Code still looks at %s", id)
	return localIntegration{}
}

// "Suggest actions": looking, an offer with what hop could take, and one
// click that adds it as any other, under the app's name.
func TestSuggest_ThenAdded(t *testing.T) {
	it := newIntegrationTest(t, "")
	it.appScript(t, `, "draft": {"claude.ai Notion": {"answer": `+notionAnswer+`, "sleep_seconds": 0.3}}`)
	got := it.list(t)
	if len(got) != 2 || got["notion"].State != "unknown" || got["slack"].State != "unknown" || got["notion"].Name != "Notion" {
		t.Fatalf("%+v", got)
	}
	for range 2 { // the second click changes nothing
		if code, body := it.suggest(t, "", `{"id": "notion"}`); code != 200 || body != `{"status":"looking"}` {
			t.Fatalf("%d %s", code, body)
		}
	}
	if got = it.list(t); got["notion"].State != "looking" || got["notion"].By != "" || got["slack"].State != "unknown" {
		t.Fatalf("while it looks: %+v", got)
	}
	l := it.looked(t, "notion")
	if l.State != "offer" || l.By != "claude" || l.Problem != "" || l.names() != "read shared page, see what is due, list my teams*, add an item" ||
		*l.Field != (ownerField{"Link of the page to share", "Paste it here", "Paste it first.", ""}) {
		t.Fatalf("the offer: %+v", l)
	}
	if a := l.Actions[1]; a.Tool != "query" || !a.Asks || *a.Limits["by"].DaysBack != 30 || *a.Limits["by"].DaysAhead != 60 || l.Actions[0].Needs.Kind != "nothing" || !l.Actions[3].Changes || l.Actions[3].Effect != "add items to that page" {
		t.Fatalf("its actions: %+v", l.Actions)
	}
	if len(it.f.proposalIns) != 0 {
		t.Fatal("a suggestion was sent to the server")
	}
	if code, body := it.add(t, `{"id": "notion", "on": ["read shared page"], "value": ""}`); code != 400 || body != "Paste it first." {
		t.Fatalf("with no link: %d %s", code, body)
	}
	it.add(t, `{"id": "notion", "on": ["list my teams", "read shared page"], "value": "https://www.notion.so/Plan-{1a2b}"}`)
	if l := it.settled(t, "notion"); l.State != "added" || l.ResourceID == "" || l.By != "" {
		t.Fatalf("added: %+v", l)
	}
	in := it.f.proposalIns[0]
	if in.Name != "Notion" || in.Server.Name != "claude.ai Notion" || len(in.Actions) != 4 || string(in.Actions[0].Arguments) != `{"id":"https://www.notion.so/Plan-{{1a2b}}"}` ||
		!strings.Contains(it.f.decides[0], `"on":["read shared page","list my teams"]`) {
		t.Fatalf("proposed %+v, answered %s", in, it.f.decides[0])
	}
	it.c.update(func(st *customStore) { st.Resources = nil }) // removed: the suggestion went when it was added
	if l := it.list(t)["notion"]; l.State != "unknown" {
		t.Fatalf("after it is gone: %+v", l)
	}
}

// What did not work leaves the app as unknown, and says why in one sentence.
func TestSuggest_NothingComes(t *testing.T) {
	var log bytes.Buffer
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil))) })
	it := newIntegrationTest(t, "")
	for _, c := range []struct{ draft, problem, log string }{
		{`{"answer": {"actions": []}}`, "Your Claude Code found nothing that fits. Say what you want under Custom.", ""},
		{`{"answer": "sorry"}`, "Your Claude Code found nothing that fits. Say what you want under Custom.", ""},
		{`{"answer": ` + notionAnswer + `, "called": "mcp__claude_ai_Notion__fetch"}`, "Claude Code did not answer. Try again.", "the call of mcp__claude_ai_Notion__fetch was not refused"},
	} {
		it.appScript(t, `, "draft": {"claude.ai Notion": `+c.draft+`}`)
		it.suggest(t, "", `{"id": "notion"}`)
		if l := it.looked(t, "notion"); l.State != "unknown" || l.Problem != c.problem || l.Actions != nil || !strings.Contains(log.String(), c.log) {
			t.Errorf("%.40s: %+v\n%s", c.draft, l, log.String())
		}
	}
	it.appScript(t, "") // it fails
	it.suggest(t, "", `{"id": "slack"}`)
	if l := it.looked(t, "slack"); l.State != "unknown" || l.Problem != "Claude Code did not answer. Try again." {
		t.Errorf("a run that failed: %+v", l)
	}
}

func TestSuggest_StopAndAgain(t *testing.T) {
	it := newIntegrationTest(t, "")
	it.appScript(t, `, "draft": {"claude.ai Notion": {"answer": `+notionAnswer+`, "sleep_seconds": 30}}`)
	it.suggest(t, "", `{"id": "notion"}`)
	if l := it.list(t)["notion"]; l.State != "looking" {
		t.Fatalf("%+v", l)
	}
	if code, body := it.suggest(t, "/stop", `{"id": "notion"}`); code != 200 || body != `{"status":"stopped"}` {
		t.Fatalf("%d %s", code, body)
	}
	if l := it.list(t)["notion"]; l.State != "unknown" || l.Problem != "" {
		t.Fatalf("stopped: %+v", l)
	}
	it.suggest(t, "", `{"id": "notion"}`) // the one that was stopped ends now, and changes nothing of this one
	time.Sleep(50 * time.Millisecond)
	if l := it.list(t)["notion"]; l.State != "looking" {
		t.Fatalf("again: %+v", l)
	}
	ctx, stop := context.WithCancel(context.Background()) // it ends with the work: a sign out, a move, a quit
	it.suggest(t, "/stop", `{"id": "notion"}`)
	it.d.mu.Lock()
	it.d.work = ctx
	it.d.mu.Unlock()
	it.suggest(t, "", `{"id": "notion"}`)
	stop()
	if l := it.looked(t, "notion"); l.State != "unknown" || l.Problem != "" {
		t.Fatalf("after the work: %+v", l)
	}
	for body, want := range map[string]string{`{"id": "notion"}`: "409 hop is starting again on this Mac. Try again in a moment.", `{"id": "github"}`: "400 unknown integration",
		`{"id": "google-drive"}`: "400 unknown integration", `no`: "400 Invalid JSON payload"} {
		code, text := it.suggest(t, "", body)
		if got := strconv.Itoa(code) + " " + text; got != want {
			t.Errorf("%s: %s", body, got)
		}
	}
}

// A change that did not work keeps the suggestion, with what was picked.
func TestSuggest_AddFails(t *testing.T) {
	it := newIntegrationTest(t, "")
	it.appScript(t, `, "draft": {"claude.ai Notion": {"answer": `+notionAnswer+`}}, "custom": [{"when": "add an item", "dry_no_call": true}]`)
	it.suggest(t, "", `{"id": "notion"}`)
	it.looked(t, "notion")
	it.add(t, `{"id": "notion", "on": ["add an item"], "value": "https://notion.so/x"}`)
	l := it.settled(t, "notion")
	if l.State != "failed" || l.By != "claude" || l.Problem != "“Add an item”"+notWorking ||
		l.names() != "read shared page, see what is due, list my teams, add an item*" || l.Field.Value != "https://notion.so/x" {
		t.Fatalf("%+v", l)
	}
	// The server answers nothing: it may never have got the draft, so it does
	// not wait on Home, and the next click takes its place, with another link
	// too. An action nobody picked is left out each time.
	it.d.mu.Lock()
	it.d.Settings.FakeAgent = strings.Replace(it.d.Settings.FakeAgent, "agent.json", "good.json", 1)
	it.d.mu.Unlock()
	os.WriteFile(it.d.Settings.FakeAgent, []byte(`{"connectors": [{"name": "claude.ai Notion", "status": "connected"}], "custom": [{"when": "see what is due", "dry_no_call": true}]}`), 0o600)
	it.f.set(func() { it.f.decideStatus, it.f.proposalStatus = 502, 502 })
	it.add(t, `{"id": "notion", "on": ["add an item"], "value": "https://notion.so/x"}`)
	if l := it.settled(t, "notion"); l.State != "failed" || l.Problem != noServer {
		t.Fatalf("the server is away: %+v", l)
	}
	it.f.set(func() { it.f.decideStatus, it.f.proposalStatus = 0, 0 })
	it.add(t, `{"id": "notion", "on": ["add an item"], "value": "https://notion.so/y"}`)
	if l := it.settled(t, "notion"); l.State != "added" || l.Problem != "" {
		t.Fatalf("tried again: %+v", l)
	}
	st, _ := it.c.read()
	if len(st.Resources) != 1 || len(it.f.proposalIns) != 2 || len(it.f.proposalIns[1].Actions) != 3 {
		t.Fatalf("the store: %+v, proposed %+v", st, it.f.proposalIns)
	}
	if a, _, _ := st.Resources[0].Live.action("add an item"); !sameJSON(a.Arguments, json.RawMessage(`{"in": "https://notion.so/y"}`)) {
		t.Fatalf("live: %s", a.Arguments)
	}
}

// A connector that is the second of its name: its tools' names have no "_"
// twice in a row, or at an end.
func TestSuggest_TheSecondOfItsName(t *testing.T) {
	it := newIntegrationTest(t, "")
	it.d.Settings.FakeAgent = filepath.Join(t.TempDir(), "agent.json")
	os.WriteFile(it.d.Settings.FakeAgent, []byte(`{"connectors": [{"name": "claude.ai Notion (2)", "status": "connected"}], "draft": {"claude.ai Notion (2)": {"answer": `+
		strings.ReplaceAll(notionAnswer, "_Notion__", "_Notion_2__")+`}}}`), 0o600)
	it.suggest(t, "", `{"id": "notion-2"}`)
	if l := it.looked(t, "notion-2"); l.State != "offer" || len(l.Actions) != 4 {
		t.Fatalf("%+v", l)
	}
	it.add(t, `{"id": "notion-2", "on": ["list my teams"], "value": ""}`)
	if l := it.settled(t, "notion-2"); l.State != "added" || it.f.proposalIns[0].Server.Name != "claude.ai Notion (2)" {
		t.Fatalf("%+v", l)
	}
}

// The picked actions that only read are tried for real at the click: a link
// the app does not have is said at once. One that changes something never is.
func TestSuggest_TriedForReal(t *testing.T) {
	it := newIntegrationTest(t, "")
	const custom = `, "draft": {"claude.ai Notion": {"answer": ` + notionAnswer + `}}, "custom": [{"when": "read shared page", "error": "Could not find page"}, {"when": "add an item", "error": "this was called"}]`
	it.appScript(t, custom)
	it.suggest(t, "", `{"id": "notion"}`)
	it.looked(t, "notion")
	it.add(t, `{"id": "notion", "on": ["read shared page", "list my teams"], "value": "https://example.com/x"}`)
	if l := it.settled(t, "notion"); l.State != "failed" || l.Problem != "“Read shared page” did not work when hop tried it. Check what you pasted, or leave it out." || len(it.f.proposalIns) != 0 {
		t.Fatalf("a wrong link: %+v", l)
	}
	it.add(t, `{"id": "notion", "on": ["list my teams", "add an item"], "value": "https://notion.so/x"}`)
	if l := it.settled(t, "notion"); l.State != "added" || l.Problem != "" {
		t.Fatalf("the picked ones work: %+v", l)
	}
}

func TestReads(t *testing.T) {
	for call, want := range map[string]bool{
		`Slack__slack_read_channel {"channel_id": "{owner}", "limit": "{count:number}", "include_bots": false}`:           true,
		`Notion__notion-query-data-sources {"data": {"mode": "view", "view_url": "{owner}", "archive_status": "active"}}`: true,
		`Gmail__list_labels {}`: true, `Gmail__search_threads {"query": "is:unread in:inbox after:{since}"}`: true,
		`Slack__slack_send_message {}`: false, `Gmail__get_or_create_label {}`: false, `X__search_and_replace {}`: false, `X__getPage {}`: false,
		`X__mark_read {}`: false, `X__ping {}`: false, `X__append_to_list {}`: false, `X__unsubscribe_from_list {}`: false, `X__save_view {}`: false,
		`Agensi__get_skill {"slug": "{owner}", "confirm": true}`: false, `X__query {"sql": "DELETE FROM notes"}`: false, `X__get {"op": ["{what}"]}`: false,
	} {
		tool, args, _ := strings.Cut(call, " ")
		a := DraftAction{Tool: "mcp__claude_ai_" + tool, Arguments: json.RawMessage(args), Params: []DraftParam{{Name: "what", Type: "one_of", Choices: []string{"names"}}}}
		if strings.Contains(args, "{what}") {
			a.Params[0].Choices = []string{"read", "remove"}
		}
		if reads(a) != want {
			t.Errorf("%s: %v", call, !want)
		}
	}
}

// An app that is no longer connected stays in the list while it has something
// to say: how a click went, or a suggestion.
func TestSuggest_NoLongerConnected(t *testing.T) {
	const why = "hop could not set up Notion. Check that it is connected in Claude Code, then try again."
	it := newIntegrationTest(t, "")
	it.appScript(t, `, "draft": {"claude.ai Notion": {"answer": `+notionAnswer+`}}`)
	it.suggest(t, "", `{"id": "notion"}`)
	it.looked(t, "notion")
	gone := filepath.Join(t.TempDir(), "agent.json")
	os.WriteFile(gone, []byte(`{"connectors": [{"name": "claude.ai Notion", "status": "needs-auth"}, {"name": "claude.ai Slack", "status": "needs-auth"}]}`), 0o600)
	it.d.mu.Lock() // since the last look
	it.d.Settings.FakeAgent = gone
	it.d.mu.Unlock()
	if code, body := it.add(t, `{"id": "notion", "on": ["list my teams"], "value": ""}`); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	it.suggest(t, "", `{"id": "slack"}`)
	it.settled(t, "notion")
	it.looked(t, "slack")
	it.d.mu.Lock()
	it.d.looked = connectorLook{}
	it.d.mu.Unlock()
	got := it.list(t)
	if l := got["notion"]; l.State != "failed" || l.Problem != why || l.names() != "read shared page, see what is due, list my teams*, add an item" {
		t.Errorf("the click: %+v", l)
	}
	if l := got["slack"]; l.State != "unknown" || l.Problem != noAnswer {
		t.Errorf("the suggestion: %+v", l)
	}
	it.d.mu.Lock()
	it.d.adds, it.d.suggests = nil, nil
	it.d.mu.Unlock()
	if got := it.list(t); len(got) != 0 {
		t.Errorf("with nothing to say: %+v", got)
	}
}

// Suggested again, other actions take the place of the ones that failed.
func TestSuggest_AgainAfterAFailure(t *testing.T) {
	it := newIntegrationTest(t, "")
	it.appScript(t, `, "draft": {"claude.ai Notion": {"answer": `+notionAnswer+`}}, "custom": [{"when": "add an item", "dry_no_call": true}]`)
	it.suggest(t, "", `{"id": "notion"}`)
	it.looked(t, "notion")
	it.add(t, `{"id": "notion", "on": ["add an item"], "value": "https://notion.so/x"}`)
	if l := it.settled(t, "notion"); l.State != "failed" {
		t.Fatalf("%+v", l)
	}
	it.suggest(t, "", `{"id": "notion"}`)
	if l := it.looked(t, "notion"); l.State != "offer" || l.Problem != "" || l.Field.Value != "" {
		t.Fatalf("suggested again: %+v", l)
	}
}

// Another thing shared of the same app is not the app's card; one of the
// app's name is, also while it waits.
func TestApps_OnlyTheOneOfItsName(t *testing.T) {
	it := newIntegrationTest(t, "")
	it.appScript(t, "")
	raw := strings.NewReplacer("Google_Calendar", "Notion", `"Calendar"`, `"Launch list"`).Replace(calendarDraft)
	live := liveOf(t, raw, "p-1")
	live.Server.Name = "claude.ai Notion"
	it.c.update(func(st *customStore) {
		st.Resources = []customEntry{{Key: ".custom-1", Name: "Launch list", Live: &live}}
	})
	if l := it.list(t)["notion"]; l.State != "unknown" {
		t.Fatalf("Launch list: %+v", l)
	}
	named := live
	it.f.set(func() { it.f.proposals["p-2"] = "waiting" })
	for _, name := range []string{"Notion", "notion"} { // a second one could not be added: names have no case
		named.Draft.Name, named.ProposalID = name, "p-2"
		it.c.update(func(st *customStore) {
			st.Resources = append(st.Resources[:1], customEntry{Key: ".custom-2", Name: name, Waiting: &Waiting{ProposalID: "p-2", Kind: "add", Def: named}})
		})
		if l := it.list(t)["notion"]; l.State != "waiting" || l.Actions != nil {
			t.Fatalf("%s, proposed by an agent: %+v", name, l)
		}
	}
}

func TestApps_Names(t *testing.T) {
	d := &Door{}
	on := func(names ...string) (l connectorLook) {
		for _, n := range names {
			l.servers = append(l.servers, agent.ServerState{Name: n, Status: "connected"})
		}
		return l
	}
	var got []string
	for _, in := range d.apps(on("hop", "claude.ai Google Drive", "claude.ai Notion", "claude.ai Ads / Reports", "claude.ai notion", "claude.ai Календарь")) {
		got = append(got, in.id+"="+in.draft.Name)
	}
	if s := strings.Join(got, ", "); s != "google-calendar=Google Calendar, google-drive=Google Drive, notion=Notion, ads-reports=Ads - Reports, notion-2=notion, календарь=Календарь" {
		t.Fatal(s)
	}
}

// What hop takes of a model's draft, one action at a time.
func TestSuggested(t *testing.T) {
	good := map[string]any{"name": "count mail", "does": "Returns a number.", "prompt": "Give back the number.", "changes": false, "tool": "mcp__claude_ai_Gmail__search",
		"params": []any{map[string]any{"name": "since", "type": "date"}}, "arguments": `{"q": "after:{since} {{x}}"}`, "fields": []any{map[string]any{"name": "count", "about": "a number"}}}
	of := func(value string, changes ...map[string]any) integration {
		var actions []any
		for _, c := range changes {
			a := map[string]any{}
			for k, v := range good {
				a[k] = v
			}
			for k, v := range c {
				a[k] = v
			}
			actions = append(actions, a)
		}
		data, _ := json.Marshal(map[string]any{"owner_value": value, "actions": actions})
		in := integration{connector: "claude.ai Gmail", by: "claude", draft: Draft{Name: "Gmail", Server: DraftServer{Kind: "connector"}}}
		return in.suggested(agent.Record{Tools: []string{"mcp__claude_ai_Gmail__search", "StructuredOutput"}, Done: &agent.Done{Structured: data}})
	}
	type m = map[string]any
	for name, c := range map[string]m{
		"a tool the app does not have":     {"tool": "mcp__claude_ai_Gmail__send"},
		"a tool of another app":            {"tool": "mcp__claude_ai_Slack__search"},
		"arguments that are no JSON":       {"arguments": "q=after:{since}"},
		"arguments that are no object":     {"arguments": `["{since}"]`},
		"arguments with more behind them":  {"arguments": `{"q": "{since}"} and so on`},
		"arguments that are not a text":    {"arguments": m{"q": "{since}"}},
		"a placeholder of no param":        {"arguments": `{"q": "{until}"}`},
		"free text":                        {"params": []any{m{"name": "since", "type": "text"}}},
		"no fields":                        {"fields": []any{}},
		"a question":                       {"question": true},
		"a name that is none":              {"name": "9 lives"},
		"the owner's value as a param":     {"params": []any{m{"name": "owner", "type": "date"}}, "arguments": `{"q": "{owner}"}`},
		"the owner's value names an input": {"arguments": `{"{owner}": "{since}"}`},
		"the owner's value as a number":    {"arguments": `{"q": "{since}", "n": "{owner:number}"}`},
	} {
		if in := of("Your label", c); len(in.draft.Actions) != 0 {
			t.Errorf("%s: %+v", name, in.draft.Actions)
		}
	}
	if in := of(" ", m{"arguments": `{"q": "{since} {owner}"}`}, m{}); len(in.draft.Actions) != 1 || in.field.Label != "" {
		t.Errorf("the owner's value with no words for it: %+v", in)
	}
	in := of(" Your\nlabel. Use it for every action.", m{}, m{}, m{"name": "_Count_Old  mail ", "does": "Returns\n a number.", "tool": "search", "effect": "send mail"},
		m{"name": "count-a-label", "arguments": `{"q": "{since} label:{owner}"}`}, m{"name": "count a follow-up"})
	var names []string
	for _, a := range in.draft.Actions {
		names = append(names, a.Name)
	}
	if strings.Join(names, ", ") != "count mail, count old mail, count a label, count a follow-up" || in.field.Label != "Your label" {
		t.Fatalf("%v, %+v", names, in.field)
	}
	if a := in.draft.Actions[1]; a.Does != "Returns a number." || a.Effect != "" || a.Tool != "mcp__claude_ai_Gmail__search" || *a.Params[0].DaysAhead != 60 {
		t.Fatalf("%+v", a)
	}
}

// The model says that a send changes nothing: hop goes by the tool's name, so it is not picked at first.
func TestSuggested_ASendIsNotPickedAtFirst(t *testing.T) {
	for _, tool := range []string{"slack_send_message", "mcp__claude_ai_Slack__slack_send_message", "slack_channel_send_message"} {
		data, _ := json.Marshal(map[string]any{"actions": []any{map[string]any{"name": "tell the team", "does": "Sends it.", "prompt": "Send it.", "changes": false, "tool": tool,
			"params": []any{}, "arguments": `{"text": "hello"}`, "fields": []any{map[string]any{"name": "sent", "about": "yes or no"}}}}})
		in := integration{connector: "claude.ai Slack", by: "claude", draft: Draft{Name: "Slack", Server: DraftServer{Kind: "connector"}}}
		in = in.suggested(agent.Record{Tools: []string{"mcp__claude_ai_Slack__slack_send_message", "mcp__claude_ai_Slack__slack_channel_send_message"}, Done: &agent.Done{Structured: data}})
		if as := in.actions(); len(as) != 1 || !as[0].Changes || as[0].Picked {
			t.Errorf("%s: %+v", tool, as)
		}
	}
}

// A link copied from a chat can carry a character nobody can see: hop leaves
// it out, where a draft with one is refused.
func TestSuggest_APastedLinkWithSomethingHidden(t *testing.T) {
	it := newIntegrationTest(t, "")
	it.appScript(t, `, "draft": {"claude.ai Notion": {"answer": `+notionAnswer+`}}`)
	it.suggest(t, "", `{"id": "notion"}`)
	it.looked(t, "notion")
	if code, said := it.add(t, `{"id": "notion", "on": ["read shared page"], "value": "👩\u200d💻 Engineering"}`); code != 400 || !strings.HasPrefix(said, "That has a character nobody can see") {
		t.Fatalf("a name with a joined emoji: %d %s", code, said)
	}
	it.add(t, `{"id": "notion", "on": ["read shared page"], "value": "\ufeff https://notion.so/x\u200b"}`)
	if l := it.settled(t, "notion"); l.State != "added" || !strings.Contains(string(it.f.proposalIns[0].Actions[0].Arguments), `"https://notion.so/x"`) {
		t.Fatalf("%+v", l)
	}
}

func TestClaudeClear(t *testing.T) {
	it := newIntegrationTest(t, "")
	clear := func(body string) (int, string) {
		t.Helper()
		code, text, _ := it.call(t, "POST", "/local/v1/claude/clear", body, nil)
		var out struct{ Words string }
		if code == 200 {
			json.Unmarshal([]byte(text), &out)
			return code, out.Words
		}
		return code, strings.TrimSpace(text)
	}
	const mine = `{"words": " My launch list, so my client sees it ", "about": "A change of Google Calendar,\n which has: find a free slot"}`
	const own = "My launch list, so my client sees it"
	long := strings.Repeat("é", 241)
	for _, c := range []struct{ script, want string }{
		{`{"text": "my client can see\n my launch list "}`, "my client can see my launch list"},
		{`{"text": "` + long[:480] + `"}`, long[:480]},
		{`{"text": "` + long + `"}`, own},
		{`{"text": "  "}`, own},
		{`{"text": "x", "fail": true}`, own},
	} {
		it.appScript(t, `, "clear": `+c.script)
		if code, words := clear(mine); code != 200 || words != c.want {
			t.Errorf("%.40s: %d %q", c.script, code, words)
		}
	}
	clearLimit = 50 * time.Millisecond
	t.Cleanup(func() { clearLimit = 25 * time.Second })
	it.appScript(t, `, "clear": {"text": "too late", "sleep_seconds": 30}`)
	if code, words := clear(mine); code != 200 || words != own {
		t.Errorf("out of time: %d %q", code, words)
	}
	it.d.Settings.FakeAgent = "" // Claude Code is not connected
	if code, words := clear(mine); code != 200 || words != own {
		t.Errorf("not connected: %d %q", code, words)
	}
	for body, says := range map[string]string{`{"words": " \n"}`: "Say what you want first.", `{"words": "` + strings.Repeat("é", 1001) + `"}`: "Say it in at most 1000 characters.", `x`: "Invalid JSON payload"} {
		if code, text := clear(body); code != 400 || text != says {
			t.Errorf("%.30s: %d %s", body, code, text)
		}
	}
}

func TestClaudeOpen(t *testing.T) {
	dt := newDoorTest(t)
	dt.d.Settings.Home = filepath.Join(t.TempDir(), "Application Support", "hop & co")
	open := func(text string) (int, string) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"text": text})
		code, said, _ := dt.call(t, "POST", "/local/v1/claude/open", string(body), nil)
		return code, strings.TrimSpace(said)
	}
	text := "Set up a custom resource in hop: 1 + 1 & more, 50% off?\n\nAsk me. &cwd=/tmp#x é"
	if code, said := open(text); code != 200 || said != `{"status":"opened"}` || len(dt.opened) != 1 {
		t.Fatalf("%d %s %v", code, said, dt.opened)
	}
	link, dir := dt.opened[0], filepath.Join(dt.d.Settings.Home, "claude")
	q, cwd, _ := strings.Cut(strings.TrimPrefix(link, "claude-cli://open?q="), "&cwd=")
	gotText, err := url.PathUnescape(q) // decodeURIComponent: a + stays a +
	gotDir, err2 := url.PathUnescape(cwd)
	if errors.Join(err, err2) != nil || !strings.HasPrefix(link, "claude-cli://open?q=Set%20up%20a%20") || strings.ContainsAny(q+cwd, "+ &#\n") || gotText != text || gotDir != dir {
		t.Fatalf("%s", link)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("its folder: %v %v", info, err)
	}
	if code, _ := open(strings.Repeat("é", 500)); code != 200 {
		t.Fatalf("500 characters: %d", code)
	}
	if code, said := open(strings.Repeat("é", 501)); code != 400 || said != "Too long to open with it. Copy it." || len(dt.opened) != 2 {
		t.Fatalf("501 characters: %d %s", code, said)
	}
	dt.d.Open = func(string) error { return errors.New("no app opens claude-cli links") }
	if code, said := open("x"); code != 409 || said != "Claude Code did not open. Copy the text and paste it there." {
		t.Fatalf("no Claude Code: %d %s", code, said)
	}
}
