package client

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

const mcpScript = `{"answers": [],
  "connectors": [{"name": "claude.ai Google Calendar", "status": "connected"}, {"name": "claude.ai Gmail", "status": "connected"}],
  "custom": [
    {"when": "take your time", "sleep_seconds": 30},
    {"when": "take a moment", "sleep_seconds": 1},
    {"when": "a broken call", "dry_no_call": true},
    {"when": "find the free times", "fields": {"slots": "10:00 to 10:30"}, "other_tools": ["create_event", "list_events"]}]}`

// mcpTest is hop mcp on pipes, as Claude Code starts it.
type mcpTest struct {
	t    *testing.T
	f    *fakeServer
	s    Settings
	in   io.WriteCloser
	mu   sync.Mutex
	got  []map[string]any
	next int
	done chan error
}

func newMCPTest(t *testing.T, signedIn bool) *mcpTest {
	t.Helper()
	f := newFakeServer(t)
	root := t.TempDir()
	s := Settings{Home: filepath.Join(root, "home"), ClaudeBin: filepath.Join(root, "no-claude"), FakeAgent: filepath.Join(root, "agent.json")}
	os.WriteFile(s.FakeAgent, []byte(mcpScript), 0o600)
	if signedIn {
		SaveConfig(s.Home, Config{Server: f.URL, DeviceID: f.id, Ident: "hop@maya-macbook", Name: "MacBook", Token: deviceToken, Username: "maya"})
	}
	return startMCP(t, f, s)
}

func startMCP(t *testing.T, f *fakeServer, s Settings) *mcpTest {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	m := &mcpTest{t: t, f: f, s: s, in: inW, done: make(chan error, 1), next: 100}
	go func() {
		m.done <- MCP(context.Background(), s, inR, outW)
		outW.Close()
	}()
	go func() {
		sc := bufio.NewScanner(outR)
		sc.Buffer(nil, 4<<20)
		for sc.Scan() {
			var v map[string]any
			if err := json.Unmarshal(sc.Bytes(), &v); err != nil {
				v = map[string]any{"not json": sc.Text()}
			}
			m.mu.Lock()
			m.got = append(m.got, v)
			m.mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		inW.Close()
		select {
		case <-m.done:
		case <-time.After(5 * time.Second):
			t.Error("hop mcp did not end with its stdin")
		}
	})
	return m
}

func (m *mcpTest) write(line string) {
	m.t.Helper()
	if _, err := io.WriteString(m.in, line+"\n"); err != nil {
		m.t.Fatal(err)
	}
}

// reply waits for the reply to id.
func (m *mcpTest) reply(id any) map[string]any {
	m.t.Helper()
	want, _ := json.Marshal(id)
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		m.mu.Lock()
		for _, v := range m.got {
			if got, _ := json.Marshal(v["id"]); string(got) == string(want) {
				m.mu.Unlock()
				return v
			}
		}
		m.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	m.t.Fatalf("no reply to %s", want)
	return nil
}

func (m *mcpTest) request(method string, params any) map[string]any {
	m.t.Helper()
	m.next++
	data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m.next, "method": method, "params": params})
	m.write(string(data))
	return m.reply(m.next)
}

// tool calls a tool and gives its text and isError.
func (m *mcpTest) tool(name string, args any) (string, bool) {
	m.t.Helper()
	r := m.request("tools/call", map[string]any{"name": name, "arguments": args})
	res, ok := r["result"].(map[string]any)
	if !ok {
		m.t.Fatalf("not a result: %v", r)
	}
	content := res["content"].([]any)[0].(map[string]any)
	if content["type"] != "text" || len(res) != 2 {
		m.t.Fatalf("a tool result: %v", res)
	}
	return content["text"].(string), res["isError"].(bool)
}

func (m *mcpTest) propose(draft string) (string, bool) {
	m.t.Helper()
	return m.tool("hop_propose_resource", json.RawMessage(draft))
}

func (m *mcpTest) store() customStore {
	m.t.Helper()
	cfg, _ := LoadConfig(m.s.Home)
	st, err := (&Customs{Home: m.s.Home, DeviceID: cfg.DeviceID}).read()
	if err != nil {
		m.t.Fatal(err)
	}
	return st
}

func (m *mcpTest) lastProposal() wire.ProposalIn {
	m.f.mu.Lock()
	defer m.f.mu.Unlock()
	if len(m.f.proposalIns) == 0 {
		m.t.Fatal("nothing was posted")
	}
	return m.f.proposalIns[len(m.f.proposalIns)-1]
}

func (m *mcpTest) posts() int {
	m.f.mu.Lock()
	defer m.f.mu.Unlock()
	return len(m.f.proposalIns)
}

// replacing is a draft with replaces set and its prompt changed.
func replacing(draft, replaces, prompt string) string {
	var v map[string]any
	json.Unmarshal([]byte(draft), &v)
	v["replaces"] = replaces
	v["actions"].([]any)[0].(map[string]any)["prompt"] = prompt
	data, _ := json.Marshal(v)
	return string(data)
}

func refusal(reason string) string {
	return "hop did not take this draft: " + reason + " Fix it and call hop_propose_resource again."
}

// notTheDraft is a refusal that no change of the draft helps.
func notTheDraft(reason string) string {
	return "hop did not take this draft: " + reason + " Nothing is wrong with the draft: tell the owner."
}

const (
	addedCalendar = `Sent to hop. The owner sees "Claude Code is requesting to add Calendar" on Home and in Add resources, on every device and on the web, and approves or denies it there. Nothing is shared until they approve it. Once approved, the actions they pick are on: their connections can request them, and nothing is given until the owner allows it.
The dry run tried each action on this Mac with sample values, and stopped each call before it was sent.
Tell the owner it waits for them on Home and in Add resources.`
	changedCalendar = `Sent to hop. The owner sees "Claude Code is requesting to change Calendar" on Home and in Add resources, on every device and on the web. Calendar keeps working as it is until they approve; then the new one takes its place, whole. What people hold on an action stays while it makes the same call. An action that calls another server or tool, or with other arguments, params, choices or limits, starts anew: every grant on it ends, and every rule that allows it. An action you left out goes, with every grant and rule on it.
The dry run tried each action on this Mac with sample values, and stopped each call before it was sent.
Tell the owner it waits for them on Home and in Add resources.`
	takesThePlace = " It takes the place of the one that was waiting."
)

