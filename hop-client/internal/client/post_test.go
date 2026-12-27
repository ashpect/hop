package client

import (
	"context"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// The server is away longer than five tries: the result is taken once it is back.
func TestOnce_PostUntilTheDeadline(t *testing.T) {
	s := newSetup(t)
	s.f.set(func() { s.f.resultStatus["r1"] = 502 })
	run := wire.Run{RequestID: "r1", Deadline: time.Now().Add(3 * time.Second).Format(time.RFC3339Nano)}
	go func() {
		waitFor(t, "seven posts", func() bool { s.f.mu.Lock(); defer s.f.mu.Unlock(); return s.f.resultPosts["r1"] >= 7 })
		s.f.set(func() { s.f.resultStatus["r1"] = 0 })
	}()
	if got := s.r.post(context.Background(), run, wire.Result{Outcome: "ran", Kind: "text", Text: "x"}); got != postTaken {
		t.Fatalf("got %d", got)
	}
	s.f.set(func() { s.f.resultStatus["r2"] = 502 })
	run.RequestID, run.Deadline = "r2", time.Now().Add(300*time.Millisecond).Format(time.RFC3339Nano)
	if got := s.r.post(context.Background(), run, wire.Result{Outcome: "ran"}); got != postUnknown || s.f.resultPosts["r2"] < 5 {
		t.Fatalf("past the deadline: %d after %d", got, s.f.resultPosts["r2"])
	}
}

// One try that hangs does not use up the time: the result is sent again.
func TestOnce_APostThatHangsIsTriedAgain(t *testing.T) {
	postTry = 100 * time.Millisecond
	t.Cleanup(func() { postTry = 20 * time.Second })
	s := newSetup(t)
	hold := make(chan struct{})
	defer close(hold)
	s.f.set(func() { s.f.holdRoute, s.f.hold = "POST /api/v1/client/results/r1", hold })
	go func() {
		<-hold // the first try hangs, longer than a try may take
		s.f.set(func() { s.f.hold = nil })
	}()
	run := wire.Run{RequestID: "r1", Deadline: time.Now().Add(5 * time.Second).Format(time.RFC3339Nano)}
	if got := s.r.post(context.Background(), run, wire.Result{Outcome: "ran", Kind: "fields", Fields: map[string]string{"a": "b"}}); got != postTaken {
		t.Fatalf("got %d", got)
	}
}

// The server is away when the run ends: its result waits, and the run is not run again.
func TestOnce_OneRunHoweverOftenItsResultIsSent(t *testing.T) {
	cs := newCustomSetup(t, scopedScript)
	s := &setup{f: cs.f, r: cs.r}
	s.f.set(func() { s.f.resultStatus["r1"] = 503 })
	s.loop(t)
	s.f.push(customRun("r1", ".custom-cal", cs.cal, "find a free slot", true, map[string]string{"day": tomorrow(), "length": "30"}))
	waitFor(t, "seven posts", func() bool { s.f.mu.Lock(); defer s.f.mu.Unlock(); return s.f.resultPosts["r1"] >= 7 })
	s.f.set(func() { s.f.resultStatus["r1"] = 0 })
	if res := s.f.result(t, "r1"); res.Outcome != "ran" || res.NoCall {
		t.Fatalf("got %+v", res)
	}
	s.polledAfter(t, 2)
	cs.spy.mu.Lock()
	defer cs.spy.mu.Unlock()
	if cs.spy.runs != 1 {
		t.Fatalf("%d runs", cs.spy.runs)
	}
}
