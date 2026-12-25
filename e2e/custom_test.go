package e2e

// Custom resources set up by Claude Code (docs/internals.md, 4.12 to 4.14):
// hop mcp on the MacBook is started as Claude Code starts hop-device, and
// driven over its standard input and output. A draft is refused with its
// reason, then proposed: it waits on Home on every device and on the web,
// is approved on the second MacBook, registered with every action on, and
// runs on the MacBook with the fake agent. A change waits while the live one
// answers, is approved and takes its place with the grants kept; another is
// denied and changes nothing. The MacBook's files stay registered throughout.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// The descriptions of hop-device's two tools, word for word.
const (
	proposeAbout = `Sets up a custom resource on hop for the owner of this Mac: something live, such as their calendar, that other people's agents may then request one narrow action of, only as far as the owner allows. hop shows your draft to the owner on Home; nothing is shared until they approve it there. Once approved, its actions are on: the owner's connections can request them, and nothing is given until the owner allows it.

Before you call this, talk with the owner: what to share, which actions, and for each what the asker sends and what comes back. Prefer narrow actions ("find a free slot", not "read my calendar"). Then call this tool once with the whole draft.

The draft:
- name: what the owner calls the resource, such as "Calendar".
- replaces: leave it out for a new resource. To change one, give its name (see hop_device_resources) and send the whole new draft. The old one keeps working until the owner approves; then the new one takes its place.
- server: where the tools are. {"kind": "connector"} for a claude.ai connector of this Claude Code (its tools are named mcp__claude_ai_<connector>__<tool>), or {"kind": "url", "url": "https://..."} for an MCP server at an https address that needs no sign in. Servers from your own Claude Code settings are not taken yet.
- actions: 1 to 8. Each action is exactly one call of one tool of that server, and nothing else:
  - name: lower case words that start with a verb, such as "find a free slot".
  - prompt: what the model that runs the action is told, in the owner's words: what to give back, and what never to give back. The owner reads it before approving.
  - changes: true if the call changes anything (creates, sends, deletes, books), else false. The owner sees it.
  - tool: for a connector, the tool's full name as you see it, such as mcp__claude_ai_Google_Calendar__suggest_time; for a url server, the tool's own name.
  - params: what the asker sends, [] for nothing. Each is {"name", "type"}: type date, number, or one_of with "choices" (1 to 20). No free text: a value could carry instructions. A date may have days_back and days_ahead (from today; default 0 and 60). A number may have least and most (default 0 and 1000000).
  - arguments: the tool's arguments as one JSON object, exactly as the call must carry them. Write fixed values as they are. Put a param's value inside a string with {name}; a date shifted by whole days with {name+1} or {name-1}; a number as a JSON number with a string that is only "{name:number}" (for a number param, or a one_of whose choices are all numbers). {{ and }} write a brace. Every param must be used. hop fills the arguments itself for each request: the model never chooses them.
  - fields: what comes back, 1 to 12, each {"name", "about"}, such as {"name": "slots", "about": "a list of start and end times"}. Each comes back as text.

Example: {"name": "Calendar", "server": {"kind": "connector"}, "actions": [{"name": "find a free slot", "prompt": "Find the free times on the day asked that are at least as long as the length asked. Give back only the start and the end of each free time. Never give back titles, people or places.", "changes": false, "tool": "mcp__claude_ai_Google_Calendar__suggest_time", "params": [{"name": "day", "type": "date", "days_ahead": 60}, {"name": "length", "type": "one_of", "choices": ["15", "30", "60"]}], "arguments": {"attendeeEmails": ["<the owner's address>"], "startTime": "{day}T00:00:00", "endTime": "{day+1}T00:00:00", "durationMinutes": "{length:number}"}, "fields": [{"name": "slots", "about": "a list of start and end times"}]}]}

hop checks the draft, then tries each action on this Mac with sample values: the run starts, the tool is there, the call is made and stopped before it is sent. Nothing is called. If something is wrong, the answer says what; fix it and call again. If it is right, the owner sees "Claude Code is requesting to add <name>" on Home on every device and on the web.`
	resourcesAbout = `Lists the custom resources this Mac has on hop: each with its state (live, waiting for the owner, or live with a change waiting) and its whole draft as hop_propose_resource takes it. Call it before you change one: send the whole new draft with replaces set to its name.`
)

