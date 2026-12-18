//go:build phoenix

package rules

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// The traces of one conversation, read back from a real Phoenix on this
// machine (12-rule-flow.md, "Tracing"; 10-plan.md, step 6, "Done when").
// Behind the build tag phoenix, so go test ./... and CI never see it; it is
// never in CI's list of required tests. It needs Phoenix 22.0.1 run as
// impl/12-rule-flow.md (in git history) says, on this machine's port 6116 only, keeping no data:
//
//	docker run -d --pull never --name hop-phoenix-step6 -p 127.0.0.1:6116:6006 \
//	  -e PHOENIX_ENABLE_AUTH=false -e PHOENIX_TELEMETRY_ENABLED=false -e PHOENIX_DISABLE_AGENT_ASSISTANT=true \
//	  -e PHOENIX_ENABLE_MCP_SERVER=false -e PHOENIX_ALLOWED_SANDBOX_PROVIDERS=NONE \
//	  -e PHOENIX_DEFAULT_RETENTION_POLICY_DAYS=30 arizephoenix/phoenix:version-22.0.1
//	go test -tags phoenix -run TestPhoenixShowsTheConversation -count=1 -v ./internal/app/rules
//	docker rm -fv hop-phoenix-step6

const phoenix = "http://127.0.0.1:6116"

// phoenixSpan is a span as Phoenix's REST API gives it back.
type phoenixSpan struct {
	Name          string         `json:"name"`
	SpanKind      string         `json:"span_kind"`
	ParentID      *string        `json:"parent_id"`
	StatusCode    string         `json:"status_code"`
	StatusMessage string         `json:"status_message"`
	StartTime     time.Time      `json:"start_time"`
	EndTime       time.Time      `json:"end_time"`
	Attributes    map[string]any `json:"attributes"`
	Context       struct {
		SpanID string `json:"span_id"`
	} `json:"context"`
	Events []struct {
		Name       string         `json:"name"`
		Attributes map[string]any `json:"attributes"`
	} `json:"events"`
}

// attr is an attribute as text, "" when the span has none.
func (s phoenixSpan) attr(key string) string {
	v, ok := s.Attributes[key]
	if !ok {
		return ""
	}
	if str, ok := v.(string); ok {
		return str
	}
	return fmt.Sprint(v)
}

type phoenixSession struct {
	SessionID            string             `json:"session_id"`
	Traces               []phoenixTraceInfo `json:"traces"`
	TokenCountPrompt     int                `json:"token_count_prompt"`
	TokenCountCompletion int                `json:"token_count_completion"`
	TokenCountTotal      int                `json:"token_count_total"`
}

type phoenixTraceInfo struct {
	TraceID   string    `json:"trace_id"`
	StartTime time.Time `json:"start_time"`
}

func phoenixGet(path string, out any) error {
	resp, err := http.Get(phoenix + path)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s %s", path, resp.Status, body)
	}
	if s, ok := out.(*string); ok {
		*s = string(body)
		return nil
	}
	return json.Unmarshal(body, out)
}

