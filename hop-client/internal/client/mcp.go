package client

// hop mcp is the MCP server Claude Code starts on this Mac as hop-device
// (contract part 3): JSON-RPC over standard input and output, one message a
// line. Its tools set up custom resources: a draft is checked, tried on this
// Mac with every call stopped before it is sent, kept in this device's store,
// and sent to the server for the owner to approve.

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/conscience-ai/netlayer/hop-client/internal/agent"
	"github.com/conscience-ai/netlayer/hop-client/internal/box"
	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// dryLimit is how long one listing run or dry run of hop mcp may take.
var dryLimit = 90 * time.Second

const mcpInstructions = "hop-device sets up custom resources on hop for the owner of this Mac. Use hop_propose_resource only after you agreed the resource with the owner."

// proposeSchema is hop_propose_resource's input, word for word (contract 2.1).
const proposeSchema = `{
  "type": "object",
  "additionalProperties": false,
  "required": ["name", "server", "actions"],
  "properties": {
    "name": {
      "type": "string", "minLength": 1, "maxLength": 60,
      "description": "What the owner calls the resource, such as Calendar."
    },
    "replaces": {
      "type": "string", "maxLength": 60,
      "description": "Leave out for a new resource. To change one, the name of the custom resource it takes the place of, as hop_device_resources lists it."
    },
    "server": {
      "type": "object", "additionalProperties": false, "required": ["kind"],
      "properties": {
        "kind": {"type": "string", "enum": ["connector", "url"], "description": "connector: a claude.ai connector of this Claude Code. url: an MCP server that needs no sign in, at an https address or on this Mac."},
        "name": {"type": "string", "maxLength": 60, "description": "For kind connector only, when its tools are named with an id: the connector as the owner knows it, such as Google Calendar."},
        "url": {"type": "string", "maxLength": 500, "description": "For kind url only: the server's address, https://... or http://localhost:<port>/... It is used as it is: no ${NAME}. hop's server is told only the host and the port, never the rest."}
      }
    },
    "actions": {
      "type": "array", "minItems": 1, "maxItems": 8,
      "items": {
        "type": "object", "additionalProperties": false,
        "required": ["name", "does", "prompt", "changes", "tool", "params", "arguments"],
        "properties": {
          "name": {"type": "string", "pattern": "^[a-z][a-z0-9 '-]{0,63}$", "description": "Lower case words that start with a verb, as another person reads them: list open tasks due by a date, not list what i have to finish."},
          "does": {"type": "string", "minLength": 1, "maxLength": 160, "description": "What it does, in one line of plain technical words, such as Returns available time slots for a given date and duration."},
          "prompt": {"type": "string", "minLength": 1, "maxLength": 2000, "description": "What the model that runs the action is told, in the owner's words: what to give back, and what never to give back. The owner can open it before approving. The model is also told the date and the time of the run."},
          "changes": {"type": "boolean", "description": "true if the call changes anything (creates, sends, deletes, books), else false. The owner sees it, and such an action is not picked at first."},
          "effect": {"type": "string", "maxLength": 100, "description": "Only with changes true: what people the owner allows can do, in words that complete people you allow can, such as put events in your calendar."},
          "question": {"type": "boolean", "description": "true if the asker sends a question in their own words and gets a text back. The call is the same each time, and only the model that reads what comes back sees the question. Then params is [] and fields is left out."},
          "tool": {"type": "string", "minLength": 1, "maxLength": 200, "description": "connector: the tool's full name as you see it, such as mcp__claude_ai_Google_Calendar__suggest_time. url: the tool's own name, such as suggest_time."},
          "params": {
            "type": "array", "maxItems": 8, "description": "What the asker sends, [] for nothing. No free text: a value could carry instructions, so words of the asker are only taken as a question. A date may have days_back and days_ahead (from today; default 0 and 60), a number least and most (default 0 and 1000000), and one_of has choices, each written as text, numbers too, such as \"30\".",
            "items": {
              "type": "object", "additionalProperties": false, "required": ["name", "type"],
              "properties": {
                "name": {"type": "string", "pattern": "^[a-z0-9_]{1,40}$"},
                "type": {"type": "string", "enum": ["date", "number", "one_of"], "description": "A date is a day of the owner's, in their time zone: write the arguments so."},
                "choices": {"type": "array", "minItems": 1, "maxItems": 20, "items": {"type": "string", "minLength": 1, "maxLength": 60}},
                "days_back": {"type": "integer", "minimum": 0, "maximum": 3650},
                "days_ahead": {"type": "integer", "minimum": 0, "maximum": 3650},
                "least": {"type": "number"},
                "most": {"type": "number"}
              }
            }
          },
          "arguments": {"type": "object", "description": "The tool's arguments as one JSON object, exactly as the call must carry them, with every argument the tool's own schema requires: a dry run stops before the call, so hop cannot always tell that one is missing. Write fixed values as they are. Put a param's value inside a string with {name}; a date shifted by whole days with {name+1} or {name-1}; a number as a JSON number with a string that is only {name:number} (for a number param, or a one_of whose choices are all numbers). {{ and }} write a brace. Every param must be used. The run can read at most 50000 characters of what the tool gives back, so where the tool takes a page size, set a small one."},
          "fields": {
            "type": "array", "maxItems": 12, "description": "What comes back: 1 to 12, or none for a question. Each comes back as text of at most 2000 characters.",
            "items": {
              "type": "object", "additionalProperties": false, "required": ["name", "about"],
              "properties": {
                "name": {"type": "string", "pattern": "^[a-z0-9_]{1,40}$"},
                "about": {"type": "string", "minLength": 1, "maxLength": 100, "description": "What it is, such as a list of names. One that holds times ends with their time zone, such as a list of start and end times, Asia/Kolkata, and the prompt asks for the times in that zone."}
              }
            }
          }
        }
      }
    }
  }
}`