// The prompts of the steps: the fake agent answers by their words.
const (
	calPrompt   = "Find the free times on the day asked that are at least as long as the length asked. Give back only the start and the end of each free time, as YYYY-MM-DDTHH:MM to YYYY-MM-DDTHH:MM, one per line. Never give back titles, people or places."
	v2Prompt    = "Version two. Give back only the start and the end of each free time."
	v3Prompt    = "Version three. Give back only the start and the end of each free time."
	brokenCall  = "This is a broken call: the fake agent tries other arguments."
	calendarSet = "Work calendar"
	suggestTool = "mcp__claude_ai_Google_Calendar__suggest_time"
	slotsAbout  = "a list of start and end times"
	theDryRun   = "\nThe dry run tried each action on this Mac with sample values, and stopped each call before it was sent.\nTell the owner it waits for them on Home."
)

// findAction is "find a free slot" of contract 2.2 with the prompt given.
func findAction(prompt string) map[string]any {
	return map[string]any{"name": "find a free slot", "prompt": prompt, "changes": false, "tool": suggestTool,
		"params": []any{map[string]any{"name": "day", "type": "date", "days_back": 0, "days_ahead": 60},
			map[string]any{"name": "length", "type": "one_of", "choices": []string{"15", "30", "60"}}},
		"arguments": map[string]any{"attendeeEmails": []string{"maya@example.com"}, "startTime": "{day}T00:00:00",
			"endTime": "{day+1}T00:00:00", "durationMinutes": "{length:number}", "preferences": map[string]any{"pageSize": 8}},
		"fields": []any{map[string]any{"name": "slots", "about": slotsAbout}}}
}

// countAction is the action a change adds (contract 8.2, step 7).
func countAction() map[string]any {
	return map[string]any{"name": "count free slots", "prompt": "Version two. Give back how many free times the day has.",
		"changes": false, "tool": suggestTool, "params": []any{map[string]any{"name": "day", "type": "date"}},
		"arguments": map[string]any{"attendeeEmails": []string{"maya@example.com"}, "startTime": "{day}T00:00:00",
			"endTime": "{day+1}T00:00:00", "durationMinutes": 30},
		"fields": []any{map[string]any{"name": "count", "about": "a whole number"}}}
}

// change is a change of the Work calendar: its two actions, find a free slot with the prompt given.
func change(prompt string) map[string]any {
	return map[string]any{"name": calendarSet, "replaces": calendarSet, "server": map[string]any{"kind": "connector"},
		"actions": []any{findAction(prompt), countAction()}}
}

// deviceDraft is one custom resource as hop_device_resources lists it.
type deviceDraft struct {
	Name    string `json:"name"`
	State   string `json:"state"`
	Draft   *draft `json:"draft"`
	Waiting *draft `json:"waiting_draft"`
}

type draft struct {
	Name    string `json:"name"`
	Actions []struct {
		Name   string `json:"name"`
		Prompt string `json:"prompt"`
		Params []struct {
			Name      string   `json:"name"`
			DaysBack  *float64 `json:"days_back"`
			DaysAhead *float64 `json:"days_ahead"`
		} `json:"params"`
	} `json:"actions"`
}

// customScenario is the custom resources steps on the MacBook, in order.
type customScenario struct {
	w       *world
	m       *mcpSession // hop-device on the MacBook, as Claude Code keeps it
	files   string      // the MacBook's file resources and switches before the first draft
	checked int         // how many steps checked them since
	add     string      // the proposal that adds the Work calendar
	change  string      // the change that is approved
	grant   int64       // Dev's grant on find a free slot
	params  map[string]string
}

func (s *customScenario) started(t *testing.T) {
	t.Helper()
	if s.m == nil {
		t.Fatal("hop mcp did not start")
	}
}

