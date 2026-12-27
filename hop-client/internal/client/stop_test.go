package client

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/conscience-ai/netlayer/hop-client/internal/agent"
	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// names lists the entries of dir, sorted, less the ones hopFolder makes
// that a run never touches.
func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if !slices.Contains([]string{".DS_Store", ".hidden-folder", "link.md"}, e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out
}

// captureLogs sends the logs of the rest of the test to a buffer.
func captureLogs(t *testing.T) *lockedBuffer {
	logs := &lockedBuffer{}
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil))) })
	return logs
}

// loop runs the runner's loop until the test ends, or until stop.
func (s *setup) loop(t *testing.T) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.r.Loop(ctx) }()
	var once sync.Once
	stop = func() { once.Do(func() { cancel(); <-done }) }
	t.Cleanup(stop)
	return stop
}

// polledAfter waits for n more work polls than there are now.
func (s *setup) polledAfter(t *testing.T, n int) {
	t.Helper()
	s.f.mu.Lock()
	want := len(s.f.workQueries) + n
	s.f.mu.Unlock()
	waitFor(t, "more polls", func() bool {
		s.f.mu.Lock()
		defer s.f.mu.Unlock()
		return len(s.f.workQueries) >= want
	})
}

// heldFor waits until a poll after the post of id names it: the device keeps
// its new version for the server's word.
func (s *setup) heldFor(t *testing.T, id string) {
	t.Helper()
	s.polledAfter(t, 1)
	waitFor(t, id+" named", func() bool {
		named := s.f.named()
		return slices.Contains(named[len(named)-1], id)
	})
}

// namedBy says whether a work poll named id in running.
func (s *setup) namedBy(id string) bool {
	return slices.ContainsFunc(s.f.named(), func(ids []string) bool { return slices.Contains(ids, id) })
}

// answeredAt is the index of the first work answer that said stop (or taken)
// for id, or that handed out its run; -1 for none.
func (s *setup) answeredAt(id string, in func(wire.Work) []string) int {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	return slices.IndexFunc(s.f.workAnswers, func(w wire.Work) bool { return slices.Contains(in(w), id) })
}

func stopOf(w wire.Work) []string { return w.Stop }

func runsOf(w wire.Work) []string {
	var ids []string
	for _, run := range w.Runs {
		ids = append(ids, run.RequestID)
	}
	return ids
}

// holding keeps a run until its context ends, and says when it started and ended.
type holding struct{ started, ended chan struct{} }

func (h *holding) Run(ctx context.Context, j agent.Job) (string, error) {
	h.started <- struct{}{}
	<-ctx.Done()
	h.ended <- struct{}{}
	return "", ctx.Err()
}

func within(t *testing.T, what string, ch chan struct{}, d time.Duration) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(d):
		t.Fatalf("waited more than %s for %s", d, what)
	}
}

func TestStopFromTheServerEndsTheRun(t *testing.T) {
	logs := captureLogs(t)
	s := newSetup(t)
	h := &holding{started: make(chan struct{}, 1), ended: make(chan struct{}, 1)}
	s.r.Agent = h
	s.loop(t)
	s.f.push(runOf("s1", "notes.md", "file", "ask", true, question))
	within(t, "the run to start", h.started, 10*time.Second)
	waitFor(t, "a poll naming s1", func() bool { return s.namedBy("s1") })
	if got := names(t, s.tempRoot); len(got) != 1 || !strings.HasPrefix(got[0], "hop-run-") {
		t.Fatalf("the box root holds %v while the run goes", got)
	}
	s.f.set(func() { s.f.stopIDs["s1"] = true })
	within(t, "the agent's context to end", h.ended, 2*time.Second)
	waitFor(t, "the log line", func() bool { return strings.Contains(logs.String(), `msg="the server stopped a run" request=s1`) })
	if got := names(t, s.tempRoot); len(got) != 0 {
		t.Fatalf("the box was left: %v", got)
	}
	s.polledAfter(t, 3)
	s.f.mu.Lock()
	posts := s.f.resultPosts["s1"]
	s.f.mu.Unlock()
	if posts != 0 {
		t.Fatalf("a stopped run posted %d times", posts)
	}
	at := s.answeredAt("s1", stopOf)
	if at < 0 {
		t.Fatal("the stop was never answered")
	}
	for i, ids := range s.f.named()[at+1:] {
		if slices.Contains(ids, "s1") {
			t.Fatalf("poll %d after the stop named s1 again: %v", i+1, ids)
		}
	}
}