const proposeAbout = `Sets up a custom resource on hop for the owner of this Mac: something live, such as their calendar, that other people's agents may then request one narrow action of, only as far as the owner allows. hop shows your draft to the owner on Home and in Add resources; nothing is shared until they approve it there. Once approved, the actions the owner picks are on: the owner's connections can request them, and nothing is given until the owner allows it.

Before you call this, talk with the owner: what to share, which actions, and for each what the asker sends and what comes back. Prefer narrow actions ("find a free slot", not "read my calendar"). Then call this tool once with the whole draft.

The draft (each field's own description has its rules):
- name: what the owner calls the resource, such as "Calendar".
- replaces: leave it out for a new resource. To change one, give its name (see hop_device_resources) and send the whole new draft. The old one keeps working until the owner approves; then the new one takes its place.
- server: where the tools are. {"kind": "connector"} for a claude.ai connector of this Claude Code (its tools are named mcp__claude_ai_<connector>__<tool>), or {"kind": "url", "url": "..."} for an MCP server that needs no sign in, at an https address or on this Mac (http://localhost:<port>/mcp). When the connector's tools are named with an id, as in the Claude desktop app (mcp__<id>__<tool>), give its name as the owner knows it too, {"kind": "connector", "name": "Google Calendar"}, and hop finds it by that. Servers from your own Claude Code settings are not taken yet.
- actions: 1 to 8. Each is exactly one call of one tool of that server, and nothing else. hop fills the call's arguments itself for each request, from the values the asker sent: the model that runs it never chooses them.

Example: {"name": "Calendar", "server": {"kind": "connector"}, "actions": [{"name": "find a free slot", "does": "Returns available time slots for a given date and duration.", "prompt": "Find the free times on the day asked that are at least as long as the length asked. Give back only the start and the end of each free time, in <the owner's time zone>. Never give back titles, people or places.", "changes": false, "tool": "mcp__claude_ai_Google_Calendar__suggest_time", "params": [{"name": "day", "type": "date", "days_ahead": 60}, {"name": "length", "type": "one_of", "choices": ["15", "30", "60"]}], "arguments": {"attendeeEmails": ["<the owner's address>"], "startTime": "{day}T00:00:00", "endTime": "{day+1}T00:00:00", "durationMinutes": "{length:number}"}, "fields": [{"name": "slots", "about": "a list of start and end times, <the owner's time zone>"}]}]}

hop checks the draft, then tries each action on this Mac with sample values: the run starts, the tool is there, the call is made and stopped before it is sent. Nothing is called. If something is wrong, the answer says what, and whether to fix the draft and call again or to tell the owner. If it is right, the owner sees "Claude Code is requesting to add <name>" on Home and in Add resources, on every device and on the web.`

const resourcesAbout = `Lists the custom resources this Mac has on hop: each with its state (live, waiting for the owner, or live with a change waiting) and its whole draft as hop_propose_resource takes it, and the drafts the owner denied lately: ask the owner before you propose one of those again. Call it before you change one: send the whole new draft with replaces set to its name.`

