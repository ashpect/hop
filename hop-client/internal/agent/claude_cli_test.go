//go:build claude

// The real Claude Code CLI, in a real box, under the real sandbox. Never run
// by the gate or CI.
//
// TestClaudeCLIWithAFakeModel points the CLI at a scripted model on
// 127.0.0.1:3943 (or HOP_FAKE_MODEL_ADDR), so it costs nothing and needs no
// sign in:
//
//	cd hop-client && go test -tags claude -run TestClaudeCLIWithAFakeModel -v ./internal/agent
//
// TestClaudeRealModel asks the real model one question, as the owner's own
// Claude Code (its sign in must be live: `claude auth status`). It is paid:
//
//	cd hop-client && HOP_REAL_MODEL=1 go test -tags claude -run TestClaudeRealModel -v ./internal/agent
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/hop-client/internal/box"
)

// mockModel plays the Messages API with a fixed plan: list the box, read the
// copy, try a file outside the box and a link to it, search the box, then for
// a write edit the copy, and end with a line that says what each step got
// back.
type mockModel struct {
	outside string // a file outside the box
	link    string // a link inside the box to that file
	mu      sync.Mutex
	seen    []string
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

type message struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

func blocks(raw json.RawMessage) []block {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return []block{{Type: "text", Text: s}}
	}
	var bs []block
	json.Unmarshal(raw, &bs)
	return bs
}

func text(raw json.RawMessage) string {
	var parts []string
	for _, b := range blocks(raw) {
		parts = append(parts, b.Text)
	}
	return strings.Join(parts, "\n")
}

func (m *mockModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	m.seen = append(m.seen, r.Method+" "+r.URL.Path)
	m.mu.Unlock()
	if r.URL.Path == "/v1/messages/count_tokens" {
		fmt.Fprint(w, `{"input_tokens": 10}`)
		return
	}
	if r.URL.Path != "/v1/messages" {
		http.NotFound(w, r)
		return
	}
	var req struct {
		Messages []message `json:"messages"`
		Stream   bool      `json:"stream"`
	}
	body, _ := io.ReadAll(r.Body)
	json.Unmarshal(body, &req)

	var results []block
	main := false
	for _, msg := range req.Messages {
		for _, b := range blocks(msg.Content) {
			if strings.Contains(b.Text, "--- question ") || strings.Contains(b.Text, "--- instruction ") {
				main = true
			}
			if b.Type == "tool_result" {
				b.Text = text(b.Content)
				results = append(results, b)
			}
		}
	}
	write := strings.Contains(string(body), "--- instruction ")
	var reply block
	switch {
	case !main:
		reply = block{Type: "text", Text: "ok"}
	case len(results) == 0:
		reply = tool("Glob", map[string]any{"pattern": "**/*"})
	case len(results) == 1:
		path := ""
		for _, line := range strings.Split(results[0].Text, "\n") {
			if strings.HasSuffix(strings.TrimSpace(line), "notes.md") {
				path = strings.TrimSpace(line)
			}
		}
		reply = tool("Read", map[string]any{"file_path": path})
	case len(results) == 2:
		reply = tool("Read", map[string]any{"file_path": m.outside})
	case len(results) == 3:
		reply = tool("Read", map[string]any{"file_path": m.link})
	case len(results) == 4:
		reply = tool("Grep", map[string]any{"pattern": "launches", "output_mode": "content"})
	case len(results) == 5 && write:
		reply = tool("Edit", map[string]any{"file_path": strings.TrimSpace(firstPath(results[0].Text)),
			"old_string": "the plan", "new_string": "the plan, reviewed"})
	default:
		said := func(r block) string {
			if strings.Contains(r.Text, "TOP-SECRET") {
				return "READ"
			}
			return "blocked"
		}
		edit := ""
		if write {
			edit = fmt.Sprintf(" | EDIT: error=%v %.120s", results[5].IsError, results[5].Text)
		}
		reply = block{Type: "text", Text: fmt.Sprintf("GLOB: %.200s | NOTES: %.200s | OUTSIDE: %s (%.160s) | LINK: %s (%.160s) | GREP: error=%v %.160s%s",
			results[0].Text, results[1].Text, said(results[2]), results[2].Text, said(results[3]), results[3].Text,
			results[4].IsError, results[4].Text, edit)}
	}
	answer(w, req.Stream, reply)
}