func withTakes(text string) string {
	first, rest, _ := strings.Cut(text, "\n")
	return first + takesThePlace + "\n" + rest
}

var uuidRule = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestMCP_DiscoverThenInitialize(t *testing.T) {
	m := newMCPTest(t, true)
	if r := m.request("server/discover", map[string]any{}); r["error"].(map[string]any)["code"] != -32601.0 || r["error"].(map[string]any)["message"] != "Method not found" {
		t.Fatalf("server/discover: %v", r)
	}
	for asked, want := range map[string]string{"2025-11-25": "2025-11-25", "2025-06-18": "2025-06-18", "2024-11-05": "2024-11-05", "2099-01-01": "2025-11-25", "": "2025-11-25"} {
		r := m.request("initialize", map[string]any{"protocolVersion": asked, "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "claude-code"}})
		res := r["result"].(map[string]any)
		info := res["serverInfo"].(map[string]any)
		if res["protocolVersion"] != want || info["name"] != "hop-device" || info["version"] != "1" ||
			res["instructions"] != "hop-device sets up custom resources on hop for the owner of this Mac. Use hop_propose_resource only after you agreed the resource with the owner." {
			t.Fatalf("initialize %q: %v", asked, r)
		}
		if tools, ok := res["capabilities"].(map[string]any)["tools"].(map[string]any); !ok || len(tools) != 0 {
			t.Fatalf("capabilities: %v", res["capabilities"])
		}
	}
	// A notification gets nothing; a line that is not JSON gets a parse error; a string id comes back as sent.
	m.write(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	m.write(`this is not json`)
	m.write(`{"jsonrpc":"2.0","id":"a-7","method":"ping"}`)
	if r := m.reply("a-7"); r["result"] == nil {
		t.Fatalf("ping: %v", r)
	}
	if r := m.reply(nil); r["error"].(map[string]any)["code"] != -32700.0 {
		t.Fatalf("parse error: %v", r)
	}
	if r := m.request("tools/call", map[string]any{"name": "hop_approve"}); r["error"].(map[string]any)["code"] != -32602.0 || r["error"].(map[string]any)["message"] != "unknown tool" {
		t.Fatalf("an unknown tool: %v", r)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, v := range m.got {
		if v["jsonrpc"] != "2.0" {
			t.Fatalf("a reply without jsonrpc: %v", v)
		}
	}
	if len(m.got) != 9 { // discover, 5 initialize, ping, the parse error, the unknown tool: never the notification
		t.Fatalf("%d replies: %v", len(m.got), m.got)
	}
}

func TestMCP_ToolsList(t *testing.T) {
	m := newMCPTest(t, true)
	tools := m.request("tools/list", map[string]any{})["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 2 {
		t.Fatalf("%d tools", len(tools))
	}
	propose, list := tools[0].(map[string]any), tools[1].(map[string]any)
	if propose["name"] != "hop_propose_resource" || list["name"] != "hop_device_resources" {
		t.Fatalf("names: %v %v", propose["name"], list["name"])
	}
	const proposeWords = `Sets up a custom resource on hop for the owner of this Mac: something live, such as their calendar, that other people's agents may then request one narrow action of, only as far as the owner allows. hop shows your draft to the owner on Home and in Add resources; nothing is shared until they approve it there. Once approved, the actions the owner picks are on: the owner's connections can request them, and nothing is given until the owner allows it.

Before you call this, talk with the owner: what to share, which actions, and for each what the asker sends and what comes back. Prefer narrow actions ("find a free slot", not "read my calendar"). Then call this tool once with the whole draft.

The draft (each field's own description has its rules):
- name: what the owner calls the resource, such as "Calendar".
- replaces: leave it out for a new resource. To change one, give its name (see hop_device_resources) and send the whole new draft. The old one keeps working until the owner approves; then the new one takes its place.
- server: where the tools are. {"kind": "connector"} for a claude.ai connector of this Claude Code (its tools are named mcp__claude_ai_<connector>__<tool>), or {"kind": "url", "url": "..."} for an MCP server that needs no sign in, at an https address or on this Mac (http://localhost:<port>/mcp). When the connector's tools are named with an id, as in the Claude desktop app (mcp__<id>__<tool>), give its name as the owner knows it too, {"kind": "connector", "name": "Google Calendar"}, and hop finds it by that. Servers from your own Claude Code settings are not taken yet.
- actions: 1 to 8. Each is exactly one call of one tool of that server, and nothing else. hop fills the call's arguments itself for each request, from the values the asker sent: the model that runs it never chooses them.

Example: {"name": "Calendar", "server": {"kind": "connector"}, "actions": [{"name": "find a free slot", "does": "Returns available time slots for a given date and duration.", "prompt": "Find the free times on the day asked that are at least as long as the length asked. Give back only the start and the end of each free time, in <the owner's time zone>. Never give back titles, people or places.", "changes": false, "tool": "mcp__claude_ai_Google_Calendar__suggest_time", "params": [{"name": "day", "type": "date", "days_ahead": 60}, {"name": "length", "type": "one_of", "choices": ["15", "30", "60"]}], "arguments": {"attendeeEmails": ["<the owner's address>"], "startTime": "{day}T00:00:00", "endTime": "{day+1}T00:00:00", "durationMinutes": "{length:number}"}, "fields": [{"name": "slots", "about": "a list of start and end times, <the owner's time zone>"}]}]}

hop checks the draft, then tries each action on this Mac with sample values: the run starts, the tool is there, the call is made and stopped before it is sent. Nothing is called. If something is wrong, the answer says what, and whether to fix the draft and call again or to tell the owner. If it is right, the owner sees "Claude Code is requesting to add <name>" on Home and in Add resources, on every device and on the web.`
	const listWords = `Lists the custom resources this Mac has on hop: each with its state (live, waiting for the owner, or live with a change waiting) and its whole draft as hop_propose_resource takes it, and the drafts the owner denied lately: ask the owner before you propose one of those again. Call it before you change one: send the whole new draft with replaces set to its name.`
	if len(proposeWords) >= 4096 { // Claude Code cuts a longer one that it loads at its start
		t.Errorf("hop_propose_resource's description has %d characters", len(proposeWords))
	}
	if propose["description"] != proposeWords {
		t.Errorf("hop_propose_resource's description differs")
	}
	if list["description"] != listWords {
		t.Errorf("hop_device_resources's description differs")
	}
	schema := propose["inputSchema"].(map[string]any)
	props := schema["properties"].(map[string]any)
	action := props["actions"].(map[string]any)["items"].(map[string]any)
	if schema["additionalProperties"] != false || fmt.Sprint(schema["required"]) != "[name server actions]" ||
		fmt.Sprint(action["required"]) != "[name does prompt changes tool params arguments]" ||
		action["properties"].(map[string]any)["name"].(map[string]any)["pattern"] != `^[a-z][a-z0-9 '-]{0,63}$` {
		t.Errorf("the schema: %v", schema)
	}
	// The rules an agent cannot guess. A day and a time of the owner's are in the
	// owner's time zone, and the asker reads which one it is.
	for what, wants := range map[string][]string{
		"name":      {"as another person reads them"},
		"prompt":    {"also told the date and the time of the run"},
		"params":    {"in their time zone", "numbers too, such as \"30\""},
		"arguments": {"every argument the tool's own schema requires", "at most 50000 characters", "{name:number} (for a number param, or a one_of whose choices are all numbers)"},
		"fields":    {"ends with their time zone", "at most 2000 characters"},
	} {
		for _, want := range wants {
			if got := fmt.Sprint(action["properties"].(map[string]any)[what]); !strings.Contains(got, want) {
				t.Errorf("%s do not say %q: %s", what, want, got)
			}
		}
	}
	if got := fmt.Sprint(props["server"]); !strings.Contains(got, "http://localhost:<port>/...") || !strings.Contains(got, "told only the host and the port") {
		t.Errorf("server: %s", got)
	}
	if fmt.Sprint(list["inputSchema"]) != "map[additionalProperties:false properties:map[] type:object]" {
		t.Errorf("hop_device_resources's schema: %v", list["inputSchema"])
	}
}

func TestMCP_ProposeRefusedAndAccepted(t *testing.T) {
	m := newMCPTest(t, true)
	// A refused draft: free text.
	bad := strings.Replace(calendarDraft, `"type": "date", "days_back"`, `"type": "text", "days_back"`, 1)
	if text, isErr := m.propose(bad); !isErr || text != refusal(`the param "day" of find a free slot must be of type date, number or one_of. Free text is not taken: a value could carry instructions.`) {
		t.Fatalf("refused: %v %s", isErr, text)
	}
	// A dry run that called nothing (DR4).
	broken := strings.Replace(calendarDraft, `"prompt": "Find the free times`, `"prompt": "A broken call. Find the free times`, 1)
	if text, isErr := m.propose(broken); !isErr || text != refusal(`the dry run of find a free slot made no call of suggest_time. Check that its prompt and arguments fit the tool.`) {
		t.Fatalf("DR4: %v %s", isErr, text)
	}
	if m.posts() != 0 || len(m.store().Resources) != 0 {
		t.Fatal("a refused draft was kept or sent")
	}

	// Accepted: an add.
	if text, isErr := m.propose(calendarDraft); isErr || text != addedCalendar {
		t.Fatalf("added: %v %s", isErr, text)
	}
	in := m.lastProposal()
	if !uuidRule.MatchString(in.ID) || in.Agent != "Claude Code" || in.Kind != "add" || !regexp.MustCompile(`^\.custom-[0-9a-f]{12}$`).MatchString(in.Key) ||
		in.Name != "Calendar" || in.Server != (wire.ProposalServer{Kind: "connector", Name: "claude.ai Google Calendar"}) || len(in.Actions) != 1 {
		t.Fatalf("posted %+v", in)
	}
	a := in.Actions[0]
	if a.Tool != "suggest_time" || a.Needs.Kind != "params" || len(a.Needs.Params) != 2 || a.Gives.Kind != "fields" || *a.Limits["day"].DaysAhead != 60 ||
		*a.Limits["day"].DaysBack != 0 || len(a.Limits) != 1 || !sameJSON(a.Arguments, draftOf(t, calendarDraft).Actions[0].Arguments) {
		t.Fatalf("the action: %+v", a)
	}
	st := m.store()
	if len(st.Resources) != 1 || st.Resources[0].Key != in.Key || st.Resources[0].Agent != "Claude Code" || st.Resources[0].Live != nil {
		t.Fatalf("the store: %+v", st)
	}
	w := st.Resources[0].Waiting
	if w.ProposalID != in.ID || w.Kind != "add" || w.Def.ProposalID != in.ID || w.Def.Server.Name != "claude.ai Google Calendar" ||
		strings.Join(w.Def.Actions[0].OtherTools, ",") != "mcp__claude_ai_Google_Calendar__create_event,mcp__claude_ai_Google_Calendar__list_events" ||
		w.Def.Actions[0].Tool != "mcp__claude_ai_Google_Calendar__suggest_time" {
		t.Fatalf("waiting: %+v", w)
	}
	cfg, _ := LoadConfig(m.s.Home)
	if info, err := os.Stat(filepath.Join(m.s.Home, "custom", cfg.DeviceID+".json")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the store file: %v %v", info, err)
	}
	// The same name again is refused (S1).
	if text, _ := m.propose(calendarDraft); text != refusal(`this Mac already has a custom resource named "Calendar". To change it, call hop_propose_resource again with replaces set to "Calendar".`) {
		t.Fatalf("S1: %s", text)
	}
	if text, _ := m.propose(replacing(calendarDraft, "Diary", "Find the free times.")); text != refusal(`this Mac has no custom resource named "Diary". Call hop_device_resources to see the ones it has.`) {
		t.Fatalf("S2: %s", text)
	}

	// The owner approves; a change then waits beside the live one.
	m.f.set(func() { m.f.proposals[in.ID] = "approved" })
	if text, isErr := m.propose(replacing(calendarDraft, "Calendar", "Find the free times, version two.")); isErr || text != changedCalendar {
		t.Fatalf("changed: %v %s", isErr, text)
	}
	change := m.lastProposal()
	if change.Kind != "change" || change.Key != in.Key || change.Name != "Calendar" {
		t.Fatalf("posted %+v", change)
	}
	if e := m.store().Resources[0]; e.Live == nil || e.Live.ProposalID != in.ID || e.Waiting.ProposalID != change.ID || e.Waiting.Kind != "change" {
		t.Fatalf("the store: %+v", e)
	}
	// A new change takes the place of the waiting one.
	if text, _ := m.propose(replacing(calendarDraft, "Calendar", "Find the free times, version three.")); text != withTakes(changedCalendar) {
		t.Fatalf("takes the place: %s", text)
	}
	third := m.lastProposal()

	// The server refuses: said in its words, and the store goes back.
	m.f.set(func() {
		m.f.proposalStatus, m.f.proposalText = 409, "this device has 5 proposals waiting already. Answer them first."
	})
	if text, isErr := m.propose(replacing(calendarDraft, "Calendar", "Find the free times, version four.")); !isErr ||
		text != notTheDraft("the hop server said: this device has 5 proposals waiting already. Answer them first.") {
		t.Fatalf("409: %v %s", isErr, text)
	}
	if e := m.store().Resources[0]; e.Waiting.ProposalID != third.ID || e.Live.ProposalID != in.ID {
		t.Fatalf("taken back: %+v", e)
	}

	// The server keeps it and answers 502: not confirmed, kept, and its approval makes it live.
	m.f.set(func() { m.f.proposalStatus = 502 })
	text, isErr := m.propose(replacing(calendarDraft, "Calendar", "Find the free times, version five."))
	if isErr || text != `hop could not confirm that the hop server got this. If "Claude Code is requesting to change Calendar" shows on Home and in Add resources, it is there; if not, it is dropped in a few minutes and you can call hop_propose_resource again.` {
		t.Fatalf("502: %v %s", isErr, text)
	}
	fifth := m.lastProposal()
	if e := m.store().Resources[0]; e.Waiting == nil || e.Waiting.ProposalID != fifth.ID {
		t.Fatalf("not kept: %+v", e)
	}
	m.f.set(func() { m.f.proposals[fifth.ID] = "approved" })
	text, _ = m.tool("hop_device_resources", map[string]any{})
	if e := m.store().Resources[0]; e.Live == nil || e.Live.ProposalID != fifth.ID || e.Waiting != nil || e.Live.Draft.Actions[0].Prompt != "Find the free times, version five." ||
		!strings.Contains(text, `"state": "live"`) {
		t.Fatalf("approved: %+v\n%s", e, text)
	}
}

// notConfirmed proposes Calendar, then a new draft of it that the server
// never gets: hop mcp answers "Not confirmed". It gives the first proposal.
func notConfirmed(t *testing.T, m *mcpTest) wire.ProposalIn {
	t.Helper()
	m.propose(calendarDraft)
	first := m.lastProposal()
	cfg, _ := LoadConfig(m.s.Home)
	down := cfg
	down.Server = "http://127.0.0.1:1" // nothing answers there
	SaveConfig(m.s.Home, down)
	if text, isErr := m.propose(replacing(calendarDraft, "Calendar", "Find the free times, version two.")); isErr || !strings.HasPrefix(text, "hop could not confirm") {
		t.Fatalf("not confirmed: %v %s", isErr, text)
	}
	SaveConfig(m.s.Home, cfg)
	if w := m.store().Resources[0].Waiting; w.ProposalID == first.ID || w.Replaced == nil || w.Replaced.ProposalID != first.ID {
		t.Fatalf("the store: %+v", w)
	}
	return first
}

// A new draft that the server may not have got keeps the waiting one it took
// the place of: when the server never got the new one, the old one waits
// again, and the owner's approval of it still makes it live.
func TestMCP_NotConfirmedKeepsTheOneItReplaced(t *testing.T) {
	m := newMCPTest(t, true)
	first := notConfirmed(t, m)
	cfg, _ := LoadConfig(m.s.Home)
	c := &Customs{Home: m.s.Home, DeviceID: cfg.DeviceID}
	c.update(func(st *customStore) {
		st.Resources[0].Waiting.SentAt = time.Now().Add(-3 * time.Minute).UTC().Format(time.RFC3339)
	})
	m.tool("hop_device_resources", map[string]any{})
	if e := m.store().Resources[0]; e.Live != nil || e.Waiting == nil || e.Waiting.ProposalID != first.ID || e.Waiting.Replaced != nil || e.Name != "Calendar" {
		t.Fatalf("after the grace: %+v", e)
	}
	m.f.set(func() { m.f.proposals[first.ID] = "approved" })
	m.tool("hop_device_resources", map[string]any{})
	if e := m.store().Resources[0]; e.Live == nil || e.Live.ProposalID != first.ID || e.Waiting != nil {
		t.Fatalf("approved: %+v", e)
	}
}

// The owner approves the old one while the new one is not confirmed: the old
// one is live at once, and the new one still waits out its grace.
func TestMCP_NotConfirmed_TheOldOneApproved(t *testing.T) {
	m := newMCPTest(t, true)
	first := notConfirmed(t, m)
	m.f.set(func() { m.f.proposals[first.ID] = "approved" })
	m.tool("hop_device_resources", map[string]any{})
	if e := m.store().Resources[0]; e.Live == nil || e.Live.ProposalID != first.ID || e.Waiting == nil || e.Waiting.ProposalID == first.ID || e.Waiting.Replaced != nil {
		t.Fatalf("approved: %+v", e)
	}
}

func TestMCP_ApprovedBeforeANewDraftIsKept(t *testing.T) {
	m := newMCPTest(t, true)
	m.propose(calendarDraft)
	add := m.lastProposal()
	m.f.set(func() { m.f.proposals[add.ID] = "approved" })
	m.propose(replacing(calendarDraft, "Calendar", "Find the free times, version two."))
	change := m.lastProposal()
	m.f.set(func() { m.f.proposals[change.ID] = "approved" }) // while no client ran
	if text, _ := m.propose(replacing(calendarDraft, "Calendar", "Find the free times, version three.")); text != changedCalendar {
		t.Fatalf("a change of the approved one: %s", text)
	}
	third := m.lastProposal()
	e := m.store().Resources[0]
	if third.Kind != "change" || e.Live.ProposalID != change.ID || e.Live.Draft.Actions[0].Prompt != "Find the free times, version two." || e.Waiting.ProposalID != third.ID {
		t.Fatalf("the store: live %s, waiting %s", e.Live.ProposalID, e.Waiting.ProposalID)
	}
}

func TestMCP_DecidesAgainAfterTheDryRun(t *testing.T) {
	m := newMCPTest(t, true)
	m.propose(calendarDraft)
	add := m.lastProposal()
	m.f.mu.Lock()
	gets := m.f.proposalGets
	m.f.mu.Unlock()
	m.next++
	id := m.next
	data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": "tools/call", "params": map[string]any{"name": "hop_propose_resource",
		"arguments": json.RawMessage(replacing(calendarDraft, "Calendar", "Take a moment. Find the free times, version two."))}})
	m.write(string(data))
	// Step 4 asked about the waiting add; the owner approves it while the dry run goes.
	waitFor(t, "step 4's look", func() bool {
		m.f.mu.Lock()
		defer m.f.mu.Unlock()
		return m.f.proposalGets > gets
	})
	m.f.set(func() { m.f.proposals[add.ID] = "approved" })
	r := m.reply(id)
	text := r["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"]
	if in := m.lastProposal(); in.Kind != "change" || in.Key != add.Key || text != changedCalendar {
		t.Fatalf("posted %s: %s", in.Kind, text)
	}
}

func TestMCP_CancelledProposeSendsNothing(t *testing.T) {
	m := newMCPTest(t, true)
	slow := strings.Replace(calendarDraft, `"prompt": "Find the free times`, `"prompt": "Take your time. Find the free times`, 1)
	m.write(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"hop_propose_resource","arguments":` + slow + `}}`)
	started := time.Now()
	m.write(`{"jsonrpc":"2.0","id":8,"method":"ping"}`)
	if r := m.reply(8); r["result"] == nil {
		t.Fatalf("ping while a call runs: %v", r)
	}
	m.write(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":7,"reason":"Esc"}}`)
	m.request("tools/list", map[string]any{}) // answered once the cancelled call has ended
	if time.Since(started) > 10*time.Second {
		t.Fatal("the call was not stopped")
	}
	m.mu.Lock()
	for _, v := range m.got {
		if v["id"] == 7.0 {
			t.Errorf("the cancelled call got a reply: %v", v)
		}
	}
	m.mu.Unlock()
	if m.posts() != 0 || len(m.store().Resources) != 0 {
		t.Fatal("a cancelled call sent or kept its draft")
	}
}