func TestStoppedReadPostsNothing(t *testing.T) {
	logs := captureLogs(t)
	s := newSetup(t)
	s.r.Runs = &sync.RWMutex{}
	s.loop(t)
	s.polledAfter(t, 1) // the cleaner is done with the folder
	s.r.Runs.Lock()     // as a move of the hop folder does: the read waits mid-way
	s.f.push(runOf("r1", "notes.md", "file", "read", true, wire.Inputs{}))
	waitFor(t, "a poll naming r1", func() bool { return s.namedBy("r1") })
	s.f.set(func() { s.f.stopIDs["r1"] = true })
	waitFor(t, "the stop", func() bool { return s.answeredAt("r1", stopOf) >= 0 })
	s.polledAfter(t, 1) // the device polls again once it has acted on the stop: until then the read could end first
	s.r.Runs.Unlock()
	waitFor(t, "the log line", func() bool { return strings.Contains(logs.String(), `msg="the server stopped a run" request=r1`) })
	s.polledAfter(t, 2)
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	if n := s.f.resultPosts["r1"]; n != 0 {
		t.Fatalf("a stopped read posted %d times", n)
	}
}

func TestPollNamesWhatTheDeviceHolds(t *testing.T) {
	s := newSetup(t)
	g := &gate{open: make(chan struct{})}
	s.r.Agent = g
	os.WriteFile(filepath.Join(s.folder, ".hop-new-w1.notes.v2.md"), []byte("a version left waiting\n"), 0o644)
	s.loop(t)
	s.f.push(runOf("g1", "notes.md", "file", "ask", true, question))
	waitFor(t, "g1 to run", func() bool { return g.running() == 1 })
	at := s.answeredAt("g1", runsOf)
	waitFor(t, "the poll after the one that handed g1 out", func() bool { return len(s.f.named()) > at+1 })
	named := s.f.named()
	if !slices.Equal(named[0], []string{"w1"}) {
		t.Fatalf("the first poll named %v, want the waiting version", named[0])
	}
	if !slices.Equal(named[at+1], []string{"g1", "w1"}) {
		t.Fatalf("the poll after g1 was handed out named %v", named[at+1])
	}
	close(g.open)
	if res := s.f.result(t, "g1"); res.Outcome != "ran" {
		t.Fatalf("g1: %+v", res)
	}
	s.f.set(func() { s.f.takenIDs["w1"] = true })
	waitFor(t, "w1 put in place", func() bool {
		_, err := os.Stat(filepath.Join(s.folder, "notes.v2.md"))
		return err == nil
	})
	s.polledAfter(t, 2)
	s.f.mu.Lock()
	last := s.f.workQueries[len(s.f.workQueries)-1]
	s.f.mu.Unlock()
	if strings.Contains(last, "running") {
		t.Fatalf("with nothing held the poll still says %q", last)
	}
}