// phoenixSessionOf waits until Phoenix holds n traces of the session:
// Phoenix writes what it takes in the background.
func phoenixSessionOf(t *testing.T, id string, n int) phoenixSession {
	t.Helper()
	var got struct{ Data phoenixSession }
	var err error
	for range 120 {
		if err = phoenixGet("/v1/sessions/"+url.PathEscape(id), &got); err == nil && len(got.Data.Traces) >= n {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if len(got.Data.Traces) != n {
		t.Fatalf("session %s: %d traces, want %d (%v)", id, len(got.Data.Traces), n, err)
	}
	slices.SortFunc(got.Data.Traces, func(a, b phoenixTraceInfo) int { return a.StartTime.Compare(b.StartTime) })
	return got.Data
}

// phoenixTrace is one trace's spans in start order, drawn as a tree and
// logged as verify.py of the Phoenix trial showed them (the build's trials, no longer in the repo).
func phoenixTrace(t *testing.T, traceID string) ([]phoenixSpan, string) {
	t.Helper()
	var got struct{ Data []phoenixSpan }
	if err := phoenixGet("/v1/projects/hop-rules/spans?"+url.Values{"trace_id": {traceID}, "limit": {"100"}}.Encode(), &got); err != nil {
		t.Fatal(err)
	}
	spans := got.Data
	slices.SortStableFunc(spans, func(a, b phoenixSpan) int {
		if c := a.StartTime.Compare(b.StartTime); c != 0 {
			return c
		}
		return a.EndTime.Compare(b.EndTime) // siblings run one after the other
	})
	lines := make([]spanLine, len(spans))
	for i, s := range spans {
		lines[i] = spanLine{name: s.Name, kind: s.SpanKind, id: s.Context.SpanID}
		if s.ParentID != nil {
			lines[i].parent = *s.ParentID
		}
	}
	var show strings.Builder
	for _, s := range spans {
		fmt.Fprintf(&show, "%s [%s] %s session=%s", s.Name, s.SpanKind, s.StatusCode, s.attr("session.id"))
		if s.SpanKind == "LLM" {
			fmt.Fprintf(&show, " model=%s tokens=%s/%s/%s cache_read=%s cache_write=%s", s.attr("llm.model_name"),
				s.attr("llm.token_count.prompt"), s.attr("llm.token_count.completion"), s.attr("llm.token_count.total"),
				s.attr("llm.token_count.prompt_details.cache_read"), s.attr("llm.token_count.prompt_details.cache_write"))
		}
		fmt.Fprintf(&show, "\n    in : %.160s\n    out: %.160s\n", s.attr("input.value"), s.attr("output.value"))
		for _, e := range s.Events {
			fmt.Fprintf(&show, "    event: %s %v\n", e.Name, e.Attributes)
		}
	}
	t.Logf("trace %s:\n%s", traceID, show.String())
	return spans, drawTree(lines)
}

func TestPhoenixShowsTheConversation(t *testing.T) {
	var version string
	if err := phoenixGet("/arize_phoenix_version", &version); err != nil || !strings.HasPrefix(version, "22.0.1") {
		t.Fatalf("Phoenix %q at %s, want 22.0.1 (%v)", version, phoenix, err)
	}
	stop := StartTracing(phoenix + "/v1/traces")
	t.Cleanup(func() { tracer = nil })
	if tracer == nil {
		t.Fatal("tracing is off")
	}
	now := time.Now()
	m, failed := newMem(t, now), newMem(t, now)
	fourTurns(m)
	if _, err := failed.try("message", "Let Sara read my notes", fail()); err == nil {
		t.Fatal("the failed call made no error")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := stop(ctx); err != nil {
		t.Fatalf("not every span left: %v", err)
	}

	// One session of four traces. Its tokens add up the four calls of
	// fourTurns: prompt (2412+0+2400) + (77+2400+0) + (102+2400+0) + (88+2400+35).
	s := phoenixSessionOf(t, m.id, 4)
	if s.SessionID != m.id || s.TokenCountPrompt != 12314 || s.TokenCountCompletion != 168 || s.TokenCountTotal != 12482 {
		t.Errorf("session %s, tokens %d/%d/%d, want %s, 12314/168/12482", s.SessionID, s.TokenCountPrompt, s.TokenCountCompletion, s.TokenCountTotal, m.id)
	}
	byName := func(spans []phoenixSpan, name string) []phoenixSpan {
		var out []phoenixSpan
		for _, s := range spans {
			if s.Name == name {
				out = append(out, s)
			}
		}
		return out
	}
	for i, tr := range s.Traces {
		spans, tree := phoenixTrace(t, tr.TraceID)
		if tree != fourTrees[i] || strings.Count(tree, "\n") != len(spans) {
			t.Errorf("trace %d, %d spans:\n%s\nwant\n%s", i+1, len(spans), tree, fourTrees[i])
		}
		for _, sp := range spans {
			if sp.attr("session.id") != m.id || sp.StatusCode != "OK" {
				t.Errorf("trace %d, %s: session.id %q, status %s, want %s and OK", i+1, sp.Name, sp.attr("session.id"), sp.StatusCode, m.id)
			}
		}
		root := byName(spans, "rule_flow")
		if len(root) != 1 || !strings.Contains(root[0].attr("input.value"), []string{`"Don't let Sara`, `"edit"`, `"make it 4 hours"`, `"accept"`}[i]) {
			t.Errorf("trace %d does not show what the owner sent: %+v", i+1, root)
			continue
		}
		if i < 3 && !strings.Contains(root[0].attr("output.value"), `"paused"`) {
			t.Errorf("trace %d: the root's output %q, want a pause", i+1, root[0].attr("output.value"))
		}
		if i != 0 {
			continue
		}
		calls, tool := byName(spans, "claude"), byName(spans, "check_if_connection")
		if len(calls) != 2 || len(tool) != 1 {
			t.Fatalf("%d model spans and %d tool spans", len(calls), len(tool))
		}
		for _, c := range []struct {
			span phoenixSpan
			want map[string]string
		}{
			{calls[0], map[string]string{"llm.model_name": "claude-haiku-5-5", "llm.provider": "anthropic",
				"llm.token_count.prompt": "4812", "llm.token_count.completion": "38", "llm.token_count.total": "4850",
				"llm.token_count.prompt_details.cache_write":                         "2400",
				"llm.output_messages.0.message.tool_calls.0.tool_call.function.name": "check_if_connection"}},
			{calls[1], map[string]string{"llm.token_count.prompt": "2477", "llm.token_count.prompt_details.cache_read": "2400"}},
			{tool[0], map[string]string{"tool.name": "check_if_connection", "input.value": `{"name":"Sara"}`}},
		} {
			for key, want := range c.want {
				if v := c.span.attr(key); v != want {
					t.Errorf("%s %s = %q, want %q", c.span.Name, key, v, want)
				}
			}
		}
		if !strings.Contains(tool[0].attr("output.value"), "sara_k") {
			t.Errorf("the tool run's output %q", tool[0].attr("output.value"))
		}
		if w := byName(spans, "wait_decision"); len(w) != 1 || !strings.Contains(w[0].attr("output.value"), `"paused"`) {
			t.Errorf("the pause: %+v", w)
		}
	}

	// The failed call: one trace, every span ERROR, the error as an exception
	// event and as the status message.
	fs := phoenixSessionOf(t, failed.id, 1)
	spans, tree := phoenixTrace(t, fs.Traces[0].TraceID)
	if tree != "rule_flow CHAIN\n  llm CHAIN\n    claude LLM\n" {
		t.Errorf("the failed trace:\n%s", tree)
	}
	for _, sp := range spans {
		if sp.StatusCode != "ERROR" || !strings.Contains(sp.StatusMessage, "fake: the API failed") || sp.attr("session.id") != failed.id {
			t.Errorf("the failed trace, %s: %s %q", sp.Name, sp.StatusCode, sp.StatusMessage)
		}
	}
	if c := byName(spans, "claude"); len(c) != 1 || len(c[0].Events) != 1 || c[0].Events[0].Name != "exception" ||
		!strings.Contains(fmt.Sprint(c[0].Events[0].Attributes), "fake: the API failed") {
		t.Errorf("the failed call's events: %+v", c)
	}

	// Phoenix keeps the project's traces 30 days (10-plan.md, step 6).
	resp, err := http.Post(phoenix+"/graphql", "application/json", strings.NewReader(
		`{"query":"{ getProjectByName(name: \"hop-rules\") { traceRetentionPolicy { rule { ... on TraceRetentionRuleMaxDays { maxDays } } } } }"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var policy struct {
		Data struct {
			GetProjectByName struct {
				TraceRetentionPolicy struct{ Rule struct{ MaxDays float64 } }
			}
		}
	}
	if err := json.NewDecoder(resp.Body).Decode(&policy); err != nil || policy.Data.GetProjectByName.TraceRetentionPolicy.Rule.MaxDays != 30 {
		t.Errorf("the project's trace retention: %+v (%v), want 30 days", policy, err)
	}
}