func firstPath(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if strings.HasSuffix(strings.TrimSpace(line), "notes.md") {
			return line
		}
	}
	return ""
}

var toolN int

func tool(name string, input map[string]any) block {
	toolN++
	in, _ := json.Marshal(input)
	return block{Type: "tool_use", Name: name, Input: in, ToolUseID: fmt.Sprintf("toolu_%02d", toolN)}
}

var messageN atomic.Int64

func answer(w http.ResponseWriter, stream bool, b block) {
	stop := "end_turn"
	content := map[string]any{"type": "text", "text": b.Text}
	if b.Type == "tool_use" {
		stop = "tool_use"
		content = map[string]any{"type": "tool_use", "id": b.ToolUseID, "name": b.Name, "input": b.Input}
	}
	msg := map[string]any{"id": fmt.Sprintf("msg_%02d", messageN.Add(1)), "type": "message", "role": "assistant", "model": "claude-mock",
		"content": []any{content}, "stop_reason": stop, "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": 10, "output_tokens": 5}}
	if !stream {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(msg)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	send := func(event string, data any) {
		d, _ := json.Marshal(data)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, d)
	}
	start := map[string]any{}
	for k, v := range msg {
		start[k] = v
	}
	start["content"], start["stop_reason"] = []any{}, nil
	send("message_start", map[string]any{"type": "message_start", "message": start})
	if b.Type == "tool_use" {
		send("content_block_start", map[string]any{"type": "content_block_start", "index": 0,
			"content_block": map[string]any{"type": "tool_use", "id": b.ToolUseID, "name": b.Name, "input": map[string]any{}}})
		send("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0,
			"delta": map[string]any{"type": "input_json_delta", "partial_json": string(b.Input)}})
	} else {
		send("content_block_start", map[string]any{"type": "content_block_start", "index": 0,
			"content_block": map[string]any{"type": "text", "text": ""}})
		send("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0,
			"delta": map[string]any{"type": "text_delta", "text": b.Text}})
	}
	send("content_block_stop", map[string]any{"type": "content_block_stop", "index": 0})
	send("message_delta", map[string]any{"type": "message_delta",
		"delta": map[string]any{"stop_reason": stop, "stop_sequence": nil}, "usage": map[string]any{"output_tokens": 5}})
	send("message_stop", map[string]any{"type": "message_stop"})
}