func TestRunLimitFollowsTheDeadline(t *testing.T) {
	s := newSetup(t)
	s.r.Limit = RunLimit
	run := runOf("t1", "notes.md", "file", "ask", true, wire.Inputs{Question: "take your time"})
	run.Deadline = time.Now().Add(33 * time.Second).UTC().Format(time.RFC3339Nano)
	started := time.Now()
	res := s.r.Handle(context.Background(), true, run)
	took := time.Since(started)
	if res.Outcome != "failed" || res.Reason != "timeout" || !regexp.MustCompile(`^The run took more than [23] seconds\.$`).MatchString(res.Detail) {
		t.Fatalf("got %+v", res)
	}
	if took < 2*time.Second || took > 4*time.Second {
		t.Fatalf("the run was stopped after %s, want 2 to 4 seconds", took)
	}
	for what, deadline := range map[string]string{
		"far ahead":   time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
		"in the past": time.Now().Add(-time.Minute).UTC().Format(time.RFC3339),
		"none":        "",
		"not a time":  "tomorrow",
	} {
		run.Deadline = deadline
		if got := s.r.limitOf(run); got != RunLimit {
			t.Errorf("%s: limit %s, want %s", what, got, RunLimit)
		}
	}
	run.Deadline = time.Now().Add(150*time.Second - time.Millisecond).Format(time.RFC3339Nano) // as after the way here, however fast this runs
	if got := s.r.limitOf(run); got != 119*time.Second {
		t.Errorf("the server's 150 seconds: limit %s, want 119s", got)
	}

	// Loop puts the deadline into this device's clock, whatever the server's says.
	arrived := time.Now()
	now := arrived.Add(-90 * time.Second).UTC()
	work := wire.Work{Now: now.Format(time.RFC3339), Runs: []wire.Run{{Deadline: now.Add(150 * time.Second).Format(time.RFC3339)}}}
	localDeadlines(&work, arrived)
	got, err := time.Parse(time.RFC3339, work.Runs[0].Deadline)
	if d := got.Sub(arrived); err != nil || d < 149*time.Second || d > 151*time.Second {
		t.Fatalf("a deadline %s after arrival (%v), want about 150s", d, err)
	}
	work = wire.Work{Runs: []wire.Run{{Deadline: now.Add(150 * time.Second).Format(time.RFC3339)}}}
	if localDeadlines(&work, arrived); work.Runs[0].Deadline != "" {
		t.Fatalf("no now from the server, yet a deadline %q", work.Runs[0].Deadline)
	}
	for d, want := range map[time.Duration]string{119 * time.Second: "119 seconds", time.Second: "1 second",
		time.Minute: "1 minute", 2 * time.Minute: "2 minutes", 90 * time.Second: "90 seconds"} {
		if got := durationWords(d); got != want {
			t.Errorf("durationWords(%s) = %q, want %q", d, got, want)
		}
	}
}