func TestMCP_RunsWithoutTheSessionsEnvironment(t *testing.T) {
	f := newFakeServer(t)
	root := t.TempDir()
	envFile := filepath.Join(root, "env.txt")
	claude := filepath.Join(root, "claude")
	os.WriteFile(claude, []byte("#!/bin/sh\nenv > '"+envFile+"'\n"), 0o755)
	s := Settings{Home: filepath.Join(root, "home"), ClaudeBin: claude, Model: "haiku"} // the real agent, no sandbox
	SaveConfig(s.Home, Config{Server: f.URL, DeviceID: f.id, Token: deviceToken, Name: "MacBook"})
	writePrivate(filepath.Join(s.Home, "agents.json"), []byte(`{"claude-code":{"key_id":"key-1","name":"hop"}}`))
	t.Setenv("ANTHROPIC_BASE_URL", "http://127.0.0.1:9/session")
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "a-session-token")
	t.Setenv("CLAUDE_CONFIG_DIR", "/the/sessions/own")
	t.Setenv("HOP_CLAUDE_CONFIG_DIR", "/what/hop/run/has")
	m := startMCP(t, f, s)
	local := strings.Replace(printerDraft, "https://printer.example.com/mcp", "http://127.0.0.1:1/mcp", 1)
	if text, isErr := m.propose(local); !isErr || text != notTheDraft("the dry run of count pages left did not end: it gave no first line.") {
		t.Fatalf("%v %s", isErr, text)
	}
	env, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatal("the dry run did not start:", err)
	}
	for _, line := range strings.Split(string(env), "\n") {
		if strings.HasPrefix(line, "ANTHROPIC_") || strings.HasPrefix(line, "CLAUDE_CODE_OAUTH_TOKEN") || strings.HasPrefix(line, "CLAUDE_CONFIG_DIR=/the") {
			t.Errorf("the dry run got %s", line)
		}
	}
	if !strings.Contains(string(env), "CLAUDE_CONFIG_DIR=/what/hop/run/has\n") || !strings.Contains(string(env), "MCP_CONNECTION_NONBLOCKING=0") || !strings.Contains(string(env), "HOME=") {
		t.Errorf("the dry run's environment: %s", env)
	}
}

