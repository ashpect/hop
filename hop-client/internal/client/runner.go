package client

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/conscience-ai/netlayer/hop-client/internal/agent"
	"github.com/conscience-ai/netlayer/hop-client/internal/box"
	"github.com/conscience-ai/netlayer/hop-client/internal/wire"
)

// The limits of a run (03-client-execution.md, open points 2, 3 and 4).
const (
	RunLimit = 2 * time.Minute // a run that passes this is stopped and fails
	Slots    = 4               // runs at a time; the rest wait on the server
	MaxFile  = 50 << 20        // the largest file or folder package a read hands back
	// ponytail: a box copy has a limit the notes do not set; raise it if real folders need more.
	MaxCopy = 500 << 20
)

// errStopped is the cause that ends a run the server no longer wants.
var errStopped = errors.New("the server stopped the run")

// idRule is what a request id must be for this device to run it: the id
// becomes part of a file name (a write's hidden new version).
var idRule = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// postWait is the first wait before a result is handed in again; it doubles.
var postWait = time.Second

// postTry is how long one try to hand a result in may take: one that hangs
// must not use up the time there is. A file has longer.
var postTry = 20 * time.Second

// Runner takes the runs the server hands this device, checks each against
// this device's own list, and runs it: read hands back a copy, ask and write
// run the agent in a fresh box.
type Runner struct {
	API      *API
	Folder   string                        // the hop folder
	Own      func(key string) (Item, bool) // this device's own list: what it registered
	Agent    agent.Agent
	Saved    func()                        // a new version was saved in the hop folder
	Runs     *sync.RWMutex                 // held for reading while a run goes on, so the hop folder does not move under it; nil for none
	Limit    time.Duration                 // RunLimit
	Slots    int                           // Slots
	TempRoot string                        // where boxes are made; "" for the system's temp folder
	MaxFile  int64                         // MaxFile
	MaxCopy  int64                         // MaxCopy
	Custom   func(key string) (Live, bool) // the live definition of a custom resource, from this device's store
	Scoped   agent.Scoped                  // runs a custom action: Claude Code, or the fake
	Copying  func(path string) bool        // a copy into the hop folder that runs now, which clean leaves; nil for none

	saving  sync.Mutex
	mu      sync.Mutex
	held    map[string]context.CancelCauseFunc // the runs going, by request id, until they end or the server stops them
	waiting map[string]string                  // a write's hidden new version waiting for the server's word: request id to its name
}

// refusedError is a check the agent makes before it starts, never after: the
// run fails as refused, which tells the server that nothing ran.
type refusedError string

func (r refusedError) Error() string { return string(r) }

// goos is the system hop runs on; tests set it.
var goos = runtime.GOOS

// noSandbox: an ask, a write and a custom action run wrapped in macOS's
// sandbox, and hop has none for another system yet. Nothing runs without one
// unless the owner set HOP_SANDBOX=off (07-segregation.md, open point 4).
const noSandbox = refusedError("This device runs no ask, write or custom action yet: hop's sandbox is only on a Mac so far. Read works.")

// noClaude: the owner disconnected Claude Code, or never connected it. A run
// that needs it is answered as halted: this device cannot be reached for it now.
const noClaude = refusedError("Claude Code is not connected on this device.")

func failed(reason, detail string) wire.Result {
	if r := []rune(detail); len(r) > 500 {
		detail = string(r[:500])
	}
	return wire.Result{Outcome: "failed", Reason: reason, Detail: detail}
}