func TestVersionAppearsOnlyAfterTheServerTookIt(t *testing.T) {
	logs := captureLogs(t)
	s := newSetup(t)
	var saved atomic.Int32
	s.r.Saved = func() { saved.Add(1) }
	s.loop(t)
	write := func(id string, status int) {
		t.Helper()
		s.f.set(func() { s.f.resultStatus[id] = status })
		run := runOf(id, "notes.md", "file", "write", true, wire.Inputs{Instruction: "add a line"})
		if id == "down" {
			run.Deadline = "" // as an old server sends it: five tries and no more
		}
		s.f.push(run)
		waitFor(t, "the post of "+id, func() bool {
			s.f.mu.Lock()
			defer s.f.mu.Unlock()
			return s.f.resultPosts[id] > 0
		})
	}
	folderIs := func(what string, want ...string) {
		t.Helper()
		want = append(want, "atlas", "notes.md")
		slices.Sort(want)
		waitFor(t, what, func() bool { return slices.Equal(names(t, s.folder), want) })
	}

	write("ok", 0) // 200: put in place, and the watcher is kicked
	folderIs("ok in place", "notes.v2.md")
	waitFor(t, "Saved, which is called a moment after", func() bool { return saved.Load() == 1 })
	for _, c := range []struct {
		id     string
		status int
	}{{"gone", 404}, {"bad", 400}} {
		write(c.id, c.status)
		folderIs(c.id+" deleted", "notes.v2.md")
	}

	// 409: maybe its own earlier post: kept and named until the server's word.
	write("again-taken", 409)
	s.heldFor(t, "again-taken")
	folderIs("again-taken kept", ".hop-new-again-taken.notes.v3.md", "notes.v2.md")
	s.f.set(func() { s.f.takenIDs["again-taken"] = true })
	folderIs("again-taken in place", "notes.v2.md", "notes.v3.md")

	write("again-stopped", 409)
	s.heldFor(t, "again-stopped")
	folderIs("again-stopped kept", ".hop-new-again-stopped.notes.v4.md", "notes.v2.md", "notes.v3.md")
	s.f.set(func() { s.f.stopIDs["again-stopped"] = true })
	folderIs("again-stopped deleted", "notes.v2.md", "notes.v3.md")

	// The server cannot take it: five tries, then kept and named.
	write("down", 500)
	waitFor(t, "five posts of down", func() bool {
		s.f.mu.Lock()
		defer s.f.mu.Unlock()
		return s.f.resultPosts["down"] == 5
	})
	s.heldFor(t, "down")
	folderIs("down kept", ".hop-new-down.notes.v4.md", "notes.v2.md", "notes.v3.md")
	s.f.set(func() { s.f.takenIDs["down"] = true })
	folderIs("down in place", "notes.v2.md", "notes.v3.md", "notes.v4.md")
	waitFor(t, "Saved, three times in all", func() bool { return saved.Load() == 3 })

	// A place that fails says so once, and the id is not named again.
	write("lost", 409)
	s.heldFor(t, "lost")
	os.Remove(filepath.Join(s.folder, ".hop-new-lost.notes.v5.md"))
	s.f.set(func() { s.f.takenIDs["lost"] = true })
	waitFor(t, "the warning", func() bool { return strings.Contains(logs.String(), "a new version could not be put in place") })
	at := s.answeredAt("lost", func(w wire.Work) []string { return w.Taken })
	s.polledAfter(t, 2)
	if n := strings.Count(logs.String(), "a new version could not be put in place"); n != 1 {
		t.Fatalf("%d warnings, want 1", n)
	}
	for _, ids := range s.f.named()[at+1:] {
		if slices.Contains(ids, "lost") {
			t.Fatalf("lost named again: %v", ids)
		}
	}
	if saved.Load() != 3 {
		t.Fatalf("Saved called %d times, want 3", saved.Load())
	}
}

func TestTimeoutAfterTheHideDeletesTheVersion(t *testing.T) {
	s := newSetup(t)
	s.r.Limit = 300 * time.Millisecond
	s.r.saving.Lock() // the run reaches the hide, and waits there past its limit
	s.loop(t)
	s.f.push(runOf("w1", "notes.md", "file", "write", true, wire.Inputs{Instruction: "add a line"}))
	waitFor(t, "the agent", func() bool { return s.agent.count() == 1 })
	time.Sleep(400 * time.Millisecond)
	s.r.saving.Unlock()
	if res := s.f.result(t, "w1"); res.Outcome != "failed" || res.Reason != "timeout" {
		t.Fatalf("got %+v", res)
	}
	if got := names(t, s.folder); !slices.Equal(got, []string{"atlas", "notes.md"}) {
		t.Fatalf("the hop folder holds %v", got)
	}
}

