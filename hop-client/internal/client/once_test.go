package client

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/hop-client/internal/agent"
	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

func TestOnce_NoCallSaysWhetherTheCallWentOut(t *testing.T) {
	called := func(j agent.CustomJob) { os.WriteFile(filepath.Join(j.Tmp, "binding.json.used"), nil, 0o600) }
	cs := newCustomSetup(t, scopedScript)
	inner := cs.r.Scoped
	good := map[string]string{"day": tomorrow(), "length": "30"}
	for name, c := range map[string]struct {
		do     func(ctx context.Context, j agent.CustomJob) (agent.Record, error)
		limit  time.Duration
		reason string
		noCall bool
	}{
		"failed before the call": {func(ctx context.Context, j agent.CustomJob) (agent.Record, error) {
			return agent.Record{}, errors.New("boom")
		}, time.Minute, "run_failed", true},
		"stopped after the call": {func(ctx context.Context, j agent.CustomJob) (agent.Record, error) {
			called(j)
			return agent.Record{}, errors.New("boom")
		}, time.Minute, "run_failed", false},
		"out of time before the call": {func(ctx context.Context, j agent.CustomJob) (agent.Record, error) {
			<-ctx.Done()
			return agent.Record{}, ctx.Err()
		}, 50 * time.Millisecond, "timeout", true},
		"out of time after the call": {func(ctx context.Context, j agent.CustomJob) (agent.Record, error) {
			called(j)
			<-ctx.Done()
			return agent.Record{}, ctx.Err()
		}, 50 * time.Millisecond, "timeout", false},
		"killed after the call": {func(ctx context.Context, j agent.CustomJob) (agent.Record, error) {
			called(j)
			r := goodRecord()
			r.Calls, r.Done = []agent.Call{{Message: "1", Tool: j.Tool}}, nil
			return r, nil
		}, time.Minute, "run_failed", false},
		"answered before the tool did": {func(ctx context.Context, j agent.CustomJob) (agent.Record, error) {
			called(j)
			r := goodRecord()
			r.Calls[1].Message = "1"
			return r, nil
		}, time.Minute, "run_failed", false},
		"let through without hop's check": {func(ctx context.Context, j agent.CustomJob) (agent.Record, error) {
			r := goodRecord()
			r.Calls[0].Source = "config"
			return r, nil
		}, time.Minute, "run_failed", false},
		"out of time, and the record alone shows the call": {func(ctx context.Context, j agent.CustomJob) (agent.Record, error) {
			<-ctx.Done()
			return goodRecord(), ctx.Err()
		}, 50 * time.Millisecond, "timeout", false},
		"stopped by hop's check": {func(ctx context.Context, j agent.CustomJob) (agent.Record, error) {
			r := goodRecord()
			r.Calls[0].IsError, r.Calls[0].Decision, r.Calls[0].Text = true, "reject", callLate
			return r, nil
		}, time.Minute, "run_failed", true},
		"no call in the record": {func(ctx context.Context, j agent.CustomJob) (agent.Record, error) {
			r := goodRecord()
			r.Calls = nil
			return r, nil
		}, time.Minute, "run_failed", true},
		"too much text": {func(ctx context.Context, j agent.CustomJob) (agent.Record, error) {
			called(j)
			r := goodRecord()
			r.Calls[0].Text = strings.Repeat("x", 50001)
			return r, nil
		}, time.Minute, "run_failed", false},
		"nobody is signed in to the app": {func(ctx context.Context, j agent.CustomJob) (agent.Record, error) {
			called(j)
			r := goodRecord()
			r.Calls[0].IsError, r.Calls[0].Text = true, `MCP server "claude.ai Google Calendar" needs to be connected in claude.ai (run /mcp to connect it)`
			return r, nil
		}, time.Minute, "run_failed", true},
	} {
		cs.r.Limit = c.limit
		cs.r.Scoped = scripted{inner, c.do}
		res := cs.r.Handle(context.Background(), true, customRun("r", ".custom-cal", cs.cal, "find a free slot", true, good))
		if res.Outcome != "failed" || res.Reason != c.reason || res.NoCall != c.noCall {
			t.Errorf("%s: %+v", name, res)
		}
	}
	cs.r.Limit = time.Minute
	// the listing says it is not connected: no run at all
	cs2 := newCustomSetup(t, `{"connectors": [{"name": "claude.ai Google Calendar", "status": "needs-auth"}]}`)
	if res := cs2.r.Handle(context.Background(), true, customRun("r", ".custom-cal", cs2.cal, "find a free slot", true, good)); !res.NoCall {
		t.Errorf("needs-auth: %+v", res)
	}
	cs2.r.TempRoot = filepath.Join(cs2.r.Folder, "notes.md", "boxes") // no box can be made there
	if res := cs2.r.Handle(context.Background(), true, customRun("r", ".custom-cal", cs2.cal, "find a free slot", true, good)); res.Reason != "run_failed" || !res.NoCall {
		t.Errorf("no box: %+v", res)
	}
	if res := cs2.r.Handle(context.Background(), true, customRun("r", ".custom-gone", cs2.cal, "find a free slot", true, good)); res.Reason != "refused" || !res.NoCall {
		t.Errorf("refused: %+v", res)
	}
	if res := cs2.r.Handle(context.Background(), true, runOf("r", "notes.md", "file", "ask", true, wire.Inputs{Question: "break"})); res.Outcome != "failed" || res.NoCall {
		t.Errorf("a file: %+v", res)
	}
	cs.r.Scoped = inner
	if res := cs.r.Handle(context.Background(), true, customRun("r", ".custom-cal", cs.cal, "find a free slot", true, good)); res.Outcome != "ran" || res.NoCall {
		t.Errorf("ran: %+v", res)
	}
}