// check is the client's own check before a run (03-client-execution.md, "The
// contract"; decision 24): this device's switch is on, the resource is in its
// own list as a kind it runs, the action is one of the item's own and is on,
// and what was sent fits what the action needs. A failed check gives the result to send,
// and nothing runs.
func (r *Runner) check(answerRequests bool, run wire.Run) (Item, *wire.Result) {
	refuse := func(reason, detail string) (Item, *wire.Result) {
		res := failed(reason, detail)
		return Item{}, &res
	}
	if !idRule.MatchString(run.RequestID) {
		return refuse("refused", "This request has an id this device cannot use.")
	}
	if !answerRequests {
		return refuse("halted", "Answer requests is off on this device.")
	}
	if run.Resource.Kind == "custom" {
		return Item{}, nil // checkCustom goes on
	}
	it, ok := r.Own(run.Resource.Key)
	if !ok || it.Kind() != run.Resource.Kind {
		return refuse("refused", "This resource is not in the hop folder of this device.")
	}
	own := it.actions()
	i := slices.IndexFunc(own, func(a wire.Action) bool { return a.Name == run.Action.Name })
	switch {
	case i < 0 && it.Link != "" && run.Action.Name == "write":
		return refuse("refused", "Write is not offered for a linked folder.")
	case i < 0:
		return refuse("refused", fmt.Sprintf("A %s has no action %q.", it.Kind(), run.Action.Name))
	}
	need := own[i].Needs.Kind
	if !run.Action.On {
		return refuse("refused", fmt.Sprintf("The action %s is switched off.", run.Action.Name))
	}
	if msg := fits(run.Action.Name, need, run.Inputs); msg != "" {
		return refuse("refused", msg)
	}
	return it, nil
}

// fits checks what a request sent against what its action needs.
func fits(action, need string, in wire.Inputs) string {
	q, ins := strings.TrimSpace(in.Question), strings.TrimSpace(in.Instruction)
	switch {
	case need == "nothing" && (q != "" || ins != "" || len(in.Params) > 0):
		return action + " needs nothing: no question, instruction or params."
	case need == "question" && (q == "" || ins != "" || len(in.Params) > 0):
		return action + " needs a question, and only that."
	case need == "instruction" && (ins == "" || q != "" || len(in.Params) > 0):
		return action + " needs an instruction, and only that."
	case utf8.RuneCountInString(q) > 4000 || utf8.RuneCountInString(ins) > 4000:
		return "The text is longer than 4000 characters."
	}
	return ""
}

// Handle checks one run and runs it within the time limit.
func (r *Runner) Handle(ctx context.Context, answerRequests bool, run wire.Run) wire.Result {
	it, refusal := r.check(answerRequests, run)
	custom := run.Resource.Kind == "custom"
	var live Live
	var da DraftAction
	var la LiveAction
	if refusal == nil && custom {
		live, da, la, refusal = r.checkCustom(run)
	}
	if refusal != nil {
		refusal.NoCall = custom
		return *refusal
	}
	limit := r.limitOf(run)
	runCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var res wire.Result
	var err error
	if custom {
		res, err = r.handleCustom(runCtx, live, da, la, run.Inputs)
	} else {
		res, err = r.do(runCtx, run.RequestID, it, run.Action.Name, run.Inputs)
	}
	noCall := res.NoCall
	var no refusedError
	switch {
	case errors.Is(context.Cause(ctx), errStopped): // logged only, never posted
		res = failed("stopped", "The server stopped the run.")
	case custom && res.Outcome == "ran": // its call is done, also when the time ran out after it
	case errors.Is(runCtx.Err(), context.DeadlineExceeded):
		res = failed("timeout", "The run took more than "+durationWords(limit)+".")
	case runCtx.Err() != nil:
		res = failed("run_failed", "The run was stopped: hop run is ending.")
	case errors.As(err, &no) && no == noClaude:
		res = failed("halted", string(no))
	case errors.As(err, &no):
		res = failed("refused", string(no))
	case err != nil:
		detail := err.Error()
		if it.Link != "" { // never a linked folder's path either
			detail = strings.ReplaceAll(detail, it.Link, "the linked folder")
		}
		res = failed("run_failed", r.scrub(detail))
	}
	res.NoCall = noCall && res.Outcome == "failed"
	return res
}

// limitOf is a run's time limit: r.Limit, or less, so the run ends 30
// seconds before the server's deadline (already in this device's clock). The
// deadline only ever shortens the limit.
func (r *Runner) limitOf(run wire.Run) time.Duration {
	limit := r.Limit
	if deadline, err := time.Parse(time.RFC3339, run.Deadline); err == nil {
		if d := (time.Until(deadline) - 30*time.Second).Truncate(time.Second); d > 0 && d < limit {
			limit = d
		}
	}
	return limit
}

// scrub keeps paths out of what the server gets: it never holds a path
// (03-client-execution.md, "The idea").
func (r *Runner) scrub(detail string) string {
	if r.Folder != "" { // a try from Add resources has none
		detail = strings.ReplaceAll(detail, r.Folder, "the hop folder")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		detail = strings.ReplaceAll(detail, home, "~")
	}
	return detail
}