// mcpTools is the answer of tools/list.
func mcpTools() map[string]any {
	return map[string]any{"tools": []map[string]any{
		{"name": "hop_propose_resource", "description": proposeAbout, "inputSchema": json.RawMessage(proposeSchema)},
		{"name": "hop_device_resources", "description": resourcesAbout,
			"inputSchema": json.RawMessage(`{"type": "object", "properties": {}, "additionalProperties": false}`)},
	}}
}

// protocols are the versions of MCP hop mcp answers in kind.
var protocols = []string{"2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25"}

// MCP is hop mcp. It ends when stdin or ctx ends.
func MCP(ctx context.Context, s Settings, stdin io.Reader, stdout io.Writer) error {
	a, err := agentOf(s)
	if err != nil {
		return err
	}
	if ca, ok := a.(*claudeAgent); ok {
		// The runs get the environment hop app would have, never the one of
		// the Claude Code session that started hop mcp (its ANTHROPIC_BASE_URL
		// would send the dry run's model calls to that session).
		ca.env = []string{}
		for _, kv := range os.Environ() {
			if strings.HasPrefix(kv, "HOME=") || strings.HasPrefix(kv, "USER=") {
				ca.env = append(ca.env, kv)
			} else if dir, ok := strings.CutPrefix(kv, configDirKey+"="); ok {
				ca.env = append(ca.env, "CLAUDE_CONFIG_DIR="+dir)
			}
		}
	}
	sc, ok := a.(agent.Scoped)
	if !ok {
		return errors.New("hop mcp needs an agent that runs custom resources")
	}
	m := &mcpServer{s: s, agent: sc, out: stdout, calls: map[string]context.CancelFunc{}}
	return m.serve(ctx, stdin)
}

type mcpServer struct {
	s     Settings
	agent agent.Scoped
	wmu   sync.Mutex // one writer
	out   io.Writer
	cmu   sync.Mutex
	calls map[string]context.CancelFunc // each tools/call by its id, until it ends
}

type rpcIn struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type rpcCall struct {
	rpcIn
	ctx context.Context
}

func (m *mcpServer) send(v map[string]any) {
	v["jsonrpc"] = "2.0"
	data, _ := json.Marshal(v)
	m.wmu.Lock()
	defer m.wmu.Unlock()
	m.out.Write(append(data, '\n'))
}

func (m *mcpServer) result(id json.RawMessage, result any) {
	m.send(map[string]any{"id": id, "result": result})
}

func (m *mcpServer) fail(id json.RawMessage, code int, message string) {
	m.send(map[string]any{"id": id, "error": map[string]any{"code": code, "message": message}})
}

// idKey is a request id as a key: the same id, number or string, as sent.
func idKey(id json.RawMessage) string {
	var v any
	json.Unmarshal(id, &v)
	data, _ := json.Marshal(v)
	return string(data)
}