// filesOf is the MacBook's file resources as the server keeps them: id, name and the actions that are on.
func (s *customScenario) filesOf() string {
	w := s.w
	w.t.Helper()
	var lines []string
	for _, r := range w.resources("maya") {
		if r.Device.ID != w.mac.deviceID || r.Kind == "custom" {
			continue
		}
		var on []string
		for _, a := range r.Actions {
			if a.On {
				on = append(on, a.Name)
			}
		}
		lines = append(lines, fmt.Sprintf("%s %s on:%s", r.ID, r.Name, strings.Join(on, ",")))
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

// filesStay is step 10, checked after each of steps 3 to 9.
func (s *customScenario) filesStay(t *testing.T) {
	t.Helper()
	equal(t, "the MacBook's files and their switches", s.filesOf(), s.files)
	s.checked++
}

// deviceResources is hop_device_resources: the custom resources of the MacBook.
func (s *customScenario) deviceResources(t *testing.T) []deviceDraft {
	t.Helper()
	text, isError := s.m.tool("hop_device_resources", map[string]any{})
	if isError {
		t.Fatalf("hop_device_resources: %s", text)
	}
	if text == "This Mac has no custom resources on hop yet." {
		return nil
	}
	head, body, ok := strings.Cut(text, "\n\n")
	equal(t, "hop_device_resources' first line", head, "This Mac's custom resources on hop. To change one, call hop_propose_resource with replaces set to its name and the whole new draft.")
	var out struct {
		Resources []deviceDraft `json:"resources"`
	}
	if err := json.Unmarshal([]byte(body), &out); !ok || err != nil {
		t.Fatalf("hop_device_resources: %v %s", err, text)
	}
	return out.Resources
}

// calendarOf is the Work calendar as Maya's resources list it, or nil.
func (s *customScenario) calendarOf() *resource { return s.w.resource("maya", calendarSet) }

// slots is a request of Dev's on his grant, with the values of step 5: the slots it gives.
func (s *customScenario) slots(t *testing.T) string {
	t.Helper()
	got := s.w.request("dev", "maya", calendarSet, "find a free slot", map[string]any{"params": s.params})
	if got.bad || got.State != "ran" || got.Res == nil || got.Res.Kind != "fields" || len(got.Res.Fields) != 1 {
		t.Fatalf("find a free slot: %+v (text %q)", got, got.text)
	}
	return got.Res.Fields["slots"]
}

// Step 1: Claude Code starts hop-device, which answers as an MCP server.
func (s *customScenario) hopMCP(t *testing.T) {
	s.m = s.w.mac.deviceMCP()
	// Claude Code 2.1.x asks server/discover first, then falls back to initialize.
	if _, e := s.m.call("server/discover", map[string]any{}); e == nil || e["code"] != float64(-32601) {
		t.Fatalf("server/discover: %v", e)
	}
	res, e := s.m.call("initialize", map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "claude-code", "version": "2.1.353"}})
	info, _ := res["serverInfo"].(map[string]any)
	if e != nil || res["protocolVersion"] != "2025-11-25" || info["name"] != "hop-device" {
		t.Fatalf("initialize: %v %v", res, e)
	}
	s.m.notify("notifications/initialized")
	res, e = s.m.call("tools/list", map[string]any{})
	tools, _ := res["tools"].([]any)
	if e != nil || len(tools) != 2 {
		t.Fatalf("tools/list: %v %v", res, e)
	}
	for i, want := range [][2]string{{"hop_propose_resource", proposeAbout}, {"hop_device_resources", resourcesAbout}} {
		tool, _ := tools[i].(map[string]any)
		equal(t, "tool", tool["name"], any(want[0]))
		equal(t, want[0]+"'s description", tool["description"], any(want[1]))
		if _, ok := tool["inputSchema"].(map[string]any); !ok {
			t.Fatalf("%s has no input schema", want[0])
		}
	}
}

// Step 2: a draft that is not right is refused with the reason, and nothing waits.
func (s *customScenario) refusedDraft(t *testing.T) {
	s.started(t)
	text, isError := s.m.tool("hop_propose_resource", map[string]any{"name": "Broken calendar", "server": map[string]any{"kind": "connector"},
		"actions": []any{map[string]any{"name": "find a free slot", "prompt": "Find the free times on the day asked.", "changes": false,
			"tool": suggestTool, "params": []any{map[string]any{"name": "query", "type": "text"}}, "arguments": map[string]any{"q": "{query}"},
			"fields": []any{map[string]any{"name": "slots", "about": slotsAbout}}}}})
	equal(t, "isError", isError, true)
	equal(t, "a free text param", text, `hop did not take this draft: the param "query" of find a free slot must be of type date, number or one_of. Free text is not taken: a value could carry instructions. Fix it and call hop_propose_resource again.`)

	// The dry run: the fake agent's call carries other arguments than the template gives.
	text, isError = s.m.tool("hop_propose_resource", map[string]any{"name": "Broken calendar", "server": map[string]any{"kind": "connector"},
		"actions": []any{map[string]any{"name": "find a free slot", "prompt": brokenCall, "changes": false, "tool": suggestTool,
			"params": []any{map[string]any{"name": "day", "type": "date"}}, "arguments": map[string]any{"startTime": "{day}T00:00:00"},
			"fields": []any{map[string]any{"name": "slots", "about": slotsAbout}}}}})
	tomorrow := time.Now().AddDate(0, 0, 1).Format(time.DateOnly)
	equal(t, "isError", isError, true)
	equal(t, "a call with other arguments", text, `hop did not take this draft: the dry run of find a free slot called suggest_time with other arguments than the ones your template gives. hop filled them with day = `+
		tomorrow+` as {"startTime":"`+tomorrow+`T00:00:00"} and the call carried {"wrong":true}. Fix it and call hop_propose_resource again.`)
	equal(t, "Maya's agents' requests", len(s.w.proposals("maya")), 0)
	equal(t, "the MacBook's custom resources", len(s.deviceResources(t)), 0)
}