func (r *Runner) do(ctx context.Context, id string, it Item, action string, in wire.Inputs) (wire.Result, error) {
	src := it.path(r.Folder)
	if action == "read" {
		return r.read(src, it)
	}
	b, err := box.New(r.TempRoot)
	if err != nil {
		slog.Warn("a box could not be made", "err", err)
		return wire.Result{}, errors.New("A box could not be made for the run.")
	}
	defer b.Remove()
	copied := filepath.Join(b.Dir, it.Name)
	if err := box.Copy(ctx, src, copied, r.MaxCopy); err != nil {
		if errors.Is(err, box.ErrTooBig) {
			return wire.Result{}, fmt.Errorf("The %s is bigger than %s, too big for a run.", it.Kind(), sizeWords(r.MaxCopy))
		}
		return wire.Result{}, fmt.Errorf("The %s could not be copied into a box.", it.Kind())
	}
	job := agent.Job{Dir: b.Dir, Tmp: b.Tmp, Name: it.Name, Folder: it.Folder, Action: action, Text: in.Question}
	if action == "ask" {
		answer, err := r.Agent.Run(ctx, job)
		if err != nil {
			return wire.Result{}, err
		}
		if answer = strings.TrimSpace(answer); answer == "" {
			return wire.Result{}, errors.New("The agent gave no answer.")
		}
		return wire.Result{Outcome: "ran", Kind: "text", Text: answer}, nil
	}
	job.Text = in.Instruction
	before, err := box.Hash(copied)
	if err != nil {
		return wire.Result{}, errors.New("The copy in the box could not be read.")
	}
	if _, err := r.Agent.Run(ctx, job); err != nil {
		return wire.Result{}, err
	}
	after, err := box.Hash(copied)
	if err != nil {
		return wire.Result{}, errors.New("The run left no copy to save.")
	}
	if after == before {
		return wire.Result{}, errors.New("The run changed nothing, so no new version was saved.")
	}
	name, err := r.hide(ctx, id, copied, it)
	if err != nil {
		return wire.Result{}, errors.New("The new version could not be saved in the hop folder.")
	}
	return wire.Result{Outcome: "ran", Kind: "version", Name: name}, nil
}