// serve reads stdin: ping and notifications/cancelled are handled at once,
// every other request one at a time, in order.
func (m *mcpServer) serve(ctx context.Context, stdin io.Reader) error {
	base, end := context.WithCancel(ctx)
	defer end()
	queue := make(chan rpcCall, 256)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for c := range queue {
			m.handle(c)
		}
	}()
	type read struct {
		line    []byte
		tooLong bool
		err     error
	}
	lines := make(chan read)
	go func() { // a read of stdin cannot be ended, not even by closing it
		r := bufio.NewReader(stdin)
		for {
			line, tooLong, err := agent.ReadLine(r, 1<<20)
			select {
			case lines <- read{line, tooLong, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	for {
		var got read
		select {
		case got = <-lines:
		case <-ctx.Done(): // a SIGTERM ends it as the end of stdin does: Claude Code shows that it ended
			got.err = ctx.Err()
		}
		line, tooLong, err := got.line, got.tooLong, got.err
		var in rpcIn
		switch {
		case len(strings.TrimSpace(string(line))) == 0 && !tooLong:
		case tooLong || json.Unmarshal(line, &in) != nil:
			m.fail(json.RawMessage("null"), -32700, "Parse error")
		case len(in.ID) == 0: // a notification: never answered
			if in.Method == "notifications/cancelled" {
				var p struct {
					RequestID json.RawMessage `json:"requestId"`
				}
				json.Unmarshal(in.Params, &p)
				m.cmu.Lock()
				if cancel, ok := m.calls[idKey(p.RequestID)]; ok {
					cancel()
				}
				m.cmu.Unlock()
			}
		case in.Method == "ping":
			m.result(in.ID, map[string]any{})
		case in.Method == "tools/call":
			callCtx, cancel := context.WithCancel(base)
			m.cmu.Lock()
			m.calls[idKey(in.ID)] = cancel
			m.cmu.Unlock()
			queue <- rpcCall{in, callCtx}
		default:
			queue <- rpcCall{in, base}
		}
		if err != nil { // the end ends every call
			end()
			close(queue)
			<-done
			return nil
		}
	}
}

func (m *mcpServer) handle(c rpcCall) {
	switch c.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(c.Params, &p)
		version := "2025-11-25"
		if slices.Contains(protocols, p.ProtocolVersion) {
			version = p.ProtocolVersion
		}
		m.result(c.ID, map[string]any{"protocolVersion": version, "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]any{"name": "hop-device", "version": "1"}, "instructions": mcpInstructions})
	case "tools/list":
		m.result(c.ID, mcpTools())
	case "tools/call":
		defer func() {
			m.cmu.Lock()
			if cancel, ok := m.calls[idKey(c.ID)]; ok {
				cancel()
				delete(m.calls, idKey(c.ID))
			}
			m.cmu.Unlock()
		}()
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		json.Unmarshal(c.Params, &p)
		var text string
		var isError, answered bool
		switch p.Name {
		case "hop_propose_resource":
			text, isError, answered = m.propose(c.ctx, p.Arguments)
		case "hop_device_resources":
			text, isError = m.resources(c.ctx)
			answered = c.ctx.Err() == nil
		default:
			m.fail(c.ID, -32602, "unknown tool")
			return
		}
		if answered { // a cancelled call gets no reply
			m.result(c.ID, map[string]any{"content": []map[string]string{{"type": "text", "text": text}}, "isError": isError})
		}
	default:
		m.fail(c.ID, -32601, "Method not found")
	}
}

const notSignedIn = "this Mac is not signed in to hop. Sign in in the hop app, then try again."

// customsOf is the store of the device this Mac is signed in as, and its
// config.json. The error is notSignedIn, also when the server has ended the
// sign in; one that does not answer is not asked again.
func customsOf(ctx context.Context, home string) (*Customs, Config, error) {
	cfg, err := LoadConfig(home)
	if err != nil {
		return nil, cfg, notDraftError(notSignedIn)
	}
	c := &Customs{Home: home, DeviceID: cfg.DeviceID, API: &API{Base: cfg.Server, Token: cfg.Token}}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if _, err := c.API.Call(ctx, "GET", "/api/v1/client/me", nil, nil); signedOut(err) {
		return nil, cfg, notDraftError(notSignedIn)
	}
	return c, cfg, nil
}

// resources is hop_device_resources (contract 3.5).
func (m *mcpServer) resources(ctx context.Context) (string, bool) {
	c, _, err := customsOf(ctx, m.s.Home)
	if err != nil {
		return err.Error(), true
	}
	c.Answers(ctx)
	st, err := c.read()
	if err != nil {
		return "this Mac's store of custom resources cannot be read.", true
	}
	if len(st.Resources) == 0 && len(st.Denied) == 0 {
		return "This Mac has no custom resources on hop yet.", false
	}
	type item struct {
		Name         string `json:"name"`
		State        string `json:"state"`
		Draft        *Draft `json:"draft,omitempty"`
		WaitingDraft *Draft `json:"waiting_draft,omitempty"`
	}
	items := []item{}
	for _, e := range st.Resources {
		it := item{Name: e.Name}
		if e.Live != nil {
			it.State, it.Draft = "live", &e.Live.Draft
		}
		if e.Waiting != nil {
			it.WaitingDraft = &e.Waiting.Def.Draft
			it.State = "waiting for the owner"
			if e.Live != nil {
				it.State = "live, with a change waiting for the owner"
			}
		}
		items = append(items, it)
	}
	out := struct {
		Resources []item   `json:"resources"`
		Denied    []denied `json:"denied,omitempty"`
	}{items, st.Denied}
	data, _ := json.MarshalIndent(out, "", "  ")
	return "This Mac's custom resources on hop. To change one, call hop_propose_resource with replaces set to its name and the whole new draft.\n\n" + string(data), false
}

// decision is what a draft becomes: an add with a new key, an add that takes
// the key of a waiting add, or a change of a live one (3.6 step 4).
type decision struct {
	kind     string // add | change
	index    int    // the entry it goes in; -1 for a new one
	key      string
	oldName  string // change: the live one's name
	replaced bool   // a waiting draft is replaced
}

// decide checks S1 to S4 against the store, and decides.
func decide(st customStore, name, replaces string) (decision, error) {
	i := -1
	if replaces != "" {
		// the very name first: a store from before this may hold two that differ only in case
		if i = slices.IndexFunc(st.Resources, func(e customEntry) bool { return e.Name == replaces }); i < 0 {
			i = slices.IndexFunc(st.Resources, func(e customEntry) bool { return e.goesBy(replaces) })
		}
		if i < 0 {
			return decision{}, refusedError(fmt.Sprintf(`this Mac has no custom resource named "%s". Call hop_device_resources to see the ones it has.`, replaces))
		}
	}
	waiting := 0
	for j, e := range st.Resources {
		switch {
		case j == i:
		case !e.goesBy(name):
			if e.Waiting != nil {
				waiting++
			}
		case i < 0:
			return decision{}, refusedError(fmt.Sprintf(`this Mac already has a custom resource named "%s". To change it, call hop_propose_resource again with replaces set to "%s".`, name, name))
		default:
			return decision{}, refusedError(fmt.Sprintf(`this Mac already has another custom resource named "%s".`, name))
		}
	}
	switch {
	case i < 0 && len(st.Resources) >= maxCustom:
		return decision{}, notDraftError(fmt.Sprintf("this Mac has %d custom resources already.", maxCustom))
	case waiting >= maxWaiting:
		return decision{}, notDraftError(fmt.Sprintf("%d drafts of this Mac wait for the owner already. They answer one on Home first.", maxWaiting))
	case i < 0:
		return decision{kind: "add", index: -1}, nil
	}
	e := st.Resources[i]
	d := decision{kind: "add", index: i, key: e.Key, replaced: e.Waiting != nil}
	if e.Live != nil {
		d.kind, d.oldName = "change", e.Name
	}
	return d, nil
}

// propose is hop_propose_resource (contract 3.6). answered is false when the
// call was cancelled: it then sends nothing and gets no reply.
func (m *mcpServer) propose(ctx context.Context, args json.RawMessage) (text string, isError, answered bool) {
	d, problem := decodeDraft(args)
	var t taken
	var err error = refusedError(problem)
	if problem == "" {
		t, err = takeDraft(ctx, m.s, m.agent, d, nil)
	}
	switch {
	case err != nil && ctx.Err() != nil && (problem != "" || errors.Is(err, ctx.Err())):
		return "", false, false
	case err != nil:
		end := " Fix it and call hop_propose_resource again."
		var no notDraftError
		if errors.As(err, &no) {
			end = " Nothing is wrong with the draft: tell the owner."
		}
		return "hop did not take this draft: " + err.Error() + end, true, true
	case !t.confirmed:
		return fmt.Sprintf(`hop could not confirm that the hop server got this. If "Claude Code is requesting to %s %s" shows on Home and in Add resources, it is there; if not, it is dropped in a few minutes and you can call hop_propose_resource again.`, t.kind, t.shown), false, true
	}
	takes := ""
	if t.replaced {
		takes = " It takes the place of the one that was waiting."
	}
	first := fmt.Sprintf(`Sent to hop. The owner sees "Claude Code is requesting to add %s" on Home and in Add resources, on every device and on the web, and approves or denies it there. Nothing is shared until they approve it. Once approved, the actions they pick are on: their connections can request them, and nothing is given until the owner allows it.`, t.shown)
	if t.kind == "change" {
		first = fmt.Sprintf(`Sent to hop. The owner sees "Claude Code is requesting to change %s" on Home and in Add resources, on every device and on the web. %s keeps working as it is until they approve; then the new one takes its place, whole. What people hold on an action stays while it makes the same call. An action that calls another server or tool, or with other arguments, params, choices or limits, starts anew: every grant on it ends, and every rule that allows it. An action you left out goes, with every grant and rule on it.`, t.shown, t.shown)
		if t.moved {
			first += " " + otherAccount + " So every action of it starts anew."
		}
	}
	return first + takes + "\nThe dry run tried each action on this Mac with sample values, and stopped each call before it was sent.\nTell the owner it waits for them on Home and in Add resources.", false, true
}

// taken is a draft that this device keeps, waiting, and sent to the server.
type taken struct {
	id        string // the proposal's
	kind      string // add | change
	shown     string // the name the owner sees it under
	replaced  bool   // it took the place of a waiting draft
	moved     bool   // a change of one that was set up with another claude.ai account
	confirmed bool   // the server said that it has it
}

// sampleQuestion is what an action that takes a question is tried with.
const sampleQuestion = "What is this about?"

// atOnce does n runs, four at a time: each is a Claude Code of its own.
func atOnce(n int, do func(i int)) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i := range n {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			do(i)
		})
	}
	wg.Wait()
}

// dryRun is what the dry run of one action gave.
type dryRun struct {
	tool    string   // the tool's full name in the run
	others  []string // the server's other tools
	problem error    // why it did not pass: a refusedError, or a notDraftError
	stopped bool     // no call of it was sent
}

// tryAction is the dry run of one action with sample values.
func tryAction(ctx context.Context, sc agent.Scoped, server wire.ProposalServer, deny []string, a DraftAction) dryRun {
	r := dryRun{tool: a.Tool, stopped: true}
	if server.Kind == "url" {
		r.tool = "mcp__custom__" + shownPart(a.Tool)
	}
	bd := boundOf(server, r.tool)
	sample, err := fill(a, samples(a.Params, now()))
	if err != nil {
		r.problem = refusedError(fmt.Sprintf("the arguments of %s could not be filled.", a.Name))
		return r
	}
	fields, question := a.Fields, ""
	if a.Question {
		fields, question = answerField, sampleQuestion
	}
	b, err := box.New("")
	if err != nil {
		r.problem = notDraftError("this Mac could not make a box for the dry run.")
		return r
	}
	defer b.Remove()
	ctx, cancel := context.WithTimeout(ctx, dryLimit)
	defer cancel()
	rec, err := sc.Custom(ctx, agent.CustomJob{Dir: b.Dir, Tmp: b.Tmp, Mode: "dry", Server: runServer(server), Deny: deny,
		Tool: r.tool, Arguments: sample, Prompt: a.Prompt, Action: a.Name, Fields: fields, Question: question, Now: now(),
		Init: func(rec agent.Record) bool { return initDry(rec, bd, a.Name) == "" }})
	r.others, r.problem = checkDry(rec, bd, a)
	if err != nil {
		r.problem = didNotEnd(a.Name, lineOf(ctx, err))
	}
	r.stopped = stopped(rec, bd)
	return r
}

// triedError is why the dry run of an action did not pass.
type triedError struct {
	action string
	reason error
}

func (e triedError) Error() string { return e.reason.Error() }
func (e triedError) Unwrap() error { return e.reason }

// notDraftError is a refusal that no change of the draft helps.
type notDraftError string

func (e notDraftError) Error() string { return string(e) }

// takeDraft checks a draft, tries each action on this Mac, keeps the draft
// and sends it to the server (contract 3.6), for hop mcp and for an
// integration. on is what the owner picked, nil when nobody has yet: an action
// not picked that cannot be tried is left out. Its error is a refusedError, a
// notDraftError or a triedError of one, the reason in a sentence, or ctx's when it was cancelled: nothing is kept then.
func takeDraft(ctx context.Context, s Settings, sc agent.Scoped, d Draft, on []string) (taken, error) {
	refuse := func(err error) (taken, error) {
		if ctx.Err() != nil {
			return taken{}, ctx.Err()
		}
		return taken{}, err
	}
	if problem := checkDraft(&d); problem != "" {
		return refuse(refusedError(problem))
	}
	c, cfg, err := customsOf(ctx, s.Home) // before the dry runs, which take a minute
	if err != nil {
		return refuse(err)
	}
	if s.FakeAgent == "" {
		if readKeyID(s.Home) == "" {
			return refuse(notDraftError("Claude Code is not connected to hop on this Mac. Connect it in the hop app, on this Mac's page in Devices, then try again."))
		}
		if _, err := agent.FindClaude(s.ClaudeBin); err != nil {
			return refuse(notDraftError("Claude Code was not found on this Mac."))
		}
	}
	c.Answers(ctx)
	st, err := c.read()
	if err != nil {
		return refuse(notDraftError("this Mac's store of custom resources cannot be read."))
	}
	replaces := d.Replaces
	if _, err := decide(st, d.Name, replaces); err != nil {
		return refuse(err)
	}
	fillDefaults(&d)

	// The listing run, for a connector: its shown name, and the others to deny.
	server := wire.ProposalServer{Kind: "url", URL: d.Server.URL}
	var deny []string
	account := ""
	if d.Server.Kind == "connector" {
		part, _, _ := splitTool(d.Actions[0].Tool)
		b, err := box.New("")
		if err != nil {
			return refuse(notDraftError("this Mac could not make a box for the dry run."))
		}
		listCtx, cancel := context.WithTimeout(ctx, dryLimit)
		states, err := sc.Servers(listCtx, b.Dir, b.Tmp)
		account, _ = sc.Account(listCtx, b.Tmp) // "" when it does not say: then no run is held to it
		cancel()
		b.Remove()
		if ctx.Err() != nil {
			return taken{}, ctx.Err()
		}
		if err != nil {
			return refuse(didNotEnd(d.Actions[0].Name, lineOf(listCtx, err)))
		}
		var fit []string
		for _, s := range states {
			if shownPart(s.Name) == part && s.Status == "connected" {
				fit = append(fit, s.Name)
			}
		}
		switch {
		case len(fit) == 0:
			return refuse(refusedError(fmt.Sprintf("Claude Code on this Mac has no connected claude.ai connector for %s. Connect it in Claude Code, then try again.", d.Actions[0].Tool)))
		case len(fit) > 1: // each could be another account
			return refuse(notDraftError(fmt.Sprintf("%d connectors of Claude Code have tools of this name: %s. Rename one at claude.ai, then try again.", len(fit), listWith(fit, " and "))))
		}
		server = wire.ProposalServer{Kind: "connector", Name: fit[0]}
		for _, s := range states {
			if s.Name != server.Name {
				deny = append(deny, s.Name)
			}
		}
	}

	// A url server says itself what its tools need. The dry runs judge the rest,
	// so a list that cannot be read stops nothing.
	if d.Server.Kind == "url" && s.FakeAgent == "" {
		tools, err := listTools(ctx, d.Server.URL)
		if err != nil {
			slog.Info("a server's own list of tools could not be read", "name", d.Name)
		}
		for _, a := range d.Actions {
			if problem := listed(tools, a); problem != "" {
				return refuse(refusedError(problem))
			}
		}
	}

	// The dry run of each action, a few at a time, and then what each gave, in order.
	def := Live{Draft: d, Server: server, Account: account}
	runs := make([]dryRun, len(d.Actions))
	atOnce(len(runs), func(i int) { runs[i] = tryAction(ctx, sc, server, deny, d.Actions[i]) })
	if ctx.Err() != nil {
		return taken{}, ctx.Err()
	}
	var tried []DraftAction
	for i, a := range d.Actions {
		r := runs[i]
		if r.problem != nil && (on == nil || slices.Contains(on, a.Name) || !r.stopped) {
			return taken{}, triedError{a.Name, r.problem}
		}
		if r.problem != nil { // it would be added switched off: it does not hold up the picked ones
			why, _, _ := strings.Cut(r.problem.Error(), ". ") // what follows can hold the call's arguments
			slog.Warn("an action that was not picked is left out", "name", d.Name, "why", why)
			continue
		}
		tried = append(tried, a)
		def.Actions = append(def.Actions, LiveAction{Name: a.Name, Tool: r.tool, OtherTools: r.others, Answer: a.answer})
	}
	d.Actions, def.Draft.Actions = tried, tried

	// A sign out or a Change server during the dry runs: this device's store and
	// server are others now.
	if is, err := LoadConfig(s.Home); err != nil {
		return refuse(notDraftError(notSignedIn))
	} else if is.Server != cfg.Server || is.Token != cfg.Token {
		return refuse(notDraftError("this Mac's sign in to hop changed while the draft was tried."))
	}

	// From here the call is no longer cancelled: it ends as it would.
	ctx = context.WithoutCancel(ctx)
	c.Answers(ctx)
	id := newUUID()
	def.ProposalID = id
	var dec decision
	var no error
	var before *customEntry
	moved := false
	told := server // what hop's server is told of it
	err = c.update(func(st *customStore) {
		if dec, no = decide(*st, d.Name, replaces); no != nil {
			return
		}
		if len(st.Salt) == 0 && (server.Kind == "url" || account != "") {
			st.Salt = make([]byte, 16)
			rand.Read(st.Salt)
		}
		if server.Kind == "url" {
			told.URL = toldURL(server.URL, st.Salt)
		} else if account != "" { // the same app of another account is another call
			told.Name += "#" + saltedMark(strings.ToLower(account), st.Salt)
		}
		st.Denied = slices.DeleteFunc(st.Denied, func(n denied) bool { return strings.EqualFold(n.Name, d.Name) })
		w := &Waiting{ProposalID: id, Kind: dec.kind, SentAt: time.Now().UTC().Format(time.RFC3339), Def: def}
		if dec.index < 0 {
			dec.key = ".custom-" + randomHex(6)
			st.Resources = append(st.Resources, customEntry{Key: dec.key, Name: d.Name, Agent: customAgent, Waiting: w})
			return
		}
		e := &st.Resources[dec.index]
		kept := *e
		before = &kept
		w.Replaced = e.Waiting // kept until the server answers about it (Customs.Answers)
		e.Waiting = w
		if e.Live == nil { // a waiting add goes by its newest name
			e.Name = d.Name
		} else {
			moved = e.Live.another(account)
		}
	})
	if no != nil {
		return refuse(no)
	}
	if err != nil {
		slog.Warn("the store of custom resources could not be written", "err", err)
		return refuse(notDraftError("this Mac could not keep the draft."))
	}

	in := wire.ProposalIn{ID: id, Agent: customAgent, Kind: dec.kind, Key: dec.key, Name: d.Name, Server: told, Actions: proposalActions(d)}
	postCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	_, err = c.API.Call(postCtx, "POST", "/api/v1/client/proposals", in, nil)
	cancel()
	t := taken{id: id, kind: dec.kind, shown: d.Name, replaced: dec.replaced, moved: moved, confirmed: err == nil}
	if dec.kind == "change" {
		t.shown = dec.oldName
	}
	var he *HTTPError
	switch {
	case err == nil:
		slog.Info("a custom resource waits for the owner", "name", d.Name, "kind", dec.kind)
	case errors.As(err, &he) && he.Status >= 400 && he.Status < 500:
		// The server did not keep it: the store goes back to what it was.
		if err := c.update(func(st *customStore) {
			for i := range st.Resources {
				e := &st.Resources[i]
				if e.Key != dec.key || e.Waiting == nil || e.Waiting.ProposalID != id {
					continue
				}
				if before == nil {
					e.Waiting = nil
				} else {
					*e = *before
				}
			}
		}); err != nil {
			slog.Warn("the store of custom resources could not be written", "err", err)
		}
		said := "the hop server said: " + strings.TrimSuffix(he.Text, ".") + "."
		switch he.Status {
		case http.StatusUnauthorized:
			return refuse(notDraftError(notSignedIn))
		case http.StatusConflict: // five wait
			return refuse(notDraftError(said))
		}
		return refuse(refusedError(said))
	default:
		slog.Warn("the hop server did not confirm a custom resource; it stays waiting", "name", d.Name, "err", err)
	}
	return t, nil
}

func didNotEnd(action, why string) error {
	return notDraftError(fmt.Sprintf("the dry run of %s did not end: %s.", action, strings.TrimSuffix(why, ".")))
}

// toldURL is an address as hop's server is told it: the scheme and the host
// (with its port), and as the fragment a mark of the whole address. The rest can
// be a key, and nobody there needs it.
func toldURL(address string, salt []byte) string {
	u, err := url.Parse(address)
	if err != nil { // serverURL took it
		return ""
	}
	return u.Scheme + "://" + u.Host + "#" + saltedMark(address, salt)
}

// saltedMark lets hop's server see that a change goes to another address on the
// same host, or to the app of another account, without telling it which. The
// salt stays on this Mac, so nobody can find either by trying.
func saltedMark(what string, salt []byte) string {
	mac := hmac.New(sha256.New, salt)
	mac.Write([]byte(what))
	return hex.EncodeToString(mac.Sum(nil))[:8]
}

// lineOf is one line on why a run did not end: the CLI's first line, or that
// it ran out of time.
func lineOf(ctx context.Context, err error) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "it ran out of time"
	}
	return firstLine(strings.TrimPrefix(err.Error(), "Claude Code stopped: "))
}

// newUUID is a random UUID v4 in lower case.
func newUUID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
