package client

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

// Runner takes the runs the server hands this device, checks each against
// this device's own list, and runs it: read hands back a copy, ask and write
// run the agent in a fresh box.
type Runner struct {
	API      *API
	Folder   string                        // the hop folder
	Own      func(key string) (Item, bool) // this device's own list: what it registered
	Agent    agent.Agent
	Saved    func()        // a new version was saved in the hop folder
	Runs     *sync.RWMutex // held for reading while a run goes on, so the hop folder does not move under it; nil for none
	Limit    time.Duration // RunLimit
	Slots    int           // Slots
	TempRoot string        // where boxes are made; "" for the system's temp folder
	MaxFile  int64         // MaxFile
	MaxCopy  int64         // MaxCopy

	saving sync.Mutex
}

// needs is what each action of a file or a folder needs from the asker.
var needs = map[string]string{"read": "nothing", "ask": "question", "write": "instruction"}

// refusedError is a check the agent makes before it starts. The run fails as
// refused, since nothing ran.
type refusedError string

func (r refusedError) Error() string { return string(r) }

func failed(reason, detail string) wire.Result {
	if r := []rune(detail); len(r) > 500 {
		detail = string(r[:500])
	}
	return wire.Result{Outcome: "failed", Reason: reason, Detail: detail}
}

// check is the client's own check before a run (03-client-execution.md, "The
// contract"; decision 24): this device's switch is on, the resource is in its
// own list as a kind it runs, the action exists there and is on, and what was
// sent fits what the action needs. A failed check gives the result to send,
// and nothing runs.
func (r *Runner) check(answerRequests bool, run wire.Run) (Item, *wire.Result) {
	refuse := func(reason, detail string) (Item, *wire.Result) {
		res := failed(reason, detail)
		return Item{}, &res
	}
	if !answerRequests {
		return refuse("halted", "Answer requests is off on this device.")
	}
	if run.Resource.Kind == "custom" {
		return refuse("refused", "This client does not run custom resources yet.")
	}
	it, ok := r.Own(run.Resource.Key)
	if !ok || it.Kind() != run.Resource.Kind {
		return refuse("refused", "This resource is not in the hop folder of this device.")
	}
	need, ok := needs[run.Action.Name]
	if !ok {
		return refuse("refused", fmt.Sprintf("A %s has no action %q.", it.Kind(), run.Action.Name))
	}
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
	if refusal != nil {
		return *refusal
	}
	ctx, cancel := context.WithTimeout(ctx, r.Limit)
	defer cancel()
	res, err := r.do(ctx, it, run.Action.Name, run.Inputs)
	var no refusedError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return failed("timeout", "The run took more than "+durationWords(r.Limit)+".")
	case ctx.Err() != nil:
		return failed("run_failed", "The run was stopped: hop run is ending.")
	case errors.As(err, &no):
		return failed("refused", string(no))
	case err != nil:
		return failed("run_failed", r.scrub(err.Error()))
	}
	return res
}

// scrub keeps paths out of what the server gets: it never holds a path
// (03-client-execution.md, "The idea").
func (r *Runner) scrub(detail string) string {
	detail = strings.ReplaceAll(detail, r.Folder, "the hop folder")
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		detail = strings.ReplaceAll(detail, home, "~")
	}
	return detail
}

func (r *Runner) do(ctx context.Context, it Item, action string, in wire.Inputs) (wire.Result, error) {
	src := filepath.Join(r.Folder, it.Name)
	if action == "read" {
		return r.read(src, it)
	}
	b, err := box.New(r.TempRoot)
	if err != nil {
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
	name, err := r.save(ctx, copied, it)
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

// save puts the changed copy next to the original as its new version, which
// the watcher then registers as a resource of its own, every action off.
// The owner's own version is never touched.
func (r *Runner) save(ctx context.Context, copied string, it Item) (string, error) {
	r.saving.Lock()
	defer r.saving.Unlock()
	name := box.NextVersion(r.Folder, it.Name, it.Folder)
	dst := filepath.Join(r.Folder, name)
	if err := os.Rename(copied, dst); err != nil {
		// The box is on another disk: copy in under a hidden name the watcher skips.
		tmp := filepath.Join(r.Folder, ".hop-saving-"+name)
		os.RemoveAll(tmp)
		err := box.Copy(ctx, copied, tmp, r.MaxCopy)
		if err == nil {
			err = os.Rename(tmp, dst)
		}
		if err != nil {
			os.RemoveAll(tmp)
			return "", err
		}
	}
	if r.Saved != nil {
		r.Saved()
	}
	return name, nil
}

// Loop polls the server for runs and runs them, at most Slots at a time,
// until ctx ends or the server no longer knows this device.
func (r *Runner) Loop(ctx context.Context) error {
	var wg sync.WaitGroup
	defer wg.Wait()
	slots := make(chan struct{}, r.Slots)
	backoff := time.Second
	for ctx.Err() == nil {
		free := r.Slots - len(slots)
		wait := 25
		if free == 0 {
			wait = 5 // keep reaching the server while every slot is busy, so the device stays online
		}
		var work wire.Work
		pollCtx, cancel := context.WithTimeout(ctx, time.Duration(wait+20)*time.Second)
		_, err := r.API.Call(pollCtx, "GET", fmt.Sprintf("/api/v1/client/work?wait=%d&max=%d", wait, free), nil, &work)
		cancel()
		if err != nil {
			if signedOut(err) {
				return ErrSignedOut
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
		for _, run := range work.Runs {
			slots <- struct{}{}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { <-slots }()
				if r.Runs != nil {
					// ponytail: a run handed out while the folder moves waits, then looks in the old place and fails; the move takes a moment.
					r.Runs.RLock()
					defer r.Runs.RUnlock()
				}
				started := time.Now()
				res := r.Handle(ctx, work.Device.AnswerRequests, run)
				slog.Info("run", "request", run.RequestID, "resource", run.Resource.Name, "action", run.Action.Name,
					"outcome", res.Outcome, "reason", res.Reason, "took", time.Since(started).Round(time.Millisecond))
				r.post(ctx, run.RequestID, res)
			}()
		}
	}
	return ctx.Err()
}

// post hands a result in, trying again while the server cannot be reached.
func (r *Runner) post(ctx context.Context, id string, res wire.Result) {
	for attempt, wait := 0, time.Second; attempt < 5; attempt, wait = attempt+1, wait*2 {
		postCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		_, err := r.API.Call(postCtx, "POST", "/api/v1/client/results/"+url.PathEscape(id), res, nil)
		cancel()
		var he *HTTPError
		if err == nil || (errors.As(err, &he) && he.Status < 500) {
			if err != nil {
				slog.Warn("the server did not take a result", "request", id, "err", err)
			}
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
	slog.Warn("a result could not be handed in", "request", id)
}

func durationWords(d time.Duration) string {
	if d >= time.Minute && d%time.Minute == 0 {
		n := int(d / time.Minute)
		if n == 1 {
			return "1 minute"
		}
		return fmt.Sprintf("%d minutes", n)
	}
	return d.String()
}