// read hands back a copy of the file, or of the folder as one zip package.
// Nothing runs.
func (r *Runner) read(src string, it Item) (wire.Result, error) {
	tooBig := fmt.Errorf("The %s is bigger than %s.", it.Kind(), sizeWords(r.MaxFile))
	name, data := it.Name, []byte(nil)
	if it.Folder {
		info, err := os.Lstat(src)
		if err != nil || !info.IsDir() {
			if it.Link != "" {
				return wire.Result{}, errors.New("The linked folder is not there any more.")
			}
			return wire.Result{}, errors.New("The folder is not in the hop folder any more.")
		}
		name += ".zip"
		if data, err = box.Zip(src, it.Name, r.MaxFile); errors.Is(err, box.ErrTooBig) {
			return wire.Result{}, tooBig
		} else if err != nil {
			return wire.Result{}, errors.New("The folder could not be packed.")
		}
	} else {
		f, err := os.OpenFile(src, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
		if err != nil {
			return wire.Result{}, errors.New("The file is not in the hop folder any more.")
		}
		defer f.Close()
		if data, err = io.ReadAll(io.LimitReader(f, r.MaxFile+1)); err != nil {
			return wire.Result{}, errors.New("The file could not be read.")
		}
		if int64(len(data)) > r.MaxFile {
			return wire.Result{}, tooBig
		}
	}
	return wire.Result{Outcome: "ran", Kind: "file", Name: name, DataBase64: base64.StdEncoding.EncodeToString(data)}, nil
}

// hidden is the start of the name a write's new version has until the
// server took its result: .hop-new-<request id>.<version name>. The watcher
// skips it, as it skips every name that starts with a dot.
func hidden(id string) string { return ".hop-new-" + id + "." }

// hiddenVersion reads a name made by hidden: an id that passes idRule, and a
// usable version name.
func hiddenVersion(name string) (id, version string, ok bool) {
	rest, ok := strings.CutPrefix(name, ".hop-new-")
	if !ok {
		return "", "", false
	}
	id, version, ok = strings.Cut(rest, ".")
	return id, version, ok && idRule.MatchString(id) && usableName(version)
}

// hide puts the changed copy next to the original under its hidden name,
// until the server took the result. The owner's own version is never touched.
func (r *Runner) hide(ctx context.Context, id, copied string, it Item) (string, error) {
	r.saving.Lock()
	defer r.saving.Unlock()
	name := box.NextVersion(r.Folder, it.Name, it.Folder)
	dst := filepath.Join(r.Folder, hidden(id)+name)
	if err := os.Rename(copied, dst); err != nil {
		// The box is on another disk: copy in under a name of its own, then rename.
		tmp := filepath.Join(r.Folder, ".hop-saving-"+id+"."+name)
		os.RemoveAll(tmp)
		err := box.CopyAll(ctx, copied, tmp, r.MaxCopy) // all of it: it was filtered on its way into the box
		if err == nil {
			err = os.Rename(tmp, dst)
		}
		if err != nil {
			os.RemoveAll(tmp)
			return "", err
		}
	}
	return name, nil
}

// place puts the hidden new version of id in place under its name, or under
// the next free one when that is taken by then. The watcher then registers it
// as a resource of its own, every action on.
func (r *Runner) place(id, name string) {
	r.saving.Lock()
	defer r.saving.Unlock()
	src, to := filepath.Join(r.Folder, hidden(id)+name), name
	info, err := os.Lstat(src)
	if err == nil {
		if _, err := os.Lstat(filepath.Join(r.Folder, name)); err == nil {
			to = box.NextVersion(r.Folder, name, info.IsDir())
			slog.Warn("a new version was put in place under another name", "request", id, "name", to)
		}
		err = os.Rename(src, filepath.Join(r.Folder, to))
	}
	if err != nil {
		slog.Warn("a new version could not be put in place", "request", id)
		return
	}
	if r.Saved != nil {
		r.Saved()
	}
	slog.Info("a new version was put in place", "request", id, "name", to)
}

// drop deletes every hidden new version of id.
func (r *Runner) drop(id string) {
	entries, _ := os.ReadDir(r.Folder)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), hidden(id)) {
			os.RemoveAll(filepath.Join(r.Folder, e.Name()))
		}
	}
}

// clean removes what this home's last hop left when it ended without its own
// cleanup: boxes in the box root and partial copies in the hop folder. Each
// hidden new version it finds waits for the server's word. It runs before
// the first poll, with the home lock held, so no run of this home is alive.
func (r *Runner) clean() {
	if r.Runs != nil {
		r.Runs.RLock()
		defer r.Runs.RUnlock()
	}
	boxes, partial := 0, 0
	if r.TempRoot != "" && box.CheckRoot(r.TempRoot) == nil { // a missing root holds nothing
		entries, _ := os.ReadDir(r.TempRoot)
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "hop-run-") {
				os.RemoveAll(filepath.Join(r.TempRoot, e.Name()))
				boxes++
			}
		}
	}
	entries, _ := os.ReadDir(r.Folder)
	r.mu.Lock()
	for _, e := range entries {
		if p := filepath.Join(r.Folder, e.Name()); strings.HasPrefix(e.Name(), ".hop-saving-") && (r.Copying == nil || !r.Copying(p)) {
			os.RemoveAll(p) // a copy of the door that runs through a sign in or a Change server stays
			partial++
		} else if id, version, ok := hiddenVersion(e.Name()); ok {
			r.waiting[id] = version
		}
	}
	waiting := len(r.waiting)
	r.mu.Unlock()
	if boxes+partial+waiting > 0 {
		slog.Info("left-overs found", "boxes", boxes, "partial copies", partial, "new versions waiting", waiting)
	}
}

// named is every id this device holds for the server's word: the runs going
// and the hidden new versions waiting.
func (r *Runner) named() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := slices.AppendSeq(slices.Collect(maps.Keys(r.held)), maps.Keys(r.waiting))
	slices.Sort(ids)
	return ids
}