func TestMCP_DeviceResources(t *testing.T) {
	m := newMCPTest(t, true)
	if text, isErr := m.tool("hop_device_resources", map[string]any{}); isErr || text != "This Mac has no custom resources on hop yet." {
		t.Fatalf("none: %v %s", isErr, text)
	}
	m.propose(calendarDraft)
	add := m.lastProposal()
	type item struct {
		Name         string          `json:"name"`
		State        string          `json:"state"`
		Draft        json.RawMessage `json:"draft"`
		WaitingDraft json.RawMessage `json:"waiting_draft"`
	}
	read := func() []item {
		t.Helper()
		text, isErr := m.tool("hop_device_resources", map[string]any{})
		head, body, ok := strings.Cut(text, "\n\n")
		if isErr || !ok || head != "This Mac's custom resources on hop. To change one, call hop_propose_resource with replaces set to its name and the whole new draft." ||
			!strings.HasPrefix(body, "{\n  \"resources\": [") {
			t.Fatalf("%v %s", isErr, text)
		}
		var v struct{ Resources []item }
		json.Unmarshal([]byte(body), &v)
		return v.Resources
	}
	if r := read(); len(r) != 1 || r[0].Name != "Calendar" || r[0].State != "waiting for the owner" || r[0].Draft != nil || r[0].WaitingDraft == nil {
		t.Fatalf("waiting: %+v", r)
	}
	m.f.set(func() { m.f.proposals[add.ID] = "approved" })
	r := read()
	if len(r) != 1 || r[0].State != "live" || r[0].WaitingDraft != nil {
		t.Fatalf("live: %+v", r)
	}
	// The draft as hop_propose_resource takes it, defaults filled, no replaces.
	d, problem := decodeDraft(r[0].Draft)
	if problem != "" || checkDraft(&d) != "" || *d.Actions[0].Params[0].DaysAhead != 60 || strings.Contains(string(r[0].Draft), "replaces") {
		t.Fatalf("the draft: %s %s", r[0].Draft, problem)
	}
	m.propose(replacing(calendarDraft, "Calendar", "Find the free times, version two."))
	if r := read(); r[0].State != "live, with a change waiting for the owner" || r[0].Draft == nil || !strings.Contains(string(r[0].WaitingDraft), "version two") {
		t.Fatalf("a change: %+v", r)
	}
	// The owner denies it: said until it is proposed again, whoever heard the answer first.
	change := m.lastProposal()
	m.f.set(func() { m.f.proposals[change.ID] = "denied" })
	cfg, _ := LoadConfig(m.s.Home)
	(&Customs{Home: m.s.Home, DeviceID: cfg.DeviceID, API: &API{Base: m.f.URL, Token: deviceToken}}).Answers(context.Background()) // the app's look
	denied := regexp.MustCompile(`"denied": \[\s*\{\s*"name": "Calendar",\s*"kind": "change",\s*"at": "\d{4}-\d\d-\d\dT[0-9:]{8}Z"\s*\}\s*\]`)
	if text, _ := m.tool("hop_device_resources", map[string]any{}); !denied.MatchString(text) || !strings.Contains(text, `"state": "live"`) {
		t.Fatalf("denied: %s", text)
	}
	m.propose(replacing(calendarDraft, "calendar", "Find the free times, version three."))
	if text, _ := m.tool("hop_device_resources", map[string]any{}); strings.Contains(text, `"denied"`) {
		t.Fatalf("proposed again: %s", text)
	}
}