// Step 3: the calendar draft is taken, and waits on Home on every device and on the web.
func (s *customScenario) proposed(t *testing.T) {
	s.started(t)
	w := s.w
	s.files = s.filesOf()
	if s.files == "" {
		t.Fatal("the MacBook has no files registered")
	}
	text, isError := s.m.tool("hop_propose_resource", map[string]any{"name": calendarSet, "server": map[string]any{"kind": "connector"},
		"actions": []any{findAction(calPrompt)}})
	equal(t, "isError", isError, false)
	equal(t, "the answer", text, `Sent to hop. The owner sees "Claude Code is requesting to add Work calendar" on Home, on every device and on the web, and approves or denies it there. Nothing is shared until they approve it. Once approved, every action is on: their connections can request it, and nothing is given until the owner allows it.`+theDryRun)

	// Maya's web session and the second MacBook's door both list it.
	web := w.proposals("maya")
	var viaMac2 struct {
		Proposals []proposalCard `json:"proposals"`
	}
	w.mac2.door("GET", "/api/v1/requests", nil).shaped(t, sWaiting).decode(t, &viaMac2)
	for what, list := range map[string][]proposalCard{"on the web": web, "through the second MacBook": viaMac2.Proposals} {
		if len(list) != 1 {
			t.Fatalf("the agents' requests %s: %+v", what, list)
		}
		p := list[0]
		equal(t, "sentence "+what, p.Sentence.Text, "Claude Code is requesting to add Work calendar")
		equal(t, "device "+what, p.Device.ID+" "+p.Device.Name, w.mac.deviceID+" MacBook")
		equal(t, "agent and kind "+what, p.Agent+" "+p.Kind, "Claude Code add")
	}
	s.add = web[0].ID
	w.proposalID = s.add

	// Its page: the prompt, the param and tool in hop's words, and the dry run.
	p := w.proposal("maya", s.add)
	if p.State != "waiting" || len(p.Actions) != 1 || len(p.Notes) != 0 || p.Resource != nil {
		t.Fatalf("the proposal: %+v", p)
	}
	a := p.Actions[0]
	equal(t, "the prompt", a.Prompt, calPrompt)
	equal(t, "the tool", a.Tool, "suggest_time")
	if len(a.ParamWords) != 2 || a.ParamWords[0].Name != "day" || a.ParamWords[0].Words != "a date, from today to 60 days ahead" ||
		a.ParamWords[1].Words != "one of 15, 30 or 60" {
		t.Fatalf("param_words: %+v", a.ParamWords)
	}
	equal(t, "tool_words", a.ToolWords, "Calls suggest_time in Google Calendar once. hop fills in day and length from the request.")
	equal(t, "changes_words", a.ChangesWords, "")
	equal(t, "server_words", p.ServerWords, "Google Calendar")
	equal(t, "tried_words", p.TriedWords, "Tried on MacBook with sample values. Each call was stopped before it was sent.")
	equal(t, "the exact call", fmt.Sprint(a.Arguments["durationMinutes"]), "{length:number}")

	// The MacBook keeps the draft, waiting, in its own store.
	list := s.deviceResources(t)
	if len(list) != 1 || list[0].Name != calendarSet || list[0].State != "waiting for the owner" || list[0].Waiting == nil || list[0].Draft != nil {
		t.Fatalf("hop_device_resources: %+v", list)
	}
	info, err := os.Stat(filepath.Join(w.mac.home, "custom", w.mac.deviceID+".json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the MacBook's store: %v %v", info, err)
	}
	s.filesStay(t)
}

