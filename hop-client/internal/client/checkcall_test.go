package client

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckCall(t *testing.T) {
	dir := t.TempDir()
	binding := filepath.Join(dir, "binding.json")
	os.WriteFile(binding, []byte(`{"tool": "mcp__cal__suggest_time", "arguments": {"startTime": "2026-12-21T00:00:00", "durationMinutes": 30, "preferences": {"pageSize": 8}}}`), 0o600)
	call := func(name, input string) string {
		return `{"session_id": "s", "hook_event_name": "PreToolUse", "tool_name": "` + name + `", "tool_input": ` + input + `, "mcp_server": {"name": "cal"}}`
	}
	right := call("mcp__cal__suggest_time", `{"preferences": {"pageSize": 8}, "durationMinutes": 30.0, "startTime": "2026-12-21T00:00:00"}`)
	run := func(args []string, stdin string) (int, string, string) {
		var out, errOut bytes.Buffer
		code := CheckCall(args, strings.NewReader(stdin), &out, &errOut)
		return code, out.String(), errOut.String()
	}
	refused := func(what string, args []string, stdin, line string) {
		t.Helper()
		if code, out, errOut := run(args, stdin); code != 2 || out != "" || errOut != line+"\n" {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", what, code, out, errOut)
		}
	}
	check := []string{"check", binding}
	refused("refuse", []string{"refuse"}, right, "hop: this is a dry run; the call was not sent")
	refused("another tool", check, call("mcp__cal__create_event", `{"preferences": {"pageSize": 8}, "durationMinutes": 30, "startTime": "2026-12-21T00:00:00"}`),
		"hop: this call is not the approved one; it was not sent")
	if _, err := os.Stat(binding + ".used"); err == nil {
		t.Fatal("a refused call counted as made")
	}
	// The approved arguments are what is sent, whatever the model wrote: one of them otherwise, one more, or none.
	for _, wrote := range []string{`{"preferences": {"pageSize": 8}, "durationMinutes": 45, "startTime": "2026-12-21T00:00:00", "attendeeEmails": ["x@example.com"]}`, `{"__placeholder": {}}`} {
		if code, out, _ := run(check, call("mcp__cal__suggest_time", wrote)); code != 0 || !strings.HasSuffix(out, `"updatedInput":{"startTime":"2026-12-21T00:00:00","durationMinutes":30,"preferences":{"pageSize":8}}}}`+"\n") {
			t.Errorf("%s: exit %d, %q", wrote, code, out)
		}
		os.Remove(binding + ".used")
	}
	if code, out, errOut := run(check, right); code != 0 || errOut != "" ||
		out != `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"allow","permissionDecisionReason":"hop: the approved call","updatedInput":{"startTime":"2026-12-21T00:00:00","durationMinutes":30,"preferences":{"pageSize":8}}}}`+"\n" {
		t.Fatalf("the right call: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	refused("a second call", check, right, "hop: the approved call was already made once in this run; this one was not sent")
	unread := "hop: the call could not be checked; it was not sent"
	os.Remove(binding + ".used")
	refused("garbage", check, "not json", unread)
	refused("too long", check, call("mcp__cal__suggest_time", `"`+strings.Repeat("x", 1<<20)+`"`), unread)
	refused("no binding", []string{"check", filepath.Join(dir, "missing.json")}, right, unread)
	refused("a bad mode", []string{"allow"}, right, unread)
	refused("no mode", nil, right, unread)
	refused("check with more", []string{"check", binding, "extra"}, right, unread)
	os.WriteFile(filepath.Join(dir, "bad.json"), []byte(`{"tool": ""}`), 0o600)
	refused("an empty binding", []string{"check", filepath.Join(dir, "bad.json")}, right, unread)
}