// answer acts on the server's word on what this device named: a run it no
// longer wants is stopped, a waiting new version is put in place or deleted.
// An id leaves what is named as soon as its step is handed over, whether the
// step works or not. An old server sends no word, and took every result it
// was given: every waiting version goes in place.
func (r *Runner) answer(work wire.Work, wg *sync.WaitGroup) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range work.Stop {
		if stop, ok := r.held[id]; ok {
			stop(errStopped)
			delete(r.held, id)
		} else if _, ok := r.waiting[id]; ok {
			delete(r.waiting, id)
			r.later(wg, func() {
				r.drop(id)
				slog.Info("a new version the server did not take was deleted", "request", id)
			})
		}
	}
	taken := work.Taken
	if work.Stop == nil && work.Taken == nil {
		taken = slices.Collect(maps.Keys(r.waiting))
	}
	for _, id := range taken {
		if name, ok := r.waiting[id]; ok {
			delete(r.waiting, id)
			r.later(wg, func() { r.place(id, name) })
		}
	}
}

// later runs a step on the hop folder in a goroutine of its own, so the poll
// never waits on r.saving.
func (r *Runner) later(wg *sync.WaitGroup, step func()) {
	wg.Add(1)
	go func() {
		defer wg.Done()
		if r.Runs != nil {
			r.Runs.RLock()
			defer r.Runs.RUnlock()
		}
		step()
	}()
}

// localDeadlines puts each run's deadline into this device's clock: the time
// the server had left, from when its answer came in, so a device clock that
// is wrong changes nothing. With no now (an old server) a run has no deadline.
func localDeadlines(work *wire.Work, arrived time.Time) {
	now, nowErr := time.Parse(time.RFC3339, work.Now)
	for i, run := range work.Runs {
		deadline, err := time.Parse(time.RFC3339, run.Deadline)
		work.Runs[i].Deadline = ""
		if nowErr == nil && err == nil {
			work.Runs[i].Deadline = arrived.Add(deadline.Sub(now)).Format(time.RFC3339Nano)
		}
	}
}

// wallClock is the time of day; tests set it.
var wallClock = func() time.Time { return time.Now().Round(0) } // Round takes off the clock that stops during sleep

// cancelAfterSleep cancels a poll when the computer slept during it, and says
// so: its connection is dead, which nothing tells the client for a long time, and
// the server takes a device with no poll open for gone. Ticks stop during sleep,
// so one that comes far too late by the time of day is the first after it.
func cancelAfterSleep(ctx context.Context, cancel context.CancelFunc) *atomic.Bool {
	const every = 2 * time.Second
	slept, last := &atomic.Bool{}, wallClock()
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				now := wallClock()
				if now.Sub(last) > 5*every {
					slept.Store(true)
					cancel()
					return
				}
				last = now
			}
		}
	}()
	return slept
}

// Loop polls the server for runs and runs them, at most Slots at a time,
// until ctx ends or the server no longer knows this device.
func (r *Runner) Loop(ctx context.Context) error {
	if r.TempRoot != "" {
		defer os.Remove(r.TempRoot) // only when empty
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	r.mu.Lock()
	r.held, r.waiting = map[string]context.CancelCauseFunc{}, map[string]string{}
	r.mu.Unlock()
	r.clean()
	slots := make(chan struct{}, r.Slots)
	backoff := time.Second
	for ctx.Err() == nil {
		free := r.Slots - len(slots)
		wait := 25
		if free == 0 {
			wait = 5 // keep reaching the server while every slot is busy, so the device stays online
		}
		path := fmt.Sprintf("/api/v1/client/work?wait=%d&max=%d", wait, free)
		if ids := r.named(); len(ids) > 0 {
			path += "&running=" + strings.Join(ids, ",")
		}
		var work wire.Work
		pollCtx, cancel := context.WithTimeout(ctx, time.Duration(wait+5)*time.Second)
		slept := cancelAfterSleep(pollCtx, cancel)
		_, err := r.API.Call(pollCtx, "GET", path, nil, &work)
		cancel()
		if err != nil {
			if signedOut(err) {
				return ErrSignedOut
			}
			// The next poll must not go out on a connection that died with this one.
			http.DefaultClient.CloseIdleConnections()
			if slept.Load() {
				backoff = time.Second
				continue
			}
			if ctx.Err() == nil {
				slog.Warn("the hop server cannot be reached; trying again", "err", err, "in", backoff)
			}
			select {
			case <-ctx.Done():
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, 30*time.Second)
			continue
		}
		backoff = time.Second
		localDeadlines(&work, time.Now())
		r.answer(work, &wg)
		for _, run := range work.Runs {
			// The run is named from the next poll on, even while it waits for a slot or a move.
			runCtx, stop := context.WithCancelCause(ctx)
			if idRule.MatchString(run.RequestID) { // an unsafe id gets no entry, and Handle refuses it
				r.mu.Lock()
				r.held[run.RequestID] = stop
				r.mu.Unlock()
			}
			slots <- struct{}{}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { <-slots }()
				defer stop(nil)
				if r.Runs != nil {
					// ponytail: a run handed out while the folder moves waits, then looks in the old place and fails; the move takes a moment.
					r.Runs.RLock()
					defer r.Runs.RUnlock()
				}
				started := time.Now()
				res := r.Handle(runCtx, work.Device.AnswerRequests, run)
				r.mu.Lock()
				delete(r.held, run.RequestID)
				r.mu.Unlock()
				slog.Info("run", "request", run.RequestID, "resource", run.Resource.Name, "action", run.Action.Name,
					"outcome", res.Outcome, "reason", res.Reason, "took", time.Since(started).Round(time.Millisecond))
				r.finish(ctx, runCtx, run, res)
			}()
		}
	}
	return ctx.Err()
}