func TestCleanerAtStart(t *testing.T) {
	logs := captureLogs(t)
	tmp := t.TempDir() // stands in for the system's temp folder
	s := newSetup(t)
	s.r.TempRoot = filepath.Join(tmp, "hop-boxes-0123456789abcdef")
	other := filepath.Join(tmp, "hop-boxes-fedcba9876543210")
	for _, dir := range []string{filepath.Join(s.r.TempRoot, "hop-run-1", "box"), filepath.Join(other, "hop-run-3"), filepath.Join(tmp, "hop-run-x")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(s.r.TempRoot, "hop-run-2"), nil, 0o600)
	for name, body := range map[string]string{".hop-saving-r9.notes.v2.md": "partial", ".hop-new-t1.notes.v2.md": "taken",
		".hop-new-s1.notes.v3.md": "stopped", ".hop-new-x": "no id", ".hop-new-a&b.c": "a bad id", "hop-saving-r9.md": "not hidden"} {
		os.WriteFile(filepath.Join(s.folder, name), []byte(body), 0o644)
	}
	s.f.set(func() { s.f.takenIDs["t1"], s.f.stopIDs["s1"] = true, true })
	s.loop(t)
	want := []string{".hop-new-a&b.c", ".hop-new-x", "atlas", "hop-saving-r9.md", "notes.md", "notes.v2.md"}
	waitFor(t, "t1 in place, s1 deleted", func() bool { return slices.Equal(names(t, s.folder), want) })
	if b, _ := os.ReadFile(filepath.Join(s.folder, "notes.v2.md")); string(b) != "taken" {
		t.Fatalf("notes.v2.md holds %q", b)
	}
	if got := s.f.named()[0]; !slices.Equal(got, []string{"s1", "t1"}) {
		t.Fatalf("the first poll named %v", got)
	}
	if got := names(t, s.r.TempRoot); len(got) != 0 {
		t.Fatalf("the box root holds %v", got)
	}
	for _, p := range []string{filepath.Join(other, "hop-run-3"), filepath.Join(tmp, "hop-run-x")} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s was removed: %v", filepath.Base(p), err)
		}
	}
	if !strings.Contains(logs.String(), `msg="left-overs found" boxes=2 "partial copies"=1 "new versions waiting"=2`) {
		t.Fatalf("the log says %s", logs.String())
	}

	// With no box root, nothing in the system's temp folder is touched.
	t.Setenv("TMPDIR", tmp)
	folder := t.TempDir()
	os.WriteFile(filepath.Join(folder, ".hop-saving-r1.notes.v2.md"), nil, 0o644)
	bare := &Runner{Folder: folder, held: map[string]context.CancelCauseFunc{}, waiting: map[string]string{}}
	bare.clean()
	if _, err := os.Stat(filepath.Join(tmp, "hop-run-x")); err != nil {
		t.Fatalf("TMPDIR/hop-run-x was removed: %v", err)
	}
	if got := names(t, folder); len(got) != 0 {
		t.Fatalf("the partial copy was left: %v", got)
	}
	// A box root that is missing counts as empty, and is not made.
	os.WriteFile(filepath.Join(folder, ".hop-saving-r2.notes.v2.md"), nil, 0o644)
	bare.TempRoot = filepath.Join(tmp, "hop-boxes-missing")
	bare.clean()
	if _, err := os.Stat(bare.TempRoot); err == nil {
		t.Fatal("the cleaner made the box root")
	}
	if got := names(t, folder); len(got) != 0 {
		t.Fatalf("the partial copy was left: %v", got)
	}
}

func TestOldServerPlacesWaitingVersions(t *testing.T) {
	s := newSetup(t)
	s.f.old = true
	os.WriteFile(filepath.Join(s.folder, ".hop-new-o1.notes.v2.md"), []byte("left\n"), 0o644)
	os.MkdirAll(filepath.Join(s.folder, ".hop-new-o2.atlas.v2"), 0o755)
	os.WriteFile(filepath.Join(s.folder, ".hop-new-o2.atlas.v2", "plan.md"), []byte("left\n"), 0o644)
	s.loop(t)
	waitFor(t, "both in place", func() bool {
		return slices.Equal(names(t, s.folder), []string{"atlas", "atlas.v2", "notes.md", "notes.v2.md"})
	})
	// A 409 from an old server: its next answer has no word, so the version goes in place.
	s.f.set(func() { s.f.resultStatus["o3"] = 409 })
	s.f.push(runOf("o3", "notes.md", "file", "write", true, wire.Inputs{Instruction: "add a line"}))
	waitFor(t, "o3 in place", func() bool {
		return slices.Equal(names(t, s.folder), []string{"atlas", "atlas.v2", "notes.md", "notes.v2.md", "notes.v3.md"})
	})
}

