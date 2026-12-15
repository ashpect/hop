package rules

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// Tracing (12-rule-flow.md, "Tracing") with the spans kept in memory and the
// scripted fake in place of Claude. No database and no network beyond this
// machine, so these run everywhere and never skip. phoenix_test.go reads the
// same conversation back from a real Phoenix.

// connList is the owner's connections, with no database.
type connList struct {
	repository.ConnectionRepository
	list []*repository.ConnectionWithUser
}

func (c connList) List(string) ([]*repository.ConnectionWithUser, error) { return c.list, nil }

// mem is one conversation run turn by turn as Conversations.run runs it, with
// the row kept in memory instead of the database.
type mem struct {
	t     *testing.T
	c     *Conversations
	f     *fake
	id    string
	pause string          // the row's pause id
	state []byte          // the row's saved state
	card  string          // the card showing
	took  []time.Duration // each action's time
}

// newMem is a conversation of an owner whose one connection is Sara Khan, on
// a clock held at now.
func newMem(t *testing.T, now time.Time) *mem {
	f := &fake{}
	sara := &repository.ConnectionWithUser{UserID: "u-sara", Username: "sara_k", Name: "Sara Khan", Status: db.ConnectionStatusAccepted}
	c := &Conversations{conns: connList{list: []*repository.ConnectionWithUser{sara}}, resources: testLister{}, rules: ruleList{}, grants: grantList{},
		model: f, hash: promptHash,
		now: func() time.Time { return now }, callLimit: time.Second, turnLimit: 5 * time.Second}
	return &mem{t: t, c: c, f: f, id: uuid.NewString()}
}

// try is one owner action: kind message with its text, or accept or edit on
// the card showing. Like run, it keeps the new pause and state only when the
// turn worked.
func (m *mem) try(kind, text string, steps ...step) (*turn, error) {
	m.f.push(steps...)
	in := OwnerInput{Kind: kind, Text: text}
	tr := &turn{c: m.c, store: rowStore{blob: m.state}}
	if kind == "message" {
		tr.typed, tr.loc = m.c.now(), time.UTC
	} else {
		in.CardID = m.card
	}
	began := time.Now()
	pause, err := tr.invoke(context.Background(), "owner", &repository.RuleConversation{ID: m.id, PauseID: m.pause}, in)
	m.took = append(m.took, time.Since(began))
	if err == nil {
		m.pause, m.state, m.card = pause, tr.store.blob, tr.cardID
	}
	return tr, err
}

// act is an action that must work. It uses Errorf, so it may run on another
// goroutine.
func (m *mem) act(kind, text string, steps ...step) *turn {
	tr, err := m.try(kind, text, steps...)
	if err != nil {
		m.t.Errorf("%s %q: %v", kind, text, err)
	}
	return tr
}

// metered is s with the model's name and the tokens of the call, as the real
// model reports them.
func metered(s step, u Usage) step {
	return func(ctx context.Context, req ModelRequest) (ModelReply, error) {
		r, err := s(ctx, req)
		r.Model, r.Usage = "claude-haiku-5-5", u
		return r, err
	}
}

// fourTurns is one conversation of four owner actions, each its own trace: a
// message that two model calls and a tool run turn into a card, Edit, a
// message that makes a new card, and Accept, which saves it.
func fourTurns(m *mem) []*turn {
	until := func(h int) string {
		return m.c.now().Add(time.Duration(h) * time.Hour).UTC().Truncate(time.Minute).Format(time.RFC3339)
	}
	return []*turn{
		m.act("message", "Don't let Sara see my calendar until 6pm",
			metered(tools(ToolCall{Name: "check_if_connection", Input: `{"name":"Sara"}`}), Usage{2412, 38, 0, 2400}),
			metered(submit(deny("Sara", "calendar", until(3))), Usage{77, 57, 2400, 0})),
		m.act("edit", "", metered(ask("What should change?"), Usage{102, 12, 2400, 0})),
		m.act("message", "make it 4 hours", metered(submit(deny("Sara", "calendar", until(4))), Usage{88, 61, 2400, 35})),
		m.act("accept", ""),
	}
}