func TestOnce_CheckCallUntil(t *testing.T) {
	b := filepath.Join(t.TempDir(), "binding.json")
	in := `{"tool_name": "t", "tool_input": {}}`
	for until, want := range map[string]int{
		time.Now().Add(-time.Second).Format(time.RFC3339Nano): 2, time.Now().Add(time.Minute).Format(time.RFC3339Nano): 0,
	} {
		os.Remove(b + ".used")
		os.WriteFile(b, []byte(`{"tool": "t", "arguments": {"a": 1}, "until": "`+until+`"}`), 0o600)
		var out, errOut bytes.Buffer
		if got := CheckCall([]string{"check", b}, strings.NewReader(in), &out, &errOut); got != want {
			t.Errorf("until %s: exit %d %s", until, got, errOut.String())
		}
		if _, err := os.Stat(b + ".used"); (err == nil) != (want == 0) {
			t.Errorf("until %s: used %v", until, err)
		}
	}
	os.WriteFile(b, []byte(`{"tool": "t", "arguments": {"a": 1}, "until": "soon"}`), 0o600)
	os.Remove(b + ".used")
	var out, errOut bytes.Buffer
	if got := CheckCall([]string{"check", b}, strings.NewReader(in), &out, &errOut); got != 2 {
		t.Errorf("a bad until: exit %d", got)
	}
}

// A hop that quits in the middle of a run says nothing of it, never that no
// call went out; and it leaves no box.
func TestOnce_QuitInTheMiddleOfARunPostsNothing(t *testing.T) {
	cs := newCustomSetup(t, scopedScript)
	s := &setup{f: cs.f, r: cs.r}
	calling := make(chan struct{})
	cs.r.Scoped = scripted{cs.r.Scoped, func(ctx context.Context, j agent.CustomJob) (agent.Record, error) {
		os.WriteFile(filepath.Join(j.Tmp, "binding.json.used"), nil, 0o600)
		close(calling)
		<-ctx.Done()
		return agent.Record{}, ctx.Err()
	}}
	quit := s.loop(t)
	s.f.push(customRun("r1", ".custom-cal", cs.cal, "find a free slot", true, map[string]string{"day": tomorrow(), "length": "30"}))
	within(t, "the call", calling, 10*time.Second)
	started := time.Now()
	quit()
	if took := time.Since(started); took > 2*time.Second {
		t.Errorf("hop took %s to quit", took)
	}
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	if s.f.resultPosts["r1"] != 0 {
		t.Fatalf("posted %+v", s.f.results["r1"])
	}
	if entries, _ := os.ReadDir(cs.boxes); len(entries) != 0 {
		t.Fatalf("left in the box root: %v", entries)
	}
}