// Step 4: Maya approves on the second MacBook; the MacBook registers it, every action on (decision 37).
func (s *customScenario) approved(t *testing.T) {
	s.started(t)
	w := s.w
	if s.add == "" {
		t.Fatal("no proposal to approve")
	}
	equal(t, "the answer", w.decideProposal(w.mac2, s.add, "approve").State, "approved")
	eventually(t, 30*time.Second, "the MacBook registers the Work calendar", func() bool {
		r := s.calendarOf()
		return r != nil && r.Setup != nil
	})
	r := s.calendarOf()
	equal(t, "kind, about and device", r.Kind+" "+r.About+" "+r.Device.ID, "custom Set up by Claude Code "+w.mac.deviceID)
	if len(r.Actions) != 1 || r.Actions[0].Name != "find a free slot" || !r.Actions[0].On {
		t.Fatalf("its actions: %+v", r.Actions)
	}
	if r.Setup.ProposalID != s.add || r.Setup.Agent != "Claude Code" || len(r.Setup.Actions) != 1 || r.Setup.Actions[0].Prompt != calPrompt || r.Setup.Waiting != nil {
		t.Fatalf("its setup: %+v", r.Setup)
	}
	equal(t, "nothing waits", len(w.proposals("maya")), 0)
	list := s.deviceResources(t)
	if len(list) != 1 || list[0].State != "live" || list[0].Draft == nil || list[0].Waiting != nil {
		t.Fatalf("hop_device_resources: %+v", list)
	}
	s.filesStay(t)
}

// Step 5: it is on since the approval; Dev requests it with typed values; it runs on the MacBook and gives the fields.
func (s *customScenario) runs(t *testing.T) {
	s.started(t)
	w := s.w
	w.switchAction("maya", calendarSet, "find a free slot", true)
	s.params = map[string]string{"day": time.Now().AddDate(0, 0, 1).Format(time.DateOnly), "length": "30"}
	o := w.request("dev", "maya", calendarSet, "find a free slot", map[string]any{"params": s.params, "period": "1h"})
	told(t, o, "waiting", "Access request not approved yet.")
	card := w.waitingFor("maya", "dev", calendarSet, "find a free slot")
	got, _ := json.Marshal(card.Inputs["params"])
	want, _ := json.Marshal(s.params)
	equal(t, "the card's typed values", string(got), string(want))
	w.decide("maya", o.ID, "allow")
	eventually(t, 30*time.Second, "the MacBook runs it", func() bool { return w.item(o.ID).State == "ran" })
	got2 := w.request("dev", "maya", calendarSet, "find a free slot", map[string]any{"params": s.params})
	if got2.State != "ran" || got2.Res == nil || got2.Res.Kind != "fields" || got2.Res.Fields["slots"] != "10:00 to 10:30" {
		t.Fatalf("fields: %+v", got2)
	}
	equal(t, "runs on the MacBook", w.mac.runs(o.ID), 1)
	for _, c := range []*hopClient{w.home, w.mac2} {
		equal(t, "runs on "+c.ident, c.runs(o.ID), 0)
	}
	g := w.grantOf("dev", calendarSet, "find a free slot")
	if g == nil {
		t.Fatal("Dev holds no grant on find a free slot")
	}
	s.grant = g.ID
	s.filesStay(t)
}

// Step 6: a day past the limit is refused on the MacBook, though the grant lets it through.
func (s *customScenario) outsideLimits(t *testing.T) {
	s.started(t)
	w := s.w
	far := time.Now().AddDate(0, 0, 61).Format(time.DateOnly)
	o := w.request("dev", "maya", calendarSet, "find a free slot", map[string]any{"params": map[string]string{"day": far, "length": "30"}})
	told(t, o, "failed", "The request could not be completed.")
	equal(t, "basis", deref(w.item(o.ID).Basis), "grant")
	contains(t, "the MacBook's log", readFile(t, w.mac.log), "msg=run request="+o.ID+` resource="Work calendar" action="find a free slot" outcome=failed reason=refused`)
	s.filesStay(t)
}