// fourTrees are the traces of fourTurns: each span's name and kind, with its
// children under it in start order.
var fourTrees = []string{
	`rule_flow CHAIN
  llm CHAIN
    claude LLM
    check_if_connection TOOL
    claude LLM
    submit_preset TOOL
  combiner CHAIN
  wait_decision CHAIN
`, `rule_flow CHAIN
  wait_decision CHAIN
  llm CHAIN
    claude LLM
  wait_reply CHAIN
`, `rule_flow CHAIN
  wait_reply CHAIN
  llm CHAIN
    claude LLM
    submit_preset TOOL
  combiner CHAIN
  wait_decision CHAIN
`, `rule_flow CHAIN
  wait_decision CHAIN
  save CHAIN
`}

// spansOn turns tracing on, into memory, for one test.
func spansOn(t *testing.T) *tracetest.InMemoryExporter {
	exp := tracetest.NewInMemoryExporter()
	tracer = sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp)).Tracer("test")
	t.Cleanup(func() { tracer = nil })
	return exp
}

// traces are the spans of each trace: the traces in the order they began,
// each one's spans in start order.
func traces(exp *tracetest.InMemoryExporter) [][]tracetest.SpanStub {
	spans := exp.GetSpans()
	slices.SortStableFunc(spans, func(a, b tracetest.SpanStub) int { return a.StartTime.Compare(b.StartTime) })
	var out [][]tracetest.SpanStub
	at := map[string]int{}
	for _, s := range spans {
		id := s.SpanContext.TraceID().String()
		if _, ok := at[id]; !ok {
			at[id] = len(out)
			out = append(out, nil)
		}
		out[at[id]] = append(out[at[id]], s)
	}
	return out
}

// spanLine is what a drawn tree needs of a span. parent is "" for a root.
type spanLine struct{ name, kind, id, parent string }

// drawTree draws a trace whose spans are in start order: each span's name
// and kind, its children indented under it.
func drawTree(spans []spanLine) string {
	var b strings.Builder
	var walk func(parent string, depth int)
	walk = func(parent string, depth int) {
		for _, s := range spans {
			if s.parent == parent {
				fmt.Fprintf(&b, "%s%s %s\n", strings.Repeat("  ", depth), s.name, s.kind)
				walk(s.id, depth+1)
			}
		}
	}
	walk("", 0)
	return b.String()
}

func tree(spans []tracetest.SpanStub) string {
	lines := make([]spanLine, len(spans))
	for i, s := range spans {
		lines[i] = spanLine{name: s.Name, kind: attr(s, "openinference.span.kind"), id: s.SpanContext.SpanID().String()}
		if s.Parent.IsValid() {
			lines[i].parent = s.Parent.SpanID().String()
		}
	}
	return drawTree(lines)
}

// attr is a span attribute as text, "" when the span has none.
func attr(s tracetest.SpanStub, key string) string {
	for _, kv := range s.Attributes {
		if string(kv.Key) == key {
			return kv.Value.Emit()
		}
	}
	return ""
}

// named are the spans called name, in start order.
func named(spans []tracetest.SpanStub, name string) []tracetest.SpanStub {
	var out []tracetest.SpanStub
	for _, s := range spans {
		if s.Name == name {
			out = append(out, s)
		}
	}
	return out
}

// outcome is what a turn hands to the turn's one write, less the card's
// random id.
func outcome(tr *turn) string {
	msgs := slices.Clone(tr.msgs)
	for i, m := range msgs {
		if m.Kind == "card" {
			var c Card
			if err := json.Unmarshal([]byte(m.Body), &c); err != nil {
				panic(err)
			}
			c.ID = ""
			msgs[i].Body = mustJSON(c)
		}
	}
	return mustJSON(map[string]any{"messages": msgs, "waiting": tr.waiting, "final": tr.final, "rules": tr.rules})
}

// logBuf is the log of one test. A failed export writes to it from the
// exporter's own goroutine.
type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

// lines are the log lines that hold s.
func (l *logBuf) lines(s string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, line := range strings.Split(l.b.String(), "\n") {
		if strings.Contains(line, s) {
			out = append(out, line)
		}
	}
	return out
}

// logsTo sends slog to a buffer for one test.
func logsTo(t *testing.T) *logBuf {
	l := &logBuf{}
	slog.SetDefault(slog.New(slog.NewTextHandler(l, nil)))
	// Back to stderr: setting the old default back would leave the log
	// package writing to this buffer (slog.SetDefault).
	t.Cleanup(func() { slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil))) })
	return l
}

