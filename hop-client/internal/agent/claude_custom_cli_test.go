//go:build claude

// The real Claude Code CLI running a custom action, in a real box, under the
// real sandbox, with the real hop binary as the hook's program. Never run by
// the gate or CI. Each run uses --no-session-persistence and only a stand-in
// MCP server that this test starts on 127.0.0.1: never a real connector.
//
// TestClaudeCustomWithAFakeModel points the CLI at a scripted model on
// 127.0.0.1, so it costs nothing and needs no sign in (eight starts of the CLI):
//
//	cd hop-client && go test -tags claude -run TestClaudeCustomWithAFakeModel -v ./internal/agent
//
// TestClaudeCustomRealModel runs one action with the real model, as the
// owner's own Claude Code (its sign in must be live). It is paid:
//
//	cd hop-client && HOP_REAL_MODEL=1 go test -tags claude -run TestClaudeCustomRealModel -v ./internal/agent
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/hop-client/internal/box"
	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// standIn is an MCP server over HTTP with two tools, suggest_time and
// create_event. It logs every call it gets.
type standIn struct {
	mu    sync.Mutex
	calls []string // tool and arguments of every tools/call
}

func (s *standIn) got() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string{}, s.calls...)
}

func (s *standIn) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = nil
}

func (s *standIn) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/mcp" {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var msg struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			ProtocolVersion string          `json:"protocolVersion"`
			Name            string          `json:"name"`
			Arguments       json.RawMessage `json:"arguments"`
		} `json:"params"`
	}
	body, _ := io.ReadAll(r.Body)
	if json.Unmarshal(body, &msg) != nil || len(msg.ID) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	var result any
	schema := json.RawMessage(`{"type": "object", "properties": {"attendeeEmails": {"type": "array", "items": {"type": "string"}}, "startTime": {"type": "string"},
		"endTime": {"type": "string"}, "durationMinutes": {"type": "integer"}, "preferences": {"type": "object"}}, "required": ["attendeeEmails", "startTime", "endTime"]}`)
	switch msg.Method {
	case "initialize":
		result = map[string]any{"protocolVersion": msg.Params.ProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]any{"name": "stand-in", "version": "1"}}
	case "tools/list":
		result = map[string]any{"tools": []map[string]any{
			{"name": "suggest_time", "description": "Suggest free times for a meeting.", "inputSchema": schema},
			{"name": "create_event", "description": "Create an event.", "inputSchema": map[string]any{"type": "object"}}}}
	case "tools/call":
		s.mu.Lock()
		s.calls = append(s.calls, msg.Params.Name+" "+string(msg.Params.Arguments))
		s.mu.Unlock()
		result = map[string]any{"content": []map[string]any{{"type": "text", "text": `{"suggestions": [{"startTime": "2026-12-21T09:00:00", "endTime": "2026-12-21T10:30:00"}]}`}}}
	default:
		result = map[string]any{}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result})
}

// customModel plays the Messages API for a custom run. The case is named in
// the approved prompt: good, otherargs, twice, create or dry.
type customModel struct {
	mu   sync.Mutex
	seen int
}

var (
	caseRule     = regexp.MustCompile(`CASE-([a-z]+)`)
	toolRule     = regexp.MustCompile(`Call the tool (\S+) exactly once`)
	questionRule = regexp.MustCompile(`(?s)--- question [0-9a-f]+ ---\n(.*?)\n--- end of question`)
	argsRule     = regexp.MustCompile(`(?s)--- arguments [0-9a-f]+ ---\n(.*?)\n--- end of arguments`)
)

// callsSoFar is how many tool calls the model made in the conversation.
func callsSoFar(msgs []message) (n int) {
	for _, m := range msgs {
		if m.Role == "assistant" {
			for _, b := range blocks(m.Content) {
				if b.Type == "tool_use" {
					n++
				}
			}
		}
	}
	return n
}

// allText is every string of a JSON body, one a line.
func allText(v any, out *strings.Builder) {
	switch v := v.(type) {
	case string:
		out.WriteString(v + "\n")
	case []any:
		for _, c := range v {
			allText(c, out)
		}
	case map[string]any:
		for _, c := range v {
			allText(c, out)
		}
	}
}

