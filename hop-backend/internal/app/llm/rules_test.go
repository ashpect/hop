package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"

	"github.com/conscience-ai/netlayer/internal/app/rules"
)

// The rule conversation's Claude node against a stand-in for the Claude API
// on this machine: no key, no paid call. The live test with the real model
// is rules/live_test.go, behind the build tag "live".

// standIn keeps the body of every request it gets.
type standIn struct {
	mu     sync.Mutex
	bodies [][]byte
}

func (s *standIn) requests() [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bodies
}

// newStandIn answers every request with status and body, or with handle when
// it is set, and gives the node with its client pointed at the stand-in.
func newStandIn(t *testing.T, status int, body string, retries int, handle http.HandlerFunc) (*AnthropicRuleModel, *standIn) {
	t.Helper()
	s := &standIn{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.bodies = append(s.bodies, b)
		s.mu.Unlock()
		if handle != nil {
			handle(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	// Nothing is taken from this machine's environment: no key, no base URL.
	client := anthropic.NewClient(option.WithoutEnvironmentDefaults(), option.WithAPIKey("not-a-key"),
		option.WithBaseURL(srv.URL), option.WithMaxRetries(retries))
	return &AnthropicRuleModel{client: client, model: "claude-haiku-5-5"}, s
}

// A fixed conversation: the owner's message with their time, a reply that
// used a tool, and that tool's result.
var fixed = rules.ModelRequest{
	System: "You are Hop's rule assistant.",
	Tools: []rules.ToolDef{
		{Name: "get_user_resource", Description: "All resources of the owner.", Properties: map[string]any{}},
		{Name: "valid_preset", Description: "Checks one preset.", Properties: map[string]any{
			"name": map[string]any{"type": "string", "description": "The person's name."},
		}, Required: []string{"name"}},
	},
	History: []string{
		`{"content":[{"text":"Owner's current time: 2026-11-26T10:00:00+05:30\n\nDon't let Sara see my calendar until 12:30","type":"text"}],"role":"user"}`,
		`{"content":[{"signature":"sig-1","thinking":"","type":"thinking"},{"id":"toolu_1","input":{},"name":"get_user_resource","type":"tool_use"}],"role":"assistant"}`,
		`{"content":[{"tool_use_id":"toolu_1","is_error":false,"content":[{"text":"{\"resources\":[\"calendar\"]}","type":"text"}],"type":"tool_result"}],"role":"user"}`,
	},
}

// goldenRequest is what the fixed conversation sends (12-rule-flow.md, "The
// Claude node", Settings): the model, 4096 tokens, effort low, the cache
// marker on the system prompt and the top-level one, strict tools with
// additionalProperties false, and the history unchanged. No thinking, no
// sampling setting, no tool_choice: they are left out on purpose.
const goldenRequest = `{
	"model": "claude-haiku-5-5",
	"max_tokens": 4096,
	"output_config": {"effort": "low"},
	"cache_control": {"type": "ephemeral"},
	"system": [{"type": "text", "text": "You are Hop's rule assistant.", "cache_control": {"type": "ephemeral"}}],
	"tools": [
		{"name": "get_user_resource", "description": "All resources of the owner.", "strict": true,
			"input_schema": {"type": "object", "properties": {}, "additionalProperties": false}},
		{"name": "valid_preset", "description": "Checks one preset.", "strict": true,
			"input_schema": {"type": "object", "properties": {"name": {"type": "string", "description": "The person's name."}},
				"required": ["name"], "additionalProperties": false}}
	],
	"messages": [
		{"role": "user", "content": [{"type": "text", "text": "Owner's current time: 2026-11-26T10:00:00+05:30\n\nDon't let Sara see my calendar until 12:30"}]},
		{"role": "assistant", "content": [{"type": "thinking", "thinking": "", "signature": "sig-1"},
			{"type": "tool_use", "id": "toolu_1", "name": "get_user_resource", "input": {}}]},
		{"role": "user", "content": [{"type": "tool_result", "tool_use_id": "toolu_1", "is_error": false,
			"content": [{"type": "text", "text": "{\"resources\":[\"calendar\"]}"}]}]}
	]
}`

// apiReply is a reply as Haiku 5.5 sends them: a thinking block with empty
// text and a signature, then text and a tool use.
const apiReply = `{"id":"msg_1","type":"message","role":"assistant","model":"claude-haiku-5-5",
	"content":[{"type":"thinking","thinking":"","signature":"sig-2"},{"type":"text","text":"Checking.","citations":null},
		{"type":"tool_use","id":"toolu_2","name":"check_if_connection","input":{"name":"Ravi"}}],
	"stop_reason":"tool_use","stop_sequence":null,
	"usage":{"input_tokens":4,"output_tokens":120,"cache_read_input_tokens":2400,"cache_creation_input_tokens":300}}`

func sameJSON(t *testing.T, got, want []byte) bool {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("%v in %s", err, got)
	}
	if err := json.Unmarshal(want, &w); err != nil {
		t.Fatalf("%v in %s", err, want)
	}
	return reflect.DeepEqual(g, w)
}

func TestRuleModelSendsTheSettings(t *testing.T) {
	m, s := newStandIn(t, http.StatusOK, apiReply, 0, nil)
	if _, err := m.Call(context.Background(), fixed); err != nil {
		t.Fatal(err)
	}
	if got := s.requests(); len(got) != 1 || !sameJSON(t, got[0], []byte(goldenRequest)) {
		t.Errorf("the request:\n%s\nwant\n%s", got, goldenRequest)
	}
}

// Claude's reply and every user message are stored as the SDK's JSON, sent
// back unchanged on the next call, and come out of a load the same bytes, so
// the thinking blocks stay valid across turns and restarts (12-rule-flow.md,
// "Rules that keep Claude's memory valid").
func TestRuleModelHistoryRoundTrip(t *testing.T) {
	m, s := newStandIn(t, http.StatusOK, apiReply, 0, nil)
	r, err := m.Call(context.Background(), fixed)
	if err != nil {
		t.Fatal(err)
	}
	want := rules.ModelReply{
		Message:    `{"content":[{"signature":"sig-2","thinking":"","type":"thinking"},{"text":"Checking.","type":"text"},{"id":"toolu_2","input":{"name":"Ravi"},"name":"check_if_connection","type":"tool_use"}],"role":"assistant"}`,
		StopReason: "tool_use",
		Text:       "Checking.",
		ToolCalls:  []rules.ToolCall{{ID: "toolu_2", Name: "check_if_connection", Input: `{"name":"Ravi"}`}},
		Usage:      rules.Usage{InputTokens: 4, OutputTokens: 120, CacheReadTokens: 2400, CacheWriteTokens: 300},
		Model:      "claude-haiku-5-5",
	}
	if !reflect.DeepEqual(r, want) {
		t.Fatalf("the reply:\n%+v\nwant\n%+v", r, want)
	}

	results, err := m.UserMessage([]rules.UserBlock{{ToolUseID: "toolu_2", Text: `{"matches":[]}`}, {ToolUseID: "toolu_3", Text: "unknown tool x", IsError: true}})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"content":[{"tool_use_id":"toolu_2","is_error":false,"content":[{"text":"{\"matches\":[]}","type":"text"}],"type":"tool_result"},` +
		`{"tool_use_id":"toolu_3","is_error":true,"content":[{"text":"unknown tool x","type":"text"}],"type":"tool_result"}],"role":"user"}`; results != want {
		t.Errorf("the tool results:\n%s\nwant\n%s", results, want)
	}
	owner, err := m.UserMessage([]rules.UserBlock{{Text: "Owner's current time: 2026-11-26T10:00:00+05:30\n\nravi_p"}, {Text: "Hop note (from Hop's code, not from the owner): x"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"content":[{"text":"Owner's current time: 2026-11-26T10:00:00+05:30\n\nravi_p","type":"text"},{"text":"Hop note (from Hop's code, not from the owner): x","type":"text"}],"role":"user"}`; owner != want {
		t.Errorf("the owner's message:\n%s\nwant\n%s", owner, want)
	}

	next := fixed
	next.History = append(append([]string{}, fixed.History...), r.Message, results, owner)
	if _, err := m.Call(context.Background(), next); err != nil {
		t.Fatal(err)
	}
	var sent struct{ Messages []json.RawMessage }
	if err := json.Unmarshal(s.requests()[1], &sent); err != nil {
		t.Fatal(err)
	}
	if len(sent.Messages) != len(next.History) {
		t.Fatalf("%d messages sent, want %d", len(sent.Messages), len(next.History))
	}
	for i, stored := range next.History {
		if !sameJSON(t, sent.Messages[i], []byte(stored)) {
			t.Errorf("message %d was sent as %s, stored as %s", i, sent.Messages[i], stored)
		}
		var p anthropic.MessageParam
		if err := json.Unmarshal([]byte(stored), &p); err != nil {
			t.Fatal(err)
		}
		if again, err := json.Marshal(p); err != nil || string(again) != stored {
			t.Errorf("message %d changed in a load: %s, stored %s (%v)", i, again, stored, err)
		}
	}
}

// What the flow gets back when a call goes wrong: an error for every failed
// call, which Hop answers with "Something went wrong on my side. Please try
// again.", and the stop reason as sent, which the flow judges (a refusal is
// "I can only help with access rules.").
func TestRuleModelErrors(t *testing.T) {
	apiError := `{"type":"error","error":{"type":"invalid_request_error","message":"no"}}`
	for _, tc := range []struct {
		name, body, history string
		status, code        int    // code: the API error's status, 0 for none
		err, stop           string // err: what the error says, "" for none
		requests            int
	}{
		{name: "a 400", status: 400, body: apiError, code: 400, err: "llm.AnthropicRuleModel.Call: ", requests: 1},
		{name: "a 529", status: 529, body: apiError, code: 529, err: "llm.AnthropicRuleModel.Call: ", requests: 1},
		{name: "a block this SDK does not know", status: 200, requests: 1, err: `unknown content block "brand_new_block"`,
			body: `{"id":"m","type":"message","role":"assistant","content":[{"type":"brand_new_block"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`},
		{name: "a refusal", status: 200, requests: 1, stop: "refusal",
			body: `{"id":"m","type":"message","role":"assistant","content":[],"stop_reason":"refusal","usage":{"input_tokens":1,"output_tokens":1}}`},
		{name: "a cut-off reply", status: 200, requests: 1, stop: "max_tokens",
			body: `{"id":"m","type":"message","role":"assistant","content":[{"type":"thinking","thinking":"","signature":"s"}],"stop_reason":"max_tokens","usage":{"input_tokens":1,"output_tokens":4096}}`},
		{name: "a history that is not JSON", history: `{"role":`, err: "llm.AnthropicRuleModel.Call: history message 3: ", requests: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, s := newStandIn(t, tc.status, tc.body, 0, nil)
			req := fixed
			if tc.history != "" {
				req.History = append(append([]string{}, fixed.History...), tc.history)
			}
			r, err := m.Call(context.Background(), req)
			var apiErr *anthropic.Error
			switch {
			case tc.err == "" && err != nil:
				t.Fatalf("error %v", err)
			case tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)):
				t.Fatalf("error %v, want one with %q", err, tc.err)
			case tc.code != 0 && (!errors.As(err, &apiErr) || apiErr.StatusCode != tc.code):
				t.Errorf("error %v, want the API's %d", err, tc.code)
			case r.StopReason != tc.stop:
				t.Errorf("stop reason %q, want %q", r.StopReason, tc.stop)
			}
			if n := len(s.requests()); n != tc.requests {
				t.Errorf("%d requests, want %d", n, tc.requests)
			}
			// The error goes into the trace and the log (rules/tracing.go): never the key.
			if err != nil && strings.Contains(err.Error(), "not-a-key") {
				t.Errorf("the error holds the key: %v", err)
			}
		})
	}
}

// A call that never answers ends at its deadline, and the SDK does not try
// again: the flow's 30 seconds a call are the whole wait.
func TestRuleModelStopsAtTheDeadline(t *testing.T) {
	m, s := newStandIn(t, 0, "", 2, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := m.Call(ctx, fixed)
	if !errors.Is(err, context.DeadlineExceeded) || !strings.HasPrefix(err.Error(), "llm.AnthropicRuleModel.Call: ") {
		t.Fatalf("error %v, want the deadline", err)
	}
	if n, took := len(s.requests()), time.Since(start); n != 1 || took > 2*time.Second {
		t.Errorf("%d requests in %v, want one, ended at the deadline", n, took)
	}
}