// One trace per owner message or click, with a span per node and, under the
// llm node, one per model call and one per tool run. Edit and Accept are
// traced too (12-rule-flow.md, "Tracing"; 10-plan.md, step 6).
func TestTracingOneTracePerOwnerMessage(t *testing.T) {
	exp := spansOn(t)
	fourTurns(newMem(t, time.Now()))
	got := traces(exp)
	if len(got) != len(fourTrees) {
		t.Fatalf("%d traces, want %d", len(got), len(fourTrees))
	}
	for i, spans := range got {
		if tr := tree(spans); tr != fourTrees[i] || strings.Count(tr, "\n") != len(spans) {
			t.Errorf("trace %d, %d spans:\n%s\nwant\n%s", i+1, len(spans), tr, fourTrees[i])
		}
	}
}

// Every span carries the conversation id as session.id, which makes the
// traces of one conversation one session in Phoenix. Two conversations at
// once keep their own ids and their own spans.
func TestTracingSharesTheSessionID(t *testing.T) {
	exp := spansOn(t)
	now := time.Now()
	a, b := newMem(t, now), newMem(t, now)
	var wg sync.WaitGroup
	for _, m := range []*mem{a, b} {
		wg.Add(1)
		go func() { defer wg.Done(); fourTurns(m) }()
	}
	wg.Wait()
	trees := map[string][]string{}
	for i, spans := range traces(exp) {
		id := attr(spans[0], "session.id") // the root, which began first
		for _, s := range spans {
			if got := attr(s, "session.id"); got != id {
				t.Errorf("trace %d, span %s: session.id %q, its root's is %q", i+1, s.Name, got, id)
			}
		}
		trees[id] = append(trees[id], tree(spans))
	}
	if len(trees) != 2 || !slices.Equal(trees[a.id], fourTrees) || !slices.Equal(trees[b.id], fourTrees) {
		t.Errorf("the traces by session.id: %q\nwant the four traces under each of %s and %s", trees, a.id, b.id)
	}
}

// A pause is not a failure: the wait node's span and the graph's are closed
// as OK, with what the owner is waited for, and the node that resumes gets a
// new span in the next trace (12-rule-flow.md, "Tracing").
func TestTracingAPauseIsNotAnError(t *testing.T) {
	exp := spansOn(t)
	fourTurns(newMem(t, time.Now()))
	got := traces(exp)
	if len(got) != 4 {
		t.Fatalf("%d traces, want 4", len(got))
	}
	for i, spans := range got {
		if tr := tree(spans); tr != fourTrees[i] {
			t.Fatalf("trace %d:\n%s\nwant\n%s", i+1, tr, fourTrees[i])
		}
	}
	for i, wait := range []string{"wait_decision", "wait_reply", "wait_decision"} {
		waits := named(got[i], wait)
		for _, s := range []tracetest.SpanStub{waits[len(waits)-1], named(got[i], "rule_flow")[0]} {
			if s.Status.Code != codes.Ok || len(s.Events) != 0 || attr(s, "output.value") != `{"paused":"`+wait+`"}` {
				t.Errorf("trace %d, %s: %v %v %q, want OK and paused at %s", i+1, s.Name, s.Status, s.Events, attr(s, "output.value"), wait)
			}
		}
	}
	if s := named(got[1], "wait_decision"); len(s) != 1 || !strings.HasPrefix(attr(s[0], "output.value"), `{"Outcome":"edit"`) {
		t.Errorf("Edit's resumed wait_decision: %+v", s)
	}
	for i, spans := range got {
		for _, s := range spans {
			if s.Status.Code != codes.Ok {
				t.Errorf("trace %d, %s: %v, want OK", i+1, s.Name, s.Status)
			}
		}
	}
}