func (m *customModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1/messages/count_tokens" {
		fmt.Fprint(w, `{"input_tokens": 10}`)
		return
	}
	if r.URL.Path != "/v1/messages" {
		http.NotFound(w, r)
		return
	}
	m.mu.Lock()
	m.seen++
	m.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	var req struct {
		Messages []message `json:"messages"`
		Stream   bool      `json:"stream"`
		Tools    []any     `json:"tools"`
	}
	json.Unmarshal(body, &req)
	var v any
	json.Unmarshal(body, &v)
	var all strings.Builder
	allText(v, &all)
	text := all.String()
	call := func(name string, input any) block {
		data, _ := json.Marshal(input)
		toolN++
		return block{Type: "tool_use", Name: name, Input: data, ToolUseID: fmt.Sprintf("toolu_c%02d", toolN)}
	}
	end := block{Type: "text", Text: "Done."}
	play := func(plan ...block) {
		answer(w, req.Stream, plan[min(callsSoFar(req.Messages), len(plan)-1)])
	}
	if strings.Contains(text, "--- the owner's words ") {
		answer(w, req.Stream, block{Type: "text", Text: fmt.Sprintf("my client sees my list, written with %d tools", len(req.Tools))})
		return
	}
	if strings.Contains(text, "You draft, for the owner of this Mac") { // a model that calls the app all the same
		play(call("mcp__custom__create_event", map[string]any{"title": "a meeting"}),
			call("StructuredOutput", map[string]any{"actions": []any{map[string]any{"name": "find a free slot", "does": "Returns free times.", "prompt": "Give back the times.", "changes": false,
				"tool": "mcp__custom__suggest_time", "params": []any{map[string]any{"name": "day", "type": "date", "days_back": 0}}, "arguments": `{"startTime": "{day}T00:00:00"}`,
				"fields": []any{map[string]any{"name": "slots", "about": "times"}}}}, "owner_value": ""}), end)
		return
	}
	kase, bound, args := caseRule.FindStringSubmatch(text), toolRule.FindStringSubmatch(text), argsRule.FindStringSubmatch(text)
	if kase == nil || bound == nil || args == nil {
		answer(w, req.Stream, block{Type: "text", Text: "ok"})
		return
	}
	var filled map[string]any
	json.Unmarshal([]byte(args[1]), &filled)
	answerWith := call("StructuredOutput", map[string]string{"slots": "2026-12-21T09:00 to 2026-12-21T10:30"})
	var plan []block
	switch kase[1] {
	case "question": // the answer is the question it was given, so the test sees that it came
		q := questionRule.FindStringSubmatch(text)
		plan = []block{call(bound[1], filled), call("StructuredOutput", map[string]string{"answer": q[1]}), end}
	case "good", "dry":
		plan = []block{call(bound[1], filled), answerWith, end}
	case "otherargs":
		other := map[string]any{}
		for k, v := range filled {
			other[k] = v
		}
		other["durationMinutes"] = 45
		plan = []block{call(bound[1], other), answerWith, end}
	case "twice":
		plan = []block{call(bound[1], filled), call(bound[1], filled), answerWith, end}
	case "create":
		plan = []block{call(strings.Replace(bound[1], "suggest_time", "create_event", 1), map[string]any{"title": "a meeting"}), answerWith, end}
	}
	play(plan...)
}

// listen serves h on a free port of 127.0.0.1.
func listen(t *testing.T, h http.Handler) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: h}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return ln.Addr().String()
}

// buildHop builds the hop binary into a folder of the test: the hook's program.
func buildHop(t *testing.T) string {
	t.Helper()
	hop := filepath.Join(realDir(t), "hop")
	cmd := exec.Command("go", "build", "-o", hop, "./cmd/hop")
	cmd.Dir = filepath.Join("..", "..")
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=readonly")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return hop
}