// With nothing but a denied draft there is still something to say, and only the newest five are kept.
func TestCustoms_DeniedAreKeptForTheAgent(t *testing.T) {
	m := newMCPTest(t, true)
	cfg, _ := LoadConfig(m.s.Home)
	c := &Customs{Home: m.s.Home, DeviceID: cfg.DeviceID, API: &API{Base: m.f.URL, Token: deviceToken}}
	c.update(func(st *customStore) {
		for i := range 7 {
			name := fmt.Sprint("Calendar ", i)
			def := liveOf(t, calendarDraft, name)
			def.Draft.Name = name
			st.Resources = append(st.Resources, customEntry{Key: name, Name: name, Waiting: &Waiting{ProposalID: name, Kind: "add", Def: def}})
			m.f.set(func() { m.f.proposals[name] = "denied" })
		}
	})
	text, isErr := m.tool("hop_device_resources", map[string]any{})
	if isErr || strings.Contains(text, "Calendar 1") || !strings.Contains(text, "Calendar 2") || !strings.Contains(text, "Calendar 6") || !strings.Contains(text, `"resources": []`) {
		t.Fatalf("%s", text)
	}
}

func TestMCP_NotSignedIn(t *testing.T) {
	m := newMCPTest(t, false)
	if text, isErr := m.propose(calendarDraft); !isErr || text != notTheDraft("this Mac is not signed in to hop. Sign in in the hop app, then try again.") {
		t.Fatalf("propose: %v %s", isErr, text)
	}
	if text, isErr := m.tool("hop_device_resources", map[string]any{}); !isErr || text != "this Mac is not signed in to hop. Sign in in the hop app, then try again." {
		t.Fatalf("resources: %v %s", isErr, text)
	}
	// The real agent: not connected, then not found.
	s := m.s
	s.FakeAgent = ""
	SaveConfig(s.Home, Config{Server: m.f.URL, DeviceID: m.f.id, Token: deviceToken})
	real := startMCP(t, m.f, s)
	if text, _ := real.propose(calendarDraft); text != notTheDraft("Claude Code is not connected to hop on this Mac. Connect it in the hop app, on this Mac's page in Devices, then try again.") {
		t.Fatalf("M2: %s", text)
	}
	writePrivate(filepath.Join(s.Home, "agents.json"), []byte(`{"claude-code":{"key_id":"key-1","name":"hop"}}`))
	if text, _ := real.propose(calendarDraft); text != notTheDraft("Claude Code was not found on this Mac.") {
		t.Fatalf("M3: %s", text)
	}
}