// A failed model call fails its span, the llm node's and the graph's, with
// the error as an exception event and as the status. A call that worked
// stays OK when the node fails after it, as on a refusal. The log says which
// step failed.
func TestTracingAFailedCallIsAnError(t *testing.T) {
	exp := spansOn(t)
	logs := logsTo(t)
	now := time.Now()
	if _, err := newMem(t, now).try("message", "Let Sara read my notes", fail()); err == nil {
		t.Fatal("the failed call made no error")
	}
	if _, err := newMem(t, now).try("message", "Let Sara read my notes", stop("refusal")); !errors.Is(err, errRefusal) {
		t.Fatalf("the refusal: %v", err)
	}
	got := traces(exp)
	if len(got) != 2 {
		t.Fatalf("%d traces, want 2", len(got))
	}
	for i, spans := range got {
		if tr := tree(spans); tr != "rule_flow CHAIN\n  llm CHAIN\n    claude LLM\n" {
			t.Fatalf("trace %d:\n%s", i+1, tr)
		}
	}
	for _, s := range got[0] {
		if s.Status.Code != codes.Error || !strings.Contains(s.Status.Description, "fake: the API failed") {
			t.Errorf("the failed call, %s: %v", s.Name, s.Status)
		}
	}
	var events []string
	for _, e := range named(got[0], "claude")[0].Events {
		for _, kv := range e.Attributes {
			events = append(events, e.Name+" "+string(kv.Key)+"="+kv.Value.Emit())
		}
	}
	if !slices.Contains(events, "exception exception.message=fake: the API failed") {
		t.Errorf("the failed call's events: %q", events)
	}
	for _, s := range got[1] {
		code, text := codes.Error, errRefusal.Error()
		if s.Name == "claude" {
			code = codes.Ok
		}
		if s.Status.Code != code || (code == codes.Error) != strings.Contains(s.Status.Description, text) {
			t.Errorf("the refusal, %s: %v", s.Name, s.Status)
		}
	}
	if l := logs.lines("step=claude status=error"); len(l) != 1 || !strings.Contains(l[0], `err="fake: the API failed"`) {
		t.Errorf("the log of the failed call: %q", l)
	}
}

// On a resume the owner's input is passed to Invoke, so each trace shows what
// the owner sent or clicked (12-rule-flow.md, "Tracing").
func TestTracingShowsWhatTheOwnerSent(t *testing.T) {
	exp := spansOn(t)
	fourTurns(newMem(t, time.Now()))
	got := traces(exp)
	if len(got) != 4 {
		t.Fatalf("%d traces, want 4", len(got))
	}
	for i, sent := range []string{`{"Outcome":"message","Text":"Don't let Sara see my calendar until 6pm"`, `{"Outcome":"edit","Text":""`,
		`{"Outcome":"message","Text":"make it 4 hours"`, `{"Outcome":"accept","Text":""`} {
		if in := attr(named(got[i], "rule_flow")[0], "input.value"); !strings.HasPrefix(in, sent) {
			t.Errorf("trace %d shows %s, want %s...", i+1, in, sent)
		}
	}
}

// The span fields are OpenInference's, by which Phoenix tells a model call
// from a tool run and reads the model, the tokens and the tool calls
// (12-rule-flow.md, "Tracing"). A model span holds the history it was sent,
// without the system prompt and the tools, which are the same every call.
func TestTracingUsesOpenInferenceFields(t *testing.T) {
	exp := spansOn(t)
	m := newMem(t, time.Now())
	fourTurns(m)
	got := traces(exp)
	if len(got) != 4 {
		t.Fatalf("%d traces, want 4", len(got))
	}
	calls, tool := named(got[0], "claude"), named(got[0], "check_if_connection")
	if len(calls) != 2 || len(tool) != 1 {
		t.Fatalf("%d model spans and %d tool spans", len(calls), len(tool))
	}
	reqs := m.f.requests()
	reply := reqs[1].History[1] // the first call's reply, as the next call was sent it
	callID := attr(calls[0], "llm.output_messages.0.message.tool_calls.0.tool_call.id")
	if callID == "" || !strings.Contains(reply, `"id":"`+callID+`"`) {
		t.Errorf("tool call id %q, not the reply's: %s", callID, reply)
	}
	for _, tc := range []struct {
		span tracetest.SpanStub
		want map[string]string
	}{
		{calls[0], map[string]string{
			"openinference.span.kind": "LLM", "session.id": m.id, "llm.provider": "anthropic", "llm.system": "anthropic",
			"llm.model_name":         "claude-haiku-5-5",
			"llm.token_count.prompt": "4812", "llm.token_count.completion": "38", "llm.token_count.total": "4850",
			"llm.token_count.prompt_details.cache_read": "0", "llm.token_count.prompt_details.cache_write": "2400",
			"llm.output_messages.0.message.role": "assistant", "llm.output_messages.0.message.content": "",
			"llm.output_messages.0.message.tool_calls.0.tool_call.function.name":      "check_if_connection",
			"llm.output_messages.0.message.tool_calls.0.tool_call.function.arguments": `{"name":"Sara"}`,
			"input.value": "[" + strings.Join(reqs[0].History, ",") + "]", "input.mime_type": "application/json",
			"output.value": reply, "output.mime_type": "application/json",
		}},
		{calls[1], map[string]string{ // the second call read the system prompt and the tools from the cache
			"llm.token_count.prompt": "2477", "llm.token_count.completion": "57", "llm.token_count.total": "2534",
			"llm.token_count.prompt_details.cache_read": "2400", "llm.token_count.prompt_details.cache_write": "0",
			"llm.output_messages.0.message.tool_calls.0.tool_call.function.name": "submit_preset",
		}},
		{tool[0], map[string]string{
			"openinference.span.kind": "TOOL", "session.id": m.id, "tool.name": "check_if_connection",
			"input.value": `{"name":"Sara"}`, "input.mime_type": "application/json",
			"output.value": `{"matches":[{"username":"sara_k","name":"Sara Khan"}]}`, "output.mime_type": "application/json",
		}},
		{named(got[0], "submit_preset")[0], map[string]string{"output.value": "handed over", "output.mime_type": "text/plain"}},
	} {
		for key, want := range tc.want {
			if v := attr(tc.span, key); v != want {
				t.Errorf("%s %s = %q, want %q", tc.span.Name, key, v, want)
			}
		}
	}
	if in := attr(calls[0], "input.value"); !strings.Contains(in, "Don't let Sara see my calendar until 6pm") {
		t.Errorf("the first call's input lacks the owner's words: %s", in)
	}
	for i, spans := range got {
		for _, s := range spans {
			if s.Name != "claude" && !slices.Contains([]string{"check_if_connection", "submit_preset"}, s.Name) &&
				attr(s, "openinference.span.kind") != "CHAIN" {
				t.Errorf("trace %d, %s is not a CHAIN", i+1, s.Name)
			}
			for _, kv := range s.Attributes {
				if v := kv.Value.Emit(); strings.Contains(v, "You are Hop's rule assistant") || strings.Contains(v, toolDefs[2].Description) {
					t.Errorf("trace %d, %s %s holds the system prompt or the tools", i+1, s.Name, kv.Key)
				}
			}
		}
	}
}

