package client

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/hop-client/internal/agent"
	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// spy counts the runs that reach the agent.
type spy struct {
	mu    sync.Mutex
	calls int
	inner agent.Agent
}

func (s *spy) Run(ctx context.Context, j agent.Job) (string, error) {
	s.mu.Lock()
	s.calls++
	s.mu.Unlock()
	return s.inner.Run(ctx, j)
}

func (s *spy) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

// scriptAgent is the fake agent with the contract's script (part 8.2).
func scriptAgent(t *testing.T) *agent.Fake {
	t.Helper()
	p := filepath.Join(t.TempDir(), "agent.json")
	os.WriteFile(p, []byte(`{ "answers": [
  { "when": "timeline", "text": "Client A's launch is planned for 14 March." },
  { "when": "add a line", "write": { "path": "", "append": "Reviewed by Dev.\n" } },
  { "when": "take your time", "sleep_seconds": 130 },
  { "when": "break", "fail": true },
  { "when": "change nothing", "write": { "path": "", "append": "" } } ] }`), 0o600)
	f, err := agent.LoadFake(p)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

type setup struct {
	f        *fakeServer
	r        *Runner
	w        *Watcher
	agent    *spy
	folder   string
	tempRoot string
}

func newSetup(t *testing.T) *setup {
	t.Helper()
	f := newFakeServer(t)
	folder := hopFolder(t)
	w := watcherFor(f, folder)
	if err := w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	sp := &spy{inner: scriptAgent(t)}
	tempRoot := filepath.Join(t.TempDir(), "boxes") // made by the first box, closed to others
	r := &Runner{API: &API{Base: f.URL, Token: deviceToken}, Folder: folder, Own: w.Item, Agent: sp, Saved: w.Kick,
		Limit: 10 * time.Second, Slots: Slots, TempRoot: tempRoot, MaxFile: MaxFile, MaxCopy: MaxCopy}
	return &setup{f: f, r: r, w: w, agent: sp, folder: folder, tempRoot: tempRoot}
}

// refused checks a run fails its check and reaches no agent.
func (s *setup) refused(t *testing.T, on bool, run wire.Run, reason string) wire.Result {
	t.Helper()
	res := s.r.Handle(context.Background(), on, run)
	if res.Outcome != "failed" || res.Reason != reason {
		t.Fatalf("got %+v, want failed %s", res, reason)
	}
	if n := s.agent.count(); n != 0 {
		t.Fatalf("the agent ran %d times", n)
	}
	return res
}

var question = wire.Inputs{Question: "What is client A's timeline?"}

func TestD24_RefusesUnknownResource(t *testing.T) {
	s := newSetup(t)
	s.refused(t, true, runOf("r1", "missing.md", "file", "ask", true, question), "refused")
	s.refused(t, true, runOf("r2", "../notes.md", "file", "ask", true, question), "refused")
	s.refused(t, true, runOf("r3", ".DS_Store", "file", "read", true, wire.Inputs{}), "refused")
	s.refused(t, true, runOf("r4", "atlas", "file", "read", true, wire.Inputs{}), "refused") // the wrong kind
}

func TestD24_RefusesActionOff(t *testing.T) {
	s := newSetup(t)
	s.refused(t, true, runOf("r1", "notes.md", "file", "ask", false, question), "refused")
	s.refused(t, true, runOf("r2", "notes.md", "file", "delete", true, wire.Inputs{}), "refused")
}

func TestD24_RefusesBadInputs(t *testing.T) {
	s := newSetup(t)
	bad := map[string]wire.Run{
		"ask with nothing":        runOf("a", "notes.md", "file", "ask", true, wire.Inputs{Question: "  "}),
		"ask with an instruction": runOf("b", "notes.md", "file", "ask", true, wire.Inputs{Instruction: "add a line"}),
		"read with a question":    runOf("c", "notes.md", "file", "read", true, question),
		"write with a question":   runOf("d", "notes.md", "file", "write", true, question),
		"write with params":       runOf("e", "notes.md", "file", "write", true, wire.Inputs{Instruction: "x", Params: map[string]string{"day": "2026-12-18"}}),
		"a question too long":     runOf("f", "notes.md", "file", "ask", true, wire.Inputs{Question: strings.Repeat("q", 4001)}),
	}
	for what, run := range bad {
		t.Run(what, func(t *testing.T) { s.refused(t, true, run, "refused") })
	}
}

func TestD24_HaltedRunsNothing(t *testing.T) {
	s := newSetup(t)
	s.refused(t, false, runOf("r1", "notes.md", "file", "ask", true, question), "halted")
	s.refused(t, false, runOf("r2", "notes.md", "file", "read", true, wire.Inputs{}), "halted")
}

// TestD41_RefusesCustom: a custom resource this device's own agent did not
// set up (one registered by hand, or by another client) is never run.
func TestD41_RefusesCustom(t *testing.T) {
	s := newSetup(t)
	run := runOf("r1", "calendar", "custom", "find a free slot", true, wire.Inputs{Params: map[string]string{"day": "2026-12-18"}})
	if res := s.refused(t, true, run, "refused"); res.Detail != "This custom resource is not set up on this device." {
		t.Fatalf("detail %q", res.Detail)
	}
	// A custom run with the key of a file is still refused.
	s.refused(t, true, runOf("r2", "notes.md", "custom", "ask", true, question), "refused")
}

func TestD39_AskReturnsTextOnly(t *testing.T) {
	s := newSetup(t)
	res := s.r.Handle(context.Background(), true, runOf("r1", "atlas", "folder", "ask", true, question))
	if res.Outcome != "ran" || res.Kind != "text" || res.Text != "Client A's launch is planned for 14 March." ||
		res.Name != "" || res.DataBase64 != "" || res.Fields != nil {
		t.Fatalf("got %+v, want only the answer as text", res)
	}
}

// TestClaudeCodeRunsOnlyWhenConnected: the client invokes Claude Code only
// after Connect, and no longer after Disconnect (05, step 4 and "Leaving").
func TestClaudeCodeRunsOnlyWhenConnected(t *testing.T) {
	s := newSetup(t)
	dir, home := t.TempDir(), t.TempDir()
	started, claude := filepath.Join(dir, "started"), filepath.Join(dir, "claude")
	os.WriteFile(claude, []byte("#!/bin/sh\ntouch '"+started+"'\necho Client A launches on 14 March.\n"), 0o755)
	s.r.Agent = &claudeAgent{s: Settings{Home: home, ClaudeBin: claude}}
	for _, run := range []wire.Run{runOf("ask", "notes.md", "file", "ask", true, question),
		runOf("write", "notes.md", "file", "write", true, wire.Inputs{Instruction: "add a line"})} {
		res := s.r.Handle(context.Background(), true, run)
		if res.Outcome != "failed" || res.Reason != "refused" || res.Detail != "Claude Code is not connected on this device." {
			t.Fatalf("%s, not connected: %+v", run.RequestID, res)
		}
	}
	if _, err := os.Stat(started); err == nil {
		t.Fatal("Claude Code was started while it is not connected")
	}
	// Connect keeps the id of Claude Code's key in agents.json (door.go).
	writePrivate(filepath.Join(home, "agents.json"), []byte(`{"claude-code":{"key_id":"key-1"}}`))
	if res := s.r.Handle(context.Background(), true, runOf("ask-2", "notes.md", "file", "ask", true, question)); res.Outcome != "ran" || res.Text != "Client A launches on 14 March." {
		t.Fatalf("connected: %+v", res)
	}
	if _, err := os.Stat(started); err != nil {
		t.Fatal("Claude Code did not start once connected")
	}
}

func TestReadAFile(t *testing.T) {
	s := newSetup(t)
	res := s.r.Handle(context.Background(), true, runOf("r1", "notes.md", "file", "read", true, wire.Inputs{}))
	data, _ := base64.StdEncoding.DecodeString(res.DataBase64)
	if res.Outcome != "ran" || res.Kind != "file" || res.Name != "notes.md" || len(data) != 14*1024 {
		t.Fatalf("got %s %s %s with %d bytes", res.Outcome, res.Kind, res.Name, len(data))
	}
	if s.agent.count() != 0 {
		t.Fatal("a read runs no agent")
	}
}

func TestReadAFolderAsOnePackage(t *testing.T) {
	s := newSetup(t)
	res := s.r.Handle(context.Background(), true, runOf("r1", "atlas", "folder", "read", true, wire.Inputs{}))
	if res.Outcome != "ran" || res.Kind != "file" || res.Name != "atlas.zip" {
		t.Fatalf("got %+v", res.Outcome+" "+res.Kind+" "+res.Name)
	}
	data, _ := base64.StdEncoding.DecodeString(res.DataBase64)
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	slices.Sort(names)
	if want := []string{"atlas/plan.md", "atlas/sub/", "atlas/sub/deep.md"}; !slices.Equal(names, want) {
		t.Fatalf("the package holds %v, want %v (no .git, no .env)", names, want)
	}
}

func TestReadSizeLimit(t *testing.T) {
	s := newSetup(t)
	s.r.MaxFile = 1024
	for _, key := range []string{"notes.md", "atlas"} {
		s.r.MaxFile = map[string]int64{"notes.md": 1024, "atlas": 100}[key]
		kind := map[string]string{"notes.md": "file", "atlas": "folder"}[key]
		res := s.r.Handle(context.Background(), true, runOf("r", key, kind, "read", true, wire.Inputs{}))
		if res.Outcome != "failed" || res.Reason != "run_failed" || !strings.Contains(res.Detail, "bigger than") {
			t.Fatalf("%s: got %+v", key, res)
		}
	}
}

func TestWriteSavesANewVersion(t *testing.T) {
	s := newSetup(t)
	before, _ := os.ReadFile(filepath.Join(s.folder, "notes.md"))
	res := s.r.Handle(context.Background(), true, runOf("r1", "notes.md", "file", "write", true, wire.Inputs{Instruction: "Add a line at the end"}))
	if res.Outcome != "ran" || res.Kind != "version" || res.Name != "notes.v2.md" {
		t.Fatalf("got %+v", res)
	}
	// Hidden until the server took the result, then put in place.
	if got := names(t, s.folder); !slices.Equal(got, []string{".hop-new-r1.notes.v2.md", "atlas", "notes.md"}) {
		t.Fatalf("after the run the hop folder holds %v", got)
	}
	s.r.place("r1", res.Name)
	after, _ := os.ReadFile(filepath.Join(s.folder, "notes.md"))
	if !bytes.Equal(before, after) {
		t.Fatal("the owner's version was touched")
	}
	got, _ := os.ReadFile(filepath.Join(s.folder, "notes.v2.md"))
	if string(got) != string(before)+"Reviewed by Dev.\n" {
		t.Fatalf("the new version ends with %q", got[len(got)-20:])
	}
	// The new version shows up as its own resource, its actions on from the start (decision 37).
	if err := s.w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := keys(s.f.lastSync()); !slices.Equal(got, []string{"atlas", "notes.md", "notes.v2.md"}) {
		t.Fatalf("registered %v", got)
	}

	res = s.r.Handle(context.Background(), true, runOf("r2", "atlas", "folder", "write", true, wire.Inputs{Instruction: "write a summary"}))
	if res.Name != "atlas.v2" {
		t.Fatalf("got %+v", res)
	}
	if _, err := os.Stat(filepath.Join(s.folder, ".hop-new-r2.atlas.v2", "NOTES.md")); err != nil {
		t.Fatalf("the hidden folder version: %v", err)
	}
	s.r.place("r2", res.Name)
	if b, _ := os.ReadFile(filepath.Join(s.folder, "atlas.v2", "NOTES.md")); string(b) != "write a summary\n" {
		t.Fatalf("NOTES.md holds %q", b)
	}
	if _, err := os.Stat(filepath.Join(s.folder, "atlas.v2", ".env")); err == nil {
		t.Fatal("a left-out file came back in the new version")
	}
}

func TestWriteThatChangesNothingSavesNothing(t *testing.T) {
	s := newSetup(t)
	res := s.r.Handle(context.Background(), true, runOf("r1", "notes.md", "file", "write", true, wire.Inputs{Instruction: "change nothing"}))
	if res.Outcome != "failed" || res.Reason != "run_failed" {
		t.Fatalf("got %+v", res)
	}
	if _, err := os.Stat(filepath.Join(s.folder, "notes.v2.md")); err == nil {
		t.Fatal("a version was saved")
	}
}

func TestRunTimeLimit(t *testing.T) {
	s := newSetup(t)
	s.r.Limit = 300 * time.Millisecond
	started := time.Now()
	res := s.r.Handle(context.Background(), true, runOf("r1", "notes.md", "file", "ask", true, wire.Inputs{Question: "take your time"}))
	if res.Outcome != "failed" || res.Reason != "timeout" {
		t.Fatalf("got %+v", res)
	}
	if took := time.Since(started); took > 5*time.Second {
		t.Fatalf("the run was stopped after %s", took)
	}
	if s.r.Limit = RunLimit; durationWords(s.r.Limit) != "2 minutes" {
		t.Fatal(durationWords(s.r.Limit))
	}
	if left, _ := os.ReadDir(s.tempRoot); len(left) != 0 {
		t.Fatalf("the box was left: %v", left)
	}
}

func TestBoxIsRemoved(t *testing.T) {
	s := newSetup(t)
	runs := []wire.Run{
		runOf("ok", "notes.md", "file", "ask", true, question),
		runOf("write", "atlas", "folder", "write", true, wire.Inputs{Instruction: "add a line"}),
		runOf("fails", "notes.md", "file", "ask", true, wire.Inputs{Question: "please break"}),
		runOf("no-change", "notes.md", "file", "write", true, wire.Inputs{Instruction: "change nothing"}),
	}
	for _, run := range runs {
		res := s.r.Handle(context.Background(), true, run)
		if left, _ := os.ReadDir(s.tempRoot); len(left) != 0 {
			t.Fatalf("%s (%s): the box was left: %v", run.RequestID, res.Outcome, left)
		}
	}
	if n := s.agent.count(); n != len(runs) {
		t.Fatalf("the agent ran %d times", n)
	}
}

// gate holds every run until it is opened, and counts runs at the same time.
type gate struct {
	mu        sync.Mutex
	now, most int
	open      chan struct{}
}

func (g *gate) Run(ctx context.Context, j agent.Job) (string, error) {
	g.mu.Lock()
	g.now++
	g.most = max(g.most, g.now)
	g.mu.Unlock()
	defer func() { g.mu.Lock(); g.now--; g.mu.Unlock() }()
	select {
	case <-g.open:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	return "an answer", nil
}

func (g *gate) running() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.now
}

func TestFourRunsAtATime(t *testing.T) {
	s := newSetup(t)
	g := &gate{open: make(chan struct{})}
	s.r.Agent = g
	var ids []string
	for i := range 6 {
		id := "r" + string(rune('0'+i))
		ids = append(ids, id)
		s.f.push(runOf(id, "notes.md", "file", "ask", true, question))
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- s.r.Loop(ctx) }()
	waitFor(t, "four runs", func() bool { return g.running() == 4 })
	waitFor(t, "a poll with no free slot", func() bool {
		s.f.mu.Lock()
		defer s.f.mu.Unlock()
		return slices.ContainsFunc(s.f.workQueries, func(q string) bool { return strings.HasPrefix(q, "wait=5&max=0&") })
	})
	s.f.mu.Lock()
	waiting := len(s.f.queue)
	s.f.mu.Unlock()
	if waiting != 2 {
		t.Fatalf("%d runs wait on the server, want 2", waiting)
	}
	close(g.open)
	for _, id := range ids {
		if res := s.f.result(t, id); res.Outcome != "ran" || res.Text != "an answer" {
			t.Fatalf("%s: %+v", id, res)
		}
	}
	cancel()
	<-done
	if g.most != 4 {
		t.Fatalf("%d runs at the same time, want 4", g.most)
	}
}

func TestLoopStopsWhenSignedOut(t *testing.T) {
	s := newSetup(t)
	s.f.mu.Lock()
	s.f.removed = true
	s.f.mu.Unlock()
	if err := s.r.Loop(context.Background()); err != ErrSignedOut {
		t.Fatalf("got %v", err)
	}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("waited too long for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestAFailureHoldsNoPath(t *testing.T) {
	s := newSetup(t)
	os.Remove(filepath.Join(s.folder, "notes.md")) // gone after the last look at the hop folder
	for _, action := range []string{"read", "ask", "write"} {
		in := map[string]wire.Inputs{"read": {}, "ask": question, "write": {Instruction: "add a line"}}[action]
		res := s.r.Handle(context.Background(), true, runOf("r-"+action, "notes.md", "file", action, true, in))
		if res.Outcome != "failed" || res.Reason != "run_failed" || strings.Contains(res.Detail, "/") {
			t.Fatalf("%s: %+v", action, res)
		}
	}
	if got := s.r.scrub("open " + s.folder + "/notes.md: denied"); got != "open the hop folder/notes.md: denied" {
		t.Fatalf("scrub: %q", got)
	}
}
