package client

import (
	"bufio"
	"context"
	"encoding/json"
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

The draft:
- name: what the owner calls the resource, such as "Calendar".
- replaces: leave it out for a new resource. To change one, give its name (see hop_device_resources) and send the whole new draft. The old one keeps working until the owner approves; then the new one takes its place.
- server: where the tools are. {"kind": "connector"} for a claude.ai connector of this Claude Code (its tools are named mcp__claude_ai_<connector>__<tool>), or {"kind": "url", "url": "https://..."} for an MCP server at an https address that needs no sign in. When the connector's tools are named with an id, as in the Claude desktop app (mcp__<id>__<tool>), give its name as the owner knows it too, {"kind": "connector", "name": "Google Calendar"}, and hop finds it by that. Servers from your own Claude Code settings are not taken yet.
- actions: 1 to 8. Each action is exactly one call of one tool of that server, and nothing else:
  - name: lower case words that start with a verb, such as "find a free slot".
  - does: what it does, in one line of plain technical words of at most 160 characters, such as "Returns available time slots for a given date and duration." The owner reads it on the card.
  - prompt: what the model that runs the action is told, in the owner's words: what to give back, and what never to give back. The owner can open it before approving.
  - changes: true if the call changes anything (creates, sends, deletes, books), else false. The owner sees it, and such an action is not picked at first.
  - effect: only with changes true: what people the owner allows can do, in at most 100 characters that complete "people you allow can ...", such as "put events in your calendar".
  - question: true for an action that answers a question in the asker's own words, such as "ask about a file". The call is the same each time, the question goes only to the model that reads what comes back, and one text is given back: params is [] and fields is left out. Leave it out for any other action.
  - tool: for a connector, the tool's full name as you see it, such as mcp__claude_ai_Google_Calendar__suggest_time; for a url server, the tool's own name.
  - params: what the asker sends, [] for nothing. Each is {"name", "type"}: type date, number, or one_of with "choices" (1 to 20). No free text: a value could carry instructions, so words of the asker are only taken as a question. A date may have days_back and days_ahead (from today; default 0 and 60). A number may have least and most (default 0 and 1000000).
  - arguments: the tool's arguments as one JSON object, exactly as the call must carry them. Write fixed values as they are. Put a param's value inside a string with {name}; a date shifted by whole days with {name+1} or {name-1}; a number as a JSON number with a string that is only "{name:number}" (for a number param, or a one_of whose choices are all numbers). {{ and }} write a brace. Every param must be used. hop fills the arguments itself for each request: the model never chooses them.
  - fields: what comes back, 1 to 12, each {"name", "about"}, such as {"name": "slots", "about": "a list of start and end times"}. Each comes back as text.

Example: {"name": "Calendar", "server": {"kind": "connector"}, "actions": [{"name": "find a free slot", "does": "Returns available time slots for a given date and duration.", "prompt": "Find the free times on the day asked that are at least as long as the length asked. Give back only the start and the end of each free time, in <the owner's time zone>. Never give back titles, people or places.", "changes": false, "tool": "mcp__claude_ai_Google_Calendar__suggest_time", "params": [{"name": "day", "type": "date", "days_ahead": 60}, {"name": "length", "type": "one_of", "choices": ["15", "30", "60"]}], "arguments": {"attendeeEmails": ["<the owner's address>"], "startTime": "{day}T00:00:00", "endTime": "{day+1}T00:00:00", "durationMinutes": "{length:number}"}, "fields": [{"name": "slots", "about": "a list of start and end times, <the owner's time zone>"}]}]}

hop checks the draft, then tries each action on this Mac with sample values: the run starts, the tool is there, the call is made and stopped before it is sent. Nothing is called. If something is wrong, the answer says what; fix it and call again. If it is right, the owner sees "Claude Code is requesting to add <name>" on Home and in Add resources, on every device and on the web.`
	const listWords = `Lists the custom resources this Mac has on hop: each with its state (live, waiting for the owner, or live with a change waiting) and its whole draft as hop_propose_resource takes it. Call it before you change one: send the whole new draft with replaces set to its name.`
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
	// A day and a time of the owner's are in the owner's time zone, and the asker reads which one it is.
	for what, want := range map[string]string{"params": "in their time zone", "fields": "ends with their time zone"} {
		if got := fmt.Sprint(action["properties"].(map[string]any)[what]); !strings.Contains(got, want) {
			t.Errorf("%s do not say %q: %s", what, want, got)
		}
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
		text != refusal("the hop server said: this device has 5 proposals waiting already. Answer them first.") {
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
	m := startMCP(t, f, s)
	local := strings.Replace(printerDraft, "https://printer.example.com/mcp", "http://127.0.0.1:1/mcp", 1)
	if text, isErr := m.propose(local); !isErr || text != refusal("the dry run of count pages left did not end: it gave no first line.") {
		t.Fatalf("%v %s", isErr, text)
	}
	env, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatal("the dry run did not start:", err)
	}
	for _, line := range strings.Split(string(env), "\n") {
		if strings.HasPrefix(line, "ANTHROPIC_") || strings.HasPrefix(line, "CLAUDE_CODE_OAUTH_TOKEN") {
			t.Errorf("the dry run got %s", line)
		}
	}
	if !strings.Contains(string(env), "MCP_CONNECTION_NONBLOCKING=0") || !strings.Contains(string(env), "HOME=") {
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
}

func TestMCP_NotSignedIn(t *testing.T) {
	m := newMCPTest(t, false)
	if text, isErr := m.propose(calendarDraft); !isErr || text != refusal("this Mac is not signed in to hop. Sign in in the hop app, then try again.") {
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
	if text, _ := real.propose(calendarDraft); text != refusal("Claude Code is not connected to hop on this Mac. Connect it in the hop app, on this Mac's page in Devices, then try again.") {
		t.Fatalf("M2: %s", text)
	}
	writePrivate(filepath.Join(s.Home, "agents.json"), []byte(`{"claude-code":{"key_id":"key-1","name":"hop"}}`))
	if text, _ := real.propose(calendarDraft); text != refusal("Claude Code was not found on this Mac.") {
		t.Fatalf("M3: %s", text)
	}
}