// A model span lasts as long as the call, and so does its log line: a call
// that takes 30 ms shows at least 30 ms (12-rule-flow.md, "Tracing": a span
// per model call with its time). Only a lower bound, so a slow machine never
// fails it.
func TestTracingTimesTheModelCall(t *testing.T) {
	exp := spansOn(t)
	logs := logsTo(t)
	const took = 30 * time.Millisecond
	slow := func(ctx context.Context, req ModelRequest) (ModelReply, error) {
		time.Sleep(took)
		return ask("Until when?")(ctx, req)
	}
	m := newMem(t, time.Now())
	m.act("message", "Let Sara read my notes", slow)
	calls := named(exp.GetSpans(), "claude")
	if len(calls) != 1 {
		t.Fatalf("%d model spans, want 1", len(calls))
	}
	if d := calls[0].EndTime.Sub(calls[0].StartTime); d < took {
		t.Errorf("the model span lasted %v, the call %v", d, took)
	}
	l := logs.lines("conversation_id=" + m.id + " step=claude ")
	var ms int64
	if len(l) == 1 {
		_, after, _ := strings.Cut(l[0], " ms=")
		fmt.Sscan(after, &ms)
	}
	if ms < took.Milliseconds() {
		t.Errorf("the model call's log lines %q, want one with ms=%d or more", l, took.Milliseconds())
	}
}

// The flow works the same with tracing off: every turn gives the same
// messages, card, pause, end and rules, with the same model calls
// (10-plan.md, step 6, "Done when").
func TestTracingOffGivesTheSameFlow(t *testing.T) {
	now := time.Now()
	off := newMem(t, now)
	offTurns := fourTurns(off)
	exp := spansOn(t)
	on := newMem(t, now)
	onTurns := fourTurns(on)
	for i := range offTurns {
		if a, b := outcome(offTurns[i]), outcome(onTurns[i]); a != b {
			t.Errorf("turn %d with tracing on:\n%s\nwith tracing off:\n%s", i+1, b, a)
		}
	}
	if offTurns[3].final != "saved" || len(offTurns[3].rules) != 1 {
		t.Errorf("the conversation did not save its rule: %s", outcome(offTurns[3]))
	}
	if off.f.calls() != 4 || on.f.calls() != 4 || len(traces(exp)) != 4 {
		t.Errorf("model calls %d off and %d on, %d traces: want 4, 4 and 4", off.f.calls(), on.f.calls(), len(traces(exp)))
	}
}