// Step 7: a change waits beside the live one, which answers as it is.
func (s *customScenario) changeWaits(t *testing.T) {
	s.started(t)
	w := s.w
	list := s.deviceResources(t)
	if len(list) != 1 || list[0].State != "live" || list[0].Draft == nil || len(list[0].Draft.Actions) != 1 {
		t.Fatalf("hop_device_resources: %+v", list)
	}
	live := list[0].Draft.Actions[0]
	if live.Prompt != calPrompt || len(live.Params) != 2 || live.Params[0].DaysAhead == nil || *live.Params[0].DaysAhead != 60 {
		t.Fatalf("the live draft: %+v", live)
	}
	text, isError := s.m.tool("hop_propose_resource", change(v2Prompt))
	equal(t, "isError", isError, false)
	equal(t, "the answer", text, `Sent to hop. The owner sees "Claude Code is requesting to change Work calendar" on Home, on every device and on the web. Work calendar keeps working as it is until they approve; then the new one takes its place, whole. People who already hold an action keep it; an action you left out goes, with every grant on it.`+theDryRun)
	ps := w.proposals("maya")
	if len(ps) != 1 || ps[0].Sentence.Text != "Claude Code is requesting to change Work calendar" || ps[0].Kind != "change" {
		t.Fatalf("the agents' requests: %+v", ps)
	}
	s.change = ps[0].ID
	p := w.proposal("maya", s.change)
	equal(t, "the notes", strings.Join(p.Notes, " | "), "Work calendar keeps working as it is until you approve. | People who already hold an action keep it.")
	r := s.calendarOf()
	if p.Resource == nil || p.Resource.ID != r.ID || r.Setup == nil || r.Setup.Waiting == nil || *r.Setup.Waiting != s.change || r.Setup.ProposalID != s.add {
		t.Fatalf("the change %+v of the resource %+v", p.Resource, r.Setup)
	}
	if list := s.deviceResources(t); len(list) != 1 || list[0].State != "live, with a change waiting for the owner" || list[0].Waiting == nil {
		t.Fatalf("hop_device_resources: %+v", list)
	}
	equal(t, "the live one answers", s.slots(t), "10:00 to 10:30")
	s.filesStay(t)
}

// Step 8: Maya approves the change on the web; it takes the place of the old one, and Dev's grant stays.
func (s *customScenario) changeApproved(t *testing.T) {
	s.started(t)
	w := s.w
	if s.change == "" {
		t.Fatal("no change to approve")
	}
	equal(t, "the answer", w.decideProposal("maya", s.change, "approve").State, "approved")
	eventually(t, 30*time.Second, "the MacBook registers the change", func() bool {
		r := s.calendarOf()
		return r != nil && r.Setup != nil && r.Setup.ProposalID == s.change
	})
	r := s.calendarOf()
	var acts []string
	for _, a := range r.Actions {
		acts = append(acts, fmt.Sprintf("%s:%v", a.Name, a.On))
	}
	equal(t, "its actions", strings.Join(acts, ","), "find a free slot:true,count free slots:true")
	if len(r.Setup.Actions) != 2 || r.Setup.Actions[0].Prompt != v2Prompt || r.Setup.Waiting != nil {
		t.Fatalf("its setup: %+v", r.Setup)
	}
	if g := w.grantOf("dev", calendarSet, "find a free slot"); g == nil || g.ID != s.grant {
		t.Fatalf("Dev's grant: %+v", g)
	}
	equal(t, "the new one answers", s.slots(t), "v2 10:00 to 10:30")
	s.filesStay(t)
}

// Step 9: another change, denied: nothing changes, and find a free slot is switched off.
func (s *customScenario) changeDenied(t *testing.T) {
	s.started(t)
	w := s.w
	text, isError := s.m.tool("hop_propose_resource", change(v3Prompt))
	equal(t, "isError", isError, false)
	contains(t, "the answer", text, `"Claude Code is requesting to change Work calendar"`)
	ps := w.proposals("maya")
	if len(ps) != 1 || ps[0].ID == s.change {
		t.Fatalf("the agents' requests: %+v", ps)
	}
	equal(t, "the answer", w.decideProposal("maya", ps[0].ID, "deny").State, "denied")
	eventually(t, 30*time.Second, "the MacBook drops the denied draft", func() bool {
		list := s.deviceResources(t)
		return len(list) == 1 && list[0].State == "live" && list[0].Waiting == nil
	})
	r := s.calendarOf()
	if len(r.Actions) != 2 || !r.Actions[0].On || !r.Actions[1].On || r.Setup == nil || r.Setup.ProposalID != s.change ||
		r.Setup.Actions[0].Prompt != v2Prompt || r.Setup.Waiting != nil {
		t.Fatalf("the Work calendar after the deny: %+v %+v", r.Actions, r.Setup)
	}
	equal(t, "nothing waits", len(w.proposals("maya")), 0)
	equal(t, "it answers as before", s.slots(t), "v2 10:00 to 10:30")
	w.switchAction("maya", calendarSet, "find a free slot", false)
	s.filesStay(t)
}

