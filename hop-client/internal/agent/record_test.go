package agent

import (
	"strings"
	"testing"
)

// stream is a run's stream-json as Claude Code 2.1.353 writes it (steps 1
// and 2 of 2026-12-20), cut to the keys that matter.
const stream = `{"type":"system","subtype":"hook_started","message":"a system line whose message is a string"}
{"type":"system","subtype":"init","cwd":"/box","tools":["StructuredOutput","mcp__cal__suggest_time"],"mcp_servers":[{"name":"cal","status":"connected","source":"dynamic"}],"slash_commands":["mcp__x__prompt"],"permissionMode":"dontAsk"}
not json at all
{"type":"assistant","message":{"id":"msg_1","content":[{"type":"text","text":"I will call it."},{"type":"tool_use","id":"toolu_1","name":"mcp__cal__suggest_time","input":{"durationMinutes":30}}]}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":[{"type":"text","text":"line one"},{"type":"image"},{"type":"text","text":"line two"}]}]},"tool_result_meta":[{"id":"toolu_1","permission_decision":{"decision":"accept","source":"hook","reason_type":"hook"}}]}
{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_2","name":"mcp__cal__suggest_time","input":{"durationMinutes":60}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"toolu_2","content":"PreToolUse:mcp__cal__suggest_time hook error: hop: the approved call was already made once in this run; this one was not sent","is_error":true}]},"tool_result_meta":[{"id":"toolu_2","permission_decision":{"decision":"reject","source":"hook","reason_type":"hook","hook_framing":{"lead":"x"}}}]}
{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_3","name":"StructuredOutput","input":{"slots":"10:00"}}]}}
{"type":"system","subtype":"init","tools":["Bash"],"mcp_servers":[]}
{"type":"result","subtype":"success","is_error":false,"num_turns":4,"permission_denials":[{"tool_name":"mcp__cal__suggest_time","tool_use_id":"toolu_2","tool_input":{}}],"structured_output":{"slots":"10:00"}}
`

func TestReadRecord(t *testing.T) {
	inits := 0
	rec, err := ReadRecord(strings.NewReader(stream), func(r Record) bool {
		inits++
		if !r.Started || len(r.Calls) != 0 || len(r.Servers) != 1 {
			t.Errorf("init saw %+v", r)
		}
		return true
	})
	if err != nil || inits != 1 {
		t.Fatalf("%v, %d inits", err, inits)
	}
	if !rec.Started || len(rec.Servers) != 1 || rec.Servers[0] != (ServerState{"cal", "connected"}) || strings.Join(rec.Tools, ",") != "StructuredOutput,mcp__cal__suggest_time" {
		t.Fatalf("init: %+v", rec)
	}
	if len(rec.Calls) != 3 {
		t.Fatalf("%d calls", len(rec.Calls))
	}
	c1, c2, c3 := rec.Calls[0], rec.Calls[1], rec.Calls[2]
	if c1.Message != "msg_1" || c1.Tool != "mcp__cal__suggest_time" || string(c1.Input) != `{"durationMinutes":30}` || !c1.Answered || c1.IsError ||
		c1.Text != "line one\nline two" || c1.Decision != "accept" || c1.Source != "hook" {
		t.Errorf("call 1: %+v", c1)
	}
	if !c2.Answered || !c2.IsError || !strings.Contains(c2.Text, "already made once") || c2.Decision != "reject" || c2.Source != "hook" {
		t.Errorf("call 2: %+v", c2)
	}
	if c3.Tool != "StructuredOutput" || c3.Answered {
		t.Errorf("call 3: %+v", c3)
	}
	if d := rec.Done; d == nil || d.Subtype != "success" || d.IsError || d.Denials != 1 || string(d.Structured) != `{"slots":"10:00"}` {
		t.Errorf("done: %+v", rec.Done)
	}

	// Why Claude Code stopped, in its own words. Else result is the model's answer, which is not kept.
	for line, want := range map[string]string{
		`{"type":"result","subtype":"success","is_error":true,"result":"You've hit your session limit\nresets 3pm"}`: "You've hit your session limit",
		`{"type":"result","subtype":"error_max_turns","is_error":true}`:                                              "",
		`{"type":"result","subtype":"success","is_error":false,"result":"10:00 to 10:30"}`:                           "",
	} {
		if rec, _ := ReadRecord(strings.NewReader(line), nil); rec.Done == nil || rec.Done.Problem != want {
			t.Errorf("%s: %+v", line, rec.Done)
		}
	}

	// An onInit that gives false stops the read at the first line.
	rec, err = ReadRecord(strings.NewReader(stream), func(Record) bool { return false })
	if err != nil || !rec.Started || rec.Calls != nil || rec.Done != nil {
		t.Fatalf("stopped: %+v %v", rec, err)
	}
	// No init: not started. A result with no structured output, or null.
	rec, _ = ReadRecord(strings.NewReader(`{"type":"result","subtype":"success","structured_output":null}`), nil)
	if rec.Started || rec.Done == nil || rec.Done.Structured != nil {
		t.Fatalf("no init: %+v", rec)
	}
	// A line over 1 MiB is an error.
	if _, err := ReadRecord(strings.NewReader(`{"type":"x","pad":"`+strings.Repeat("x", 1<<20)+`"}`+"\n"), nil); err == nil {
		t.Fatal("a line over 1 MiB was read")
	}
}