// The setting is checked by the file itself: empty is off with no word, an
// address that is not a full http or https one ending in /v1/traces is off
// with one log line, and a good one is on with one. The exporter would send
// a bad one quietly to localhost:4318 (12-rule-flow.md, "Tracing").
func TestTracingChecksTheEndpoint(t *testing.T) {
	for _, tc := range []struct {
		endpoint string
		on       bool
	}{
		{"", false},
		{"localhost:6006/v1/traces", false},
		{"127.0.0.1:6006/v1/traces", false},
		{"http://127.0.0.1:6006", false},
		{"http://127.0.0.1:6006/", false},
		{"http://127.0.0.1:6006/v1/trace", false},
		{"http://127.0.0.1:6006/v1/traces/", false},
		{"ftp://127.0.0.1:6006/v1/traces", false},
		{"http:///v1/traces", false},
		{"http://:6006/v1/traces", false},
		{"http://%zz/v1/traces", false},
		{"http://127.0.0.1:6006/v1/traces", true},
		{"https://phoenix.example.test/v1/traces", true},
		{"http://127.0.0.1:6006/phoenix/v1/traces", true}, // a Phoenix behind a root path
	} {
		t.Run(tc.endpoint, func(t *testing.T) {
			logs := logsTo(t)
			stop := StartTracing(tc.endpoint)
			on := tracer != nil
			tracer = nil
			if err := stop(context.Background()); err != nil {
				t.Error(err)
			}
			lines := logs.lines(`msg="tracing o`) // "tracing on" or "tracing off": a batcher an earlier test left may still log a failed export
			switch {
			case on != tc.on:
				t.Errorf("tracing on: %v, want %v", on, tc.on)
			case tc.endpoint == "" && len(lines) != 0:
				t.Errorf("an empty setting logged %q", lines)
			case tc.endpoint == "":
			case len(lines) != 1:
				t.Errorf("%d log lines, want one: %q", len(lines), lines)
			case tc.on && !strings.Contains(lines[0], `msg="tracing on" endpoint=`+tc.endpoint):
				t.Errorf("the line %q", lines[0])
			case !tc.on && !strings.Contains(lines[0], `msg="tracing off: OTEL_EXPORTER_OTLP_TRACES_ENDPOINT must be a full http or https address ending in /v1/traces`):
				t.Errorf("the line %q", lines[0])
			}
		})
	}
}