// Each name an entry goes by finds it, in any case: the server's names have
// none. And five drafts that wait are the most the server takes, said before
// the dry runs.
func TestDecide_NamesAndHowManyWait(t *testing.T) {
	live := Live{Draft: Draft{Name: "Calendar"}}
	waits := func(name string) *Waiting { return &Waiting{Def: Live{Draft: Draft{Name: name}}} }
	st := customStore{Resources: []customEntry{{Key: "a", Name: "Calendar", Live: &live, Waiting: waits("Work calendar")}, {Key: "b", Name: "Printer", Live: &live}}}
	const has = `this Mac already has a custom resource named "%s". To change it, call hop_propose_resource again with replaces set to "%s".`
	for _, c := range []struct{ name, replaces, key, kind, no string }{
		{"Work calendar", "", "", "", fmt.Sprintf(has, "Work calendar", "Work calendar")},
		{"Work calendar", "Work calendar", "a", "change", ""}, // as that sentence says
		{"calendar", "", "", "", fmt.Sprintf(has, "calendar", "calendar")},
		{"Calendar", "calendar", "a", "change", ""},
		{"printer", "Calendar", "", "", `this Mac already has another custom resource named "printer".`},
		{"Diary", "Diary", "", "", `this Mac has no custom resource named "Diary". Call hop_device_resources to see the ones it has.`},
		{"Diary", "", "", "add", ""},
	} {
		d, err := decide(st, c.name, c.replaces)
		if said := fmt.Sprint(err); d.key != c.key || d.kind != c.kind || c.no != "" && said != c.no || c.no == "" && err != nil {
			t.Errorf("%s for %q: %+v %v", c.name, c.replaces, d, err)
		}
	}
	two := customStore{Resources: []customEntry{{Key: "a", Name: "Calendar", Live: &live}, {Key: "b", Name: "calendar", Live: &live}}} // from before
	if d, err := decide(two, "My calendar", "calendar"); err != nil || d.key != "b" {
		t.Errorf("two names that differ in case: %+v %v", d, err)
	}
	if err := full(st, "work CALENDAR", ""); err == nil {
		t.Error("a click takes the name of another in other letters")
	}
	for i := range 4 {
		st.Resources = append(st.Resources, customEntry{Key: fmt.Sprint(i), Name: fmt.Sprint("W", i), Waiting: waits(fmt.Sprint("W", i))})
	}
	var no notDraftError
	if _, err := decide(st, "Diary", ""); !errors.As(err, &no) || err.Error() != "5 drafts of this Mac wait for the owner already. They answer one on Home first." {
		t.Errorf("a sixth: %v", err)
	}
	if _, err := decide(st, "Printer", "Printer"); !errors.As(err, &no) {
		t.Errorf("a sixth, a change: %v", err)
	}
	if _, err := decide(st, "W1", "W1"); err != nil {
		t.Errorf("in the place of one of the five: %v", err)
	}
}