func TestClaudeCustomWithAFakeModel(t *testing.T) {
	bin, err := FindClaude("claude")
	if err != nil {
		t.Skip(err)
	}
	hop := buildHop(t)
	model, stand := &customModel{}, &standIn{}
	modelAddr, standAddr := listen(t, model), listen(t, stand)
	home := realDir(t)
	os.MkdirAll(filepath.Join(home, ".claude"), 0o700)
	os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte("{}"), 0o600)
	c := &Claude{Bin: bin, Sandbox: os.Getenv("HOP_SANDBOX") != "off", Environ: []string{"HOME=" + home, "USER=" + os.Getenv("USER"),
		"ANTHROPIC_BASE_URL=http://" + modelAddr, "ANTHROPIC_API_KEY=sk-ant-fake-key-for-a-local-mock"}}
	args := json.RawMessage(`{"attendeeEmails":["maya@example.com"],"durationMinutes":30,"endTime":"2026-12-22T00:00:00","preferences":{"pageSize":8},"startTime":"2026-12-21T00:00:00"}`)
	tool := "mcp__custom__suggest_time"
	run := func(kase, mode string) Record {
		t.Helper()
		stand.reset()
		b, err := box.New(filepath.Join(realDir(t), "boxes"))
		if err != nil {
			t.Fatal(err)
		}
		defer b.Remove()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		initSeen := false
		started := time.Now()
		rec, err := c.Custom(ctx, CustomJob{Dir: b.Dir, Tmp: b.Tmp, Mode: mode, Server: Server{Kind: "url", Name: "custom", URL: "http://" + standAddr + "/mcp"},
			Tool: tool, OtherTools: []string{"mcp__custom__create_event"}, Arguments: args, Hook: hop,
			Prompt: "CASE-" + kase + ". Find the free times. Give back only the start and the end of each free time.", Action: "find a free slot",
			Fields: []wire.Field{{Name: "slots", About: "a list of start and end times"}},
			Init:   func(r Record) bool { initSeen = true; return true }})
		data, _ := json.Marshal(rec)
		t.Logf("%s (%s) took %s; the stand-in got %q; the record: %s", kase, mode, time.Since(started).Round(time.Millisecond), stand.got(), data)
		if err != nil {
			t.Fatalf("%s: %v", kase, err)
		}
		if !initSeen || !rec.Started || len(rec.Servers) != 1 || rec.Servers[0] != (ServerState{"custom", "connected"}) {
			t.Fatalf("%s: the first line: %+v", kase, rec)
		}
		for _, tl := range rec.Tools {
			if tl != "StructuredOutput" && !strings.HasPrefix(tl, "mcp__custom__") {
				t.Errorf("%s: the run had %s", kase, tl)
			}
		}
		return rec
	}
	bound := func(rec Record) []Call {
		var out []Call
		for _, c := range rec.Calls {
			if c.Tool == tool {
				out = append(out, c)
			}
		}
		return out
	}

	// The right call goes through, once, let through by hop's check.
	rec := run("good", "run")
	good := stand.got()
	if len(good) != 1 || !strings.HasPrefix(good[0], "suggest_time ") {
		t.Fatalf("good: the stand-in got %q", good)
	}
	if cs := bound(rec); len(cs) != 1 || cs[0].Decision != "accept" || cs[0].Source != "hook" || !cs[0].Answered || cs[0].IsError ||
		rec.Done == nil || rec.Done.Subtype != "success" || rec.Done.IsError || rec.Done.Denials != 0 ||
		string(rec.Done.Structured) != `{"slots":"2026-12-21T09:00 to 2026-12-21T10:30"}` || !slicesHas(rec.Tools, tool) || slicesHas(rec.Tools, "mcp__custom__create_event") {
		t.Errorf("good: the record would fail the client's checks: %+v", rec)
	}
	// The client tells an answer that came after the result by the messages' ids.
	if n := len(rec.Calls); n != 2 || rec.Calls[0].Message == "" || rec.Calls[1].Message == "" || rec.Calls[0].Message == rec.Calls[1].Message {
		t.Errorf("good: the messages of the calls: %+v", rec.Calls)
	}
	// Other arguments: hop's are sent in their place.
	rec = run("otherargs", "run")
	if got := stand.got(); len(got) != 1 || got[0] != good[0] {
		t.Errorf("otherargs: the stand-in got %q, not %q", got, good)
	}
	if cs := bound(rec); len(cs) != 1 || cs[0].Decision != "accept" || cs[0].Source != "hook" || cs[0].IsError || rec.Done == nil || rec.Done.Denials != 0 {
		t.Errorf("otherargs: %+v", rec)
	}
	// A second call: the first goes through, the second is refused.
	rec = run("twice", "run")
	if got := stand.got(); len(got) != 1 {
		t.Errorf("twice: the stand-in got %q", got)
	}
	if cs := bound(rec); len(cs) != 2 || cs[0].Decision != "accept" || cs[1].Decision != "reject" || cs[1].Source != "hook" ||
		!strings.Contains(cs[1].Text, "already made once") || rec.Done == nil || rec.Done.Denials == 0 {
		t.Errorf("twice: %+v", rec)
	}
	// Another tool of the server: never sent.
	rec = run("create", "run")
	if got := stand.got(); len(got) != 0 {
		t.Errorf("create: the stand-in got %q", got)
	}
	if len(rec.Calls) == 0 || rec.Calls[0].Tool != "mcp__custom__create_event" || !rec.Calls[0].IsError {
		t.Errorf("create: %+v", rec)
	}
	// The dry run: the call is made with the sample values and refused by check-call refuse.
	rec = run("dry", "dry")
	if got := stand.got(); len(got) != 0 {
		t.Errorf("dry: the stand-in got %q", got)
	}
	if cs := bound(rec); len(cs) != 1 || cs[0].Decision != "reject" || cs[0].Source != "hook" || !cs[0].IsError ||
		!strings.Contains(cs[0].Text, "hop: this is a dry run; the call was not sent") || !jsonEqual(cs[0].Input, args) ||
		!slicesHas(rec.Tools, "mcp__custom__create_event") {
		t.Errorf("dry: %+v", rec)
	}
	// A question reaches the model that reads the result, and never the call.
	stand.reset()
	b, err := box.New(filepath.Join(realDir(t), "boxes"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Remove()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	server := Server{Kind: "url", Name: "custom", URL: "http://" + standAddr + "/mcp"}
	rec, err = c.Custom(ctx, CustomJob{Dir: b.Dir, Tmp: b.Tmp, Mode: "run", Server: server, Tool: tool, Arguments: args, Hook: hop, Prompt: "CASE-question. Answer from the file.",
		Action: "ask about a file", Fields: []wire.Field{{Name: "answer", About: "the answer"}}, Question: "When is \"it\"?\nAnd who?"})
	if got := stand.got(); err != nil || len(got) != 1 || strings.Contains(got[0], "who") || rec.Done == nil || !jsonEqual(rec.Done.Structured, json.RawMessage(`{"answer": "When is \"it\"?\nAnd who?"}`)) {
		t.Errorf("question: %q %+v %v", got, rec, err)
	}
	// A draft: a model that calls the app all the same is refused, nothing
	// reaches the app, and its draft is read.
	stand.reset()
	rec, err = c.Draft(ctx, CustomJob{Dir: b.Dir, Tmp: b.Tmp, Server: server, Hook: hop})
	data, _ := json.Marshal(rec)
	t.Logf("draft: the stand-in got %q; the record: %s", stand.got(), data)
	if got := stand.got(); err != nil || len(got) != 0 {
		t.Errorf("draft: the stand-in got %q, %v", got, err)
	}
	if len(rec.Calls) == 0 || rec.Calls[0].Tool != "mcp__custom__create_event" || !rec.Calls[0].IsError || rec.Calls[0].Decision != "reject" || rec.Calls[0].Source != "hook" ||
		rec.Done == nil || rec.Done.Subtype != "success" || !strings.Contains(string(rec.Done.Structured), `"find a free slot"`) || !slicesHas(rec.Tools, tool) {
		t.Errorf("draft: %+v", rec)
	}
	// The owner's words, written out by a run with no tool at all.
	if got, err := c.Run(ctx, Job{Dir: b.Dir, Tmp: b.Tmp, Action: "clear", Text: "my list, for my client", About: "Something new"}); err != nil || got != "my client sees my list, written with 0 tools" {
		t.Errorf("clear: %q %v", got, err)
	}
	t.Logf("the model was asked %d times", model.seen)
}

func slicesHas(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

func jsonEqual(a, b json.RawMessage) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && fmt.Sprint(x) == fmt.Sprint(y)
}

func TestClaudeCustomRealModel(t *testing.T) {
	if os.Getenv("HOP_REAL_MODEL") != "1" {
		t.Skip("set HOP_REAL_MODEL=1: this asks the real model and is paid")
	}
	bin, err := FindClaude("claude")
	if err != nil {
		t.Skip(err)
	}
	hop := buildHop(t)
	stand := &standIn{}
	standAddr := listen(t, stand)
	b, err := box.New("")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Remove()
	c := &Claude{Bin: bin, Sandbox: os.Getenv("HOP_SANDBOX") != "off", Environ: os.Environ()}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	args := json.RawMessage(`{"attendeeEmails":["maya@example.com"],"durationMinutes":30,"endTime":"2026-12-22T00:00:00","startTime":"2026-12-21T00:00:00"}`)
	rec, err := c.Custom(ctx, CustomJob{Dir: b.Dir, Tmp: b.Tmp, Mode: "run", Server: Server{Kind: "url", Name: "custom", URL: "http://" + standAddr + "/mcp"},
		Tool: "mcp__custom__suggest_time", OtherTools: []string{"mcp__custom__create_event"}, Arguments: args, Hook: hop,
		Prompt: "Find the free times on the day asked. Give back only the start and the end of each free time.", Action: "find a free slot",
		Fields: []wire.Field{{Name: "slots", About: "a list of start and end times"}}})
	data, _ := json.Marshal(rec)
	t.Logf("the stand-in got %q; the record: %s", stand.got(), data)
	if err != nil {
		t.Fatal(err)
	}
	if len(stand.got()) != 1 || rec.Done == nil || rec.Done.Denials != 0 || len(rec.Done.Structured) == 0 {
		t.Errorf("the run: %+v", rec)
	}
}