// finish hands a run's result in, with the loop's context. A run the server
// stopped posts nothing. A write's hidden new version goes in place only once
// the server took the result; any other ending deletes it.
func (r *Runner) finish(ctx, runCtx context.Context, run wire.Run, res wire.Result) {
	id, write := run.RequestID, run.Action.Name == "write" && idRule.MatchString(run.RequestID)
	if errors.Is(context.Cause(runCtx), errStopped) {
		if write {
			r.drop(id)
		}
		slog.Info("the server stopped a run", "request", id)
		return
	}
	version := write && res.Outcome == "ran" && res.Kind == "version"
	if write && !version {
		r.drop(id) // a timeout after the hide, or a failure
	}
	handed := r.post(ctx, run, res)
	if !version {
		return
	}
	switch handed {
	case postTaken:
		r.place(id, res.Name)
	case postRefused:
		r.drop(id)
	default: // the server's word on a later poll says
		r.mu.Lock()
		r.waiting[id] = res.Name
		r.mu.Unlock()
	}
}

// What became of a result handed in.
const (
	postUnknown = iota // 409, no answer until the deadline, or the loop ended: it may have reached the server
	postTaken          // 2xx
	postRefused        // 400, 401, 404 or 413
)

// post hands a result in, trying again while the server cannot be reached:
// until the run's deadline, when the server ends the request, and at least five
// times. Only the result is sent again: the run is over.
func (r *Runner) post(ctx context.Context, run wire.Run, res wire.Result) int {
	id := run.RequestID
	deadline, _ := time.Parse(time.RFC3339, run.Deadline) // an old server gives none
	try := postTry
	if res.Kind == "file" {
		try = 5 * time.Minute // up to 50 MB
	}
	for attempt, wait := 0, postWait; attempt < 5 || time.Now().Before(deadline); attempt, wait = attempt+1, min(wait*2, 10*time.Second) {
		postCtx, cancel := context.WithTimeout(ctx, try)
		_, err := r.API.Call(postCtx, "POST", "/api/v1/client/results/"+url.PathEscape(id), res, nil)
		cancel()
		var he *HTTPError
		if err == nil {
			return postTaken
		}
		if errors.As(err, &he) && he.Status < 500 {
			slog.Warn("the server did not take a result", "request", id, "err", err)
			if slices.Contains([]int{400, 401, 404, 413}, he.Status) {
				return postRefused
			}
			return postUnknown
		}
		select {
		case <-ctx.Done():
			return postUnknown
		case <-time.After(wait):
		}
	}
	slog.Warn("a result could not be handed in", "request", id)
	return postUnknown
}

func durationWords(d time.Duration) string {
	switch {
	case d == time.Minute:
		return "1 minute"
	case d > time.Minute && d%time.Minute == 0:
		return fmt.Sprintf("%d minutes", d/time.Minute)
	case d == time.Second:
		return "1 second"
	case d > 0 && d%time.Second == 0:
		return fmt.Sprintf("%d seconds", d/time.Second)
	}
	return d.String()
}