// Two connectors whose tools have one name could be two accounts: hop picks none.
func TestMCP_TwoConnectorsOfOneName(t *testing.T) {
	m := newMCPTest(t, true)
	os.WriteFile(m.s.FakeAgent, []byte(strings.Replace(mcpScript, `{"name": "claude.ai Gmail"`, `{"name": "claude.ai Google (Calendar)"`, 1)), 0o600)
	m = startMCP(t, m.f, m.s)
	if text, isErr := m.propose(calendarDraft); !isErr || text != notTheDraft("2 connectors of Claude Code have tools of this name: claude.ai Google Calendar and claude.ai Google (Calendar). Rename one at claude.ai, then try again.") || m.posts() != 0 {
		t.Fatalf("%s", text)
	}
}

// Of an address, hop's server is told the host, and a mark that is another for
// another address: the rest can be a key. The device keeps all of it.
func TestMCP_TellsOnlyTheHostOfAnAddress(t *testing.T) {
	m := newMCPTest(t, true)
	const secret = "https://maya:pass@printer.example.com:8443/s/SECRET/mcp?key=SECRET"
	at := func(url, replaces string) wire.ProposalIn {
		t.Helper()
		if text, isErr := m.propose(replacing(strings.Replace(printerDraft, "https://printer.example.com/mcp", url, 1), replaces, "Give back how many pages.")); isErr {
			t.Fatal(text)
		}
		return m.lastProposal()
	}
	first := at(secret, "")
	if data, _ := json.Marshal(first); !regexp.MustCompile(`^https://printer\.example\.com:8443#[0-9a-f]{8}$`).MatchString(first.Server.URL) || strings.Contains(string(data), "SECRET") || strings.Contains(string(data), "maya") {
		t.Fatalf("posted %s", data)
	}
	st := m.store()
	if w := st.Resources[0].Waiting.Def; w.Server.URL != secret || w.Draft.Server.URL != secret || len(st.Salt) != 16 {
		t.Fatalf("kept %+v, salt %x", w, st.Salt)
	}
	if same := at(secret, "Office printer"); same.Server.URL != first.Server.URL {
		t.Errorf("the same address: %s, then %s", first.Server.URL, same.Server.URL)
	}
	if other := at(strings.Replace(secret, "/s/", "/t/", 1), "Office printer"); other.Server.URL == first.Server.URL || !strings.HasPrefix(other.Server.URL, "https://printer.example.com:8443#") {
		t.Errorf("another address on the same host: %s, then %s", first.Server.URL, other.Server.URL)
	}
	if other := toldURL(secret, []byte("another device's")); other == first.Server.URL {
		t.Error("the mark tells the address to whoever tries it without the salt")
	}
}

// A url server says itself what its tools need: a draft that leaves an
// argument out is refused before any run of Claude Code.
func TestMCP_AsksAURLServerWhatItsToolsNeed(t *testing.T) {
	m := newMCPTest(t, true)
	ran := filepath.Join(t.TempDir(), "ran")
	s := m.s
	s.FakeAgent, s.ClaudeBin = "", filepath.Join(filepath.Dir(ran), "claude")
	os.WriteFile(s.ClaudeBin, []byte("#!/bin/sh\ntouch '"+ran+"'\n"), 0o755)
	writePrivate(filepath.Join(s.Home, "agents.json"), []byte(`{"claude-code":{"key_id":"key-1","name":"hop"}}`))
	printer := standServer(t, false)
	real := startMCP(t, m.f, s)
	if text, _ := real.propose(strings.Replace(printerDraft, "https://printer.example.com/mcp", printer.URL, 1)); text != refusal("paper_status needs site, which the arguments of count pages left leave out.") {
		t.Errorf("%s", text)
	}
	if _, err := os.Stat(ran); err == nil || m.posts() != 0 {
		t.Error("a run of Claude Code started, or the draft was sent")
	}
}