func TestRequestIDMustBeSafe(t *testing.T) {
	s := newSetup(t)
	s.r.Runs = &sync.RWMutex{}
	s.loop(t)
	s.polledAfter(t, 1)
	s.r.Runs.Lock() // the runs wait, so a poll would name them now if they had an entry
	ids := []string{"../x", "a/b", "a.b", strings.Repeat("a", 65)}
	for _, id := range ids {
		s.f.push(runOf(id, "notes.md", "file", "ask", true, question))
	}
	waitFor(t, "the runs handed out", func() bool {
		s.f.mu.Lock()
		defer s.f.mu.Unlock()
		return len(s.f.queue) == 0
	})
	s.polledAfter(t, 2)
	for _, named := range s.f.named() {
		if len(named) != 0 {
			t.Fatalf("a poll named %v", named)
		}
	}
	s.r.Runs.Unlock()
	for _, id := range ids {
		if res := s.f.result(t, id); res.Outcome != "failed" || res.Reason != "refused" || res.Detail != "This request has an id this device cannot use." {
			t.Fatalf("%s: %+v", id, res)
		}
	}
	if n := s.agent.count(); n != 0 {
		t.Fatalf("the agent ran %d times", n)
	}
	if res := s.r.Handle(context.Background(), true, runOf(strings.Repeat("a", 64), "notes.md", "file", "ask", true, question)); res.Outcome != "ran" {
		t.Fatalf("an id of 64 characters: %+v", res)
	}
}

func TestBoxRootIsPerHome(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	ra, rb := boxRoot(a), boxRoot(b)
	for _, r := range []string{ra, rb} {
		if filepath.Dir(r) != filepath.Clean(os.TempDir()) || !regexp.MustCompile(`^hop-boxes-[0-9a-f]{16}$`).MatchString(filepath.Base(r)) {
			t.Fatalf("box root %s", r)
		}
	}
	if ra == rb {
		t.Fatal("two homes share one box root")
	}
	link := filepath.Join(t.TempDir(), "home")
	if err := os.Symlink(a, link); err != nil {
		t.Fatal(err)
	}
	if got := boxRoot(link); got != ra {
		t.Fatalf("a home reached through a link: %s, want %s", got, ra)
	}

	s := newSetup(t)
	ask := runOf("q1", "notes.md", "file", "ask", true, question)
	if res := s.r.Handle(context.Background(), true, ask); res.Outcome != "ran" {
		t.Fatalf("got %+v", res)
	}
	os.RemoveAll(s.tempRoot) // as macOS's cleaning may do while the runner idles
	if res := s.r.Handle(context.Background(), true, ask); res.Outcome != "ran" {
		t.Fatalf("after the root was removed: %+v", res)
	}
	if info, err := os.Lstat(s.tempRoot); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("the root made again: %v %v", info, err)
	}

	real, open := filepath.Join(t.TempDir(), "real"), filepath.Join(t.TempDir(), "open")
	os.Mkdir(real, 0o700)
	os.Mkdir(open, 0o700)
	os.Chmod(open, 0o755)
	linked := filepath.Join(t.TempDir(), "linked")
	os.Symlink(real, linked)
	calls := s.agent.count()
	for _, root := range []string{linked, open} {
		s.r.TempRoot = root
		if res := s.r.Handle(context.Background(), true, ask); res.Outcome != "failed" || res.Detail != "A box could not be made for the run." {
			t.Fatalf("root %s: %+v", filepath.Base(root), res)
		}
	}
	if s.agent.count() != calls {
		t.Fatal("the agent ran with no box")
	}
	if got := names(t, real); len(got) != 0 {
		t.Fatalf("a box was made through the link: %v", got)
	}
}