// Step 10: the MacBook's files stayed registered, with their switches, through steps 3 to 9.
func (s *customScenario) filesStayed(t *testing.T) {
	equal(t, "steps that checked the files", s.checked, 7)
	s.filesStay(t)
	s.m.stop()
}

// integration is hop's own Google Calendar, set up on the second MacBook by
// one click in its app: drafted by hop, tried, sent, approved by the click
// and registered with every action on, with nothing left waiting on Home. The
// MacBook has one already, which Claude Code set up. Dev's request runs there.
func (w *world) integration(t *testing.T) {
	type item struct {
		ID, State, Problem string
		Account            *string
		Actions            []struct{ Name, Prompt string }
	}
	calendar := func(c *hopClient) item {
		t.Helper()
		r := c.door("GET", "/local/v1/integrations", nil)
		var out struct{ Integrations []item }
		if err := json.Unmarshal([]byte(r.text), &out); r.status != 200 || err != nil || len(out.Integrations) != 2 {
			t.Fatalf("integrations: %d %s", r.status, r.text)
		}
		equal(t, "Google Drive, which this Claude Code does not have", out.Integrations[1].State, "not_connected")
		return out.Integrations[0]
	}
	equal(t, "on the MacBook", calendar(w.mac).State, "added")
	offer := calendar(w.mac2)
	if offer.ID != "google-calendar" || offer.State != "offer" || offer.Account == nil || len(offer.Actions) != 2 {
		t.Fatalf("the offer: %+v", offer)
	}
	add := func(account string) reply {
		return w.mac2.door("POST", "/local/v1/integrations/add", map[string]string{"id": offer.ID, "account": account})
	}
	if r := add(""); r.status != 400 || strings.TrimSpace(r.text) != "Type the address of the Google account this calendar is in." {
		t.Fatalf("with no account known: %d %s", r.status, r.text)
	}
	if r := add("maya@example.com"); r.status != 200 {
		t.Fatalf("add: %d %s", r.status, r.text)
	}
	eventually(t, 30*time.Second, "it is added", func() bool { return calendar(w.mac2).State == "added" })
	if a := calendar(w.mac2).Account; a == nil || *a != "maya@example.com" {
		t.Fatalf("the account it is set up for: %v", a)
	}
	equal(t, "nothing waits on Home", len(w.proposals("maya")), 0)
	r := w.resource("maya", "Google Calendar")
	if r == nil || r.Setup == nil || r.Device.ID != w.mac2.deviceID || len(r.Actions) != 2 || !r.Actions[0].On || !r.Actions[1].On {
		t.Fatalf("the resource: %+v", r)
	}
	for i, a := range r.Setup.Actions {
		equal(t, "the prompt Maya saw before the click", a.Prompt, offer.Actions[i].Prompt)
	}

	params := map[string]string{"day": time.Now().AddDate(0, 0, 1).Format(time.DateOnly), "length": "30"}
	o := w.request("dev", "maya", "Google Calendar", "find a free slot", map[string]any{"params": params, "period": "1h"})
	told(t, o, "waiting", "Access request not approved yet.")
	w.decide("maya", o.ID, "allow")
	eventually(t, 30*time.Second, "the second MacBook runs it", func() bool { return w.item(o.ID).State == "ran" })
	got := w.request("dev", "maya", "Google Calendar", "find a free slot", map[string]any{"params": params})
	if got.State != "ran" || got.Res == nil || got.Res.Fields["slots"] != "18:30 to 24:00\nTimes are in UTC+05:30." {
		t.Fatalf("fields: %+v", got)
	}
	equal(t, "runs on the second MacBook", w.mac2.runs(o.ID), 1)
}