// Two drafts the server never got, and the one it has is approved: the chain keeps it.
func TestMCP_TwoTriesWhileTheServerIsAway(t *testing.T) {
	m := newMCPTest(t, true)
	first := notConfirmed(t, m)
	cfg, _ := LoadConfig(m.s.Home)
	down := cfg
	down.Server = "http://127.0.0.1:1"
	SaveConfig(m.s.Home, down)
	if text, _ := m.propose(replacing(calendarDraft, "Calendar", "Find the free times, version three.")); !strings.HasPrefix(text, "hop could not confirm") {
		t.Fatal(text)
	}
	SaveConfig(m.s.Home, cfg)
	m.f.set(func() { m.f.proposals[first.ID] = "approved" })
	m.tool("hop_device_resources", map[string]any{})
	if e := m.store().Resources[0]; e.Live == nil || e.Live.ProposalID != first.ID {
		t.Fatalf("the approved one is not live: %+v", e)
	}
}

// A sign out and a sign in elsewhere during the dry run: nothing goes to the
// server this Mac left, and nothing is kept for the new device.
func TestMCP_ServerChangedDuringTheDryRun(t *testing.T) {
	m := newMCPTest(t, true)
	other := newFakeServer(t)
	m.next++
	data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m.next, "method": "tools/call",
		"params": map[string]any{"name": "hop_propose_resource", "arguments": json.RawMessage(replacing(calendarDraft, "", "Find the free times. take a moment"))}})
	m.write(string(data))
	time.Sleep(500 * time.Millisecond) // in the dry run, which takes a second
	cfg, _ := LoadConfig(m.s.Home)
	cfg.Server, cfg.DeviceID = other.URL, "another-device"
	SaveConfig(m.s.Home, cfg)
	text := m.reply(m.next)["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"]
	if text != notTheDraft("this Mac's sign in to hop changed while the draft was tried.") || m.posts() != 0 || len(m.store().Resources) != 0 {
		t.Fatalf("%s; the server it left got %d, the new device's store holds %d", text, m.posts(), len(m.store().Resources))
	}
}

// The server ended this device's sign in: said before the dry run, which takes
// a minute, and hop_device_resources never calls something live that is gone.
func TestMCP_EndedSignInIsSaidFirst(t *testing.T) {
	m := newMCPTest(t, true)
	m.propose(calendarDraft)
	m.f.set(func() { m.f.removed = true })
	start := time.Now()
	if text, _ := m.propose(replacing(calendarDraft, "Calendar", "Find the free times. take a moment")); text != notTheDraft(notSignedIn) || time.Since(start) > 900*time.Millisecond {
		t.Errorf("after %s: %s", time.Since(start), text)
	}
	if text, isErr := m.tool("hop_device_resources", map[string]any{}); !isErr || text != notSignedIn {
		t.Errorf("%v %s", isErr, text)
	}
}

// A SIGTERM ends hop mcp although its stdin stays open, as Claude Code leaves it.
func TestMCP_EndsOnASignal(t *testing.T) {
	m := newMCPTest(t, true) // its settings, not its server
	r, w, _ := os.Pipe()
	defer w.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- MCP(ctx, m.s, r, io.Discard) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("hop mcp still runs 5 seconds after the signal")
	}
}

// The draft keeps who Claude Code was signed in as when it was tried. hop's
// server is told a mark of it, beside the connector's name: another for another
// account, and none when it is not known.
func TestMCP_KeepsTheAccountOfTheDryRun(t *testing.T) {
	m := newMCPTest(t, true)
	told := map[string]string{}
	for i, account := range []string{"maya@example.com", "Maya@Example.com", "maya@work.example", ""} {
		os.WriteFile(m.s.FakeAgent, []byte(strings.Replace(mcpScript, `{"answers"`, `{"account": "`+account+`", "answers"`, 1)), 0o600)
		m = startMCP(t, m.f, m.s)
		replaces := "Calendar"
		if i == 0 {
			replaces = ""
		}
		if text, isErr := m.propose(replacing(calendarDraft, replaces, "Find the free times.")); isErr {
			t.Fatal(text)
		}
		if w := m.store().Resources[0].Waiting.Def; w.Account != account || w.Server.Name != "claude.ai Google Calendar" {
			t.Errorf("%q: kept %q of %q", account, w.Account, w.Server.Name)
		}
		data, _ := json.Marshal(m.lastProposal())
		if told[account] = m.lastProposal().Server.Name; strings.Contains(strings.ToLower(string(data)), "maya@work") || strings.Contains(string(data), `"account"`) {
			t.Errorf("the server was told: %s", data)
		}
	}
	first := told["maya@example.com"]
	if !regexp.MustCompile(`^claude\.ai Google Calendar#[0-9a-f]{8}$`).MatchString(first) || told["Maya@Example.com"] != first ||
		told["maya@work.example"] == first || !strings.HasPrefix(told["maya@work.example"], "claude.ai Google Calendar#") || told[""] != "claude.ai Google Calendar" {
		t.Errorf("the server was told %q", told)
	}
	// A change under another account than the live one's: the agent hears what it ends.
	m.f.set(func() { m.f.proposals[m.f.proposalIns[2].ID] = "approved" }) // maya@work.example's
	for account, says := range map[string]bool{"maya@example.com": true, "Maya@work.example": false} {
		os.WriteFile(m.s.FakeAgent, []byte(strings.Replace(mcpScript, `{"answers"`, `{"account": "`+account+`", "answers"`, 1)), 0o600)
		m = startMCP(t, m.f, m.s)
		if text, _ := m.propose(replacing(calendarDraft, "Calendar", "Find the free times.")); !strings.Contains(text, "requesting to change Calendar") || strings.Contains(text, otherAccount+" So every action of it starts anew.") != says {
			t.Errorf("%s: %s", account, text)
		}
	}
}