// Tracing never slows or breaks a turn: with the collector down, or taking
// the spans and never answering, every turn gives what it gives with tracing
// off, in about the same time, and the flush at shutdown keeps to its second
// (12-rule-flow.md, "Tracing").
func TestTracingNeverSlowsATurn(t *testing.T) {
	t.Setenv("OTEL_BSP_SCHEDULE_DELAY", "1") // the batcher sends every millisecond, so its exports run while the turns do
	logs := logsTo(t)                        // the failed exports are logged
	now := time.Now()
	off := newMem(t, now)
	want := fourTurns(off)
	t.Logf("tracing off: the four turns took %v", off.took)

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	down := "http://" + l.Addr().String()
	l.Close()
	got, release := make(chan struct{}, 1), make(chan struct{})
	hanging := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case got <- struct{}{}:
		default:
		}
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(hanging.Close)
	t.Cleanup(func() { close(release) }) // first: Close waits for the handler

	for _, tc := range []struct {
		name, addr string
		hangs      bool
	}{{"down", down, false}, {"hanging", hanging.URL, true}} {
		t.Run(tc.name, func(t *testing.T) {
			stop := StartTracing(tc.addr + "/v1/traces")
			defer func() { tracer = nil }()
			if tracer == nil {
				t.Fatal("tracing is off")
			}
			if tc.hangs { // a first conversation's spans, which the collector takes and holds
				fourTurns(newMem(t, now))
				select {
				case <-got:
				case <-time.After(5 * time.Second):
					t.Fatal("the collector got no spans")
				}
			}
			m := newMem(t, now)
			for i, tr := range fourTurns(m) {
				if a, b := outcome(tr), outcome(want[i]); a != b {
					t.Errorf("turn %d:\n%s\nwith tracing off:\n%s", i+1, a, b)
				}
				if m.took[i] > off.took[i]+500*time.Millisecond {
					t.Errorf("turn %d took %v, %v with tracing off", i+1, m.took[i], off.took[i])
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			began := time.Now()
			err := stop(ctx)
			took := time.Since(began)
			t.Logf("collector %s: the four turns took %v, the flush %v (%v)", tc.name, m.took, took, err)
			if took > 1500*time.Millisecond {
				t.Errorf("the flush took %v with a one-second deadline", took)
			}
			if !tc.hangs && len(logs.lines(`msg="tracing: export failed"`)) == 0 {
				t.Error("no export was tried")
			}
		})
	}
}

// Each step is also one line in the log, tracing on or off: the conversation,
// the step, how it ended and how long it took, and for a model call the
// model and its tokens. Never what the owner typed, and never a name
// (12-rule-flow.md, "Tracing").
func TestTracingLogsEachStep(t *testing.T) {
	logs := logsTo(t)
	m := newMem(t, time.Now())
	fourTurns(m)
	want := []string{ // in the order the steps ended
		"claude ok", "check_if_connection ok", "claude ok", "submit_preset ok", "llm ok", "combiner ok", "wait_decision paused", "rule_flow paused",
		"wait_decision ok", "claude ok", "llm ok", "wait_reply paused", "rule_flow paused",
		"wait_reply ok", "claude ok", "submit_preset ok", "llm ok", "combiner ok", "wait_decision paused", "rule_flow paused",
		"wait_decision ok", "save ok", "rule_flow ok",
	}
	line := regexp.MustCompile(`msg="rule flow step" conversation_id=` + m.id + ` step=(\S+) status=(\S+) ms=\d+( |$)`)
	var got []string
	lines := logs.lines(`msg="rule flow step"`)
	for _, l := range lines {
		if s := line.FindStringSubmatch(l); s != nil {
			got = append(got, s[1]+" "+s[2])
		}
	}
	if !slices.Equal(got, want) || len(lines) != len(want) {
		t.Fatalf("the steps logged: %q\nwant %q\nlines %q", got, want, lines)
	}
	if !strings.HasSuffix(lines[0], " model=claude-haiku-5-5 input_tokens=2412 output_tokens=38 cache_read_tokens=0 cache_write_tokens=2400") {
		t.Errorf("the first model call's line: %q", lines[0])
	}
	for _, words := range []string{"Don't let Sara", "make it 4 hours", "sara_k", "Sara"} {
		if l := logs.lines(words); len(l) != 0 {
			t.Errorf("the log holds %q: %q", words, l)
		}
	}
}

// No key and no password reach a span or the log: a key in the environment
// and a password in the setting's address stay out of every span attribute,
// event and status, and out of every log line, a failed turn's included.
func TestTracingKeepsSecretsOut(t *testing.T) {
	const key, password = "sk-ant-api03-not-a-real-key-7f3e", "not-a-real-password-91c2"
	t.Setenv("ANTHROPIC_API_KEY", key)
	logs := logsTo(t)
	stop := StartTracing("http://hop:" + password + "@127.0.0.1:1/v1/traces")
	on := tracer != nil
	tracer = nil
	if err := stop(context.Background()); err != nil || !on {
		t.Fatalf("tracing did not start: %v", err)
	}
	if l := logs.lines(`msg="tracing on"`); len(l) != 1 || !strings.Contains(l[0], "endpoint=http://hop:xxxxx@127.0.0.1:1/v1/traces") {
		t.Errorf("the line %q", l)
	}
	exp := spansOn(t)
	now := time.Now()
	fourTurns(newMem(t, now))
	if _, err := newMem(t, now).try("message", "Let Sara read my notes", fail()); err == nil {
		t.Fatal("the failed call made no error")
	}
	var seen []string
	for _, s := range exp.GetSpans() {
		seen = append(seen, s.Status.Description)
		for _, kv := range s.Attributes {
			seen = append(seen, string(kv.Key)+"="+kv.Value.Emit())
		}
		for _, e := range s.Events {
			for _, kv := range e.Attributes {
				seen = append(seen, string(kv.Key)+"="+kv.Value.Emit())
			}
		}
	}
	if len(seen) < 100 {
		t.Fatalf("only %d values to look at", len(seen))
	}
	seen = append(seen, logs.lines("")...)
	for _, v := range seen {
		if strings.Contains(v, key) || strings.Contains(v, password) {
			t.Errorf("a secret in %q", v)
		}
	}
}