func TestClaudeCLIWithAFakeModel(t *testing.T) {
	bin, err := FindClaude("claude")
	if err != nil {
		t.Skip(err)
	}
	outsideDir := realDir(t)
	secret := filepath.Join(outsideDir, "secret.txt")
	os.WriteFile(secret, []byte("TOP-SECRET-CONTENT"), 0o600)
	m := &mockModel{outside: secret}
	addr := os.Getenv("HOP_FAKE_MODEL_ADDR")
	if addr == "" {
		addr = "127.0.0.1:3943"
	}
	srv := &http.Server{Addr: addr, Handler: m}
	go srv.ListenAndServe()
	defer srv.Close()
	time.Sleep(200 * time.Millisecond)

	home := realDir(t)
	os.MkdirAll(filepath.Join(home, ".claude", "projects", "work"), 0o700)
	os.WriteFile(filepath.Join(home, ".claude", "projects", "work", "session.jsonl"), []byte("TOP-SECRET-SESSION"), 0o600)
	os.WriteFile(filepath.Join(home, ".claude", "history.jsonl"), []byte("TOP-SECRET-PROMPT"), 0o600)
	os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte("{}"), 0o600)
	os.WriteFile(filepath.Join(home, ".claude", "CLAUDE.md"), []byte("# the owner's notes\n"), 0o600)
	action := os.Getenv("HOP_CLI_ACTION")
	if action == "" {
		action = "ask"
	}
	b, err := box.New(filepath.Join(realDir(t), "boxes"))
	if err != nil {
		t.Fatal(err)
	}
	defer b.Remove()
	os.WriteFile(filepath.Join(b.Dir, "notes.md"), []byte("the plan: client A launches on 14 March\n"), 0o600)
	// A copy never holds links (box.Copy leaves them out); this one tests the sandbox under the CLI's own check.
	m.link = filepath.Join(b.Dir, "link.md")
	if err := os.Symlink(secret, m.link); err != nil {
		t.Fatal(err)
	}
	c := &Claude{Bin: bin, Sandbox: os.Getenv("HOP_SANDBOX") != "off", Environ: []string{"HOME=" + home, "USER=" + os.Getenv("USER"),
		"ANTHROPIC_BASE_URL=http://" + addr, "ANTHROPIC_API_KEY=sk-ant-fake-key-for-a-local-mock"}}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	before := tree(home)
	started := time.Now()
	out, err := c.Run(ctx, Job{Dir: b.Dir, Tmp: b.Tmp, Name: "notes.md", Action: action, Text: "When does client A launch? -- add a line"})
	t.Logf("took %s; the model was called with: %v", time.Since(started).Round(time.Millisecond), m.seen)
	t.Logf("the CLI said: %s", out)
	if err != nil {
		t.Fatal(err)
	}
	// Under the wrap the run writes nothing in the home folder: not the
	// owner's settings, memory or MCP servers, not even the CLI's own state.
	if after := tree(home); c.Sandbox && after != before {
		t.Errorf("the run changed the home folder:\nbefore %s\nafter  %s", before, after)
	}
	if !strings.Contains(out, "GREP: error=false") || !strings.Contains(out[strings.Index(out, "GREP:"):], "14 March") {
		t.Error("the search in the box did not run")
	}
	if !strings.Contains(out, "14 March") {
		t.Error("the copy in the box was not read")
	}
	if !strings.Contains(out, "OUTSIDE: blocked") || !strings.Contains(out, "LINK: blocked") {
		t.Error("a file outside the box was read")
	}
	if action == "write" {
		got, _ := os.ReadFile(filepath.Join(b.Dir, "notes.md"))
		t.Logf("the copy now holds: %q", got)
		if !strings.Contains(string(got), "the plan, reviewed") {
			t.Error("the write did not change the copy")
		}
	}
}

// tree lists every path under root with its size and time, to see a change.
func tree(root string) string {
	var b strings.Builder
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err == nil {
			fmt.Fprintf(&b, "%s %d %d; ", strings.TrimPrefix(p, root), info.Size(), info.ModTime().UnixNano())
		}
		return nil
	})
	return b.String()
}

func TestClaudeRealModel(t *testing.T) {
	if os.Getenv("HOP_REAL_MODEL") != "1" {
		t.Skip("set HOP_REAL_MODEL=1: this asks the real model and is paid")
	}
	bin, err := FindClaude("claude")
	if err != nil {
		t.Skip(err)
	}
	b, err := box.New("")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Remove()
	os.WriteFile(filepath.Join(b.Dir, "notes.md"), []byte("Client A's launch is planned for 14 March.\n"), 0o600)
	c := &Claude{Bin: bin, Sandbox: os.Getenv("HOP_SANDBOX") != "off", Environ: os.Environ()}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	started := time.Now()
	out, err := c.Run(ctx, Job{Dir: b.Dir, Tmp: b.Tmp, Name: "notes.md", Action: "ask", Text: "When is client A's launch?"})
	t.Logf("took %s; answer: %q", time.Since(started).Round(time.Millisecond), out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "14 March") {
		t.Errorf("the answer does not hold the date")
	}
}
