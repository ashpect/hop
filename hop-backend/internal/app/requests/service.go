// Package requests decides every request (04-grants.md, "How each request is
// decided"), and serves what waits on the owner, the owner's Allow and Deny,
// the activity log, the run hand-off and the asker's download. No parser
// reads a request (decision 23): it names its resource and action itself,
// and only its free text is screened.
package requests

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/screen"
	"github.com/conscience-ai/netlayer/internal/app/user"
	"github.com/conscience-ai/netlayer/internal/app/wire"
	"github.com/conscience-ai/netlayer/internal/app/words"
)

const (
	// perDay caps one asker's requests in any 24 hours (kept from before
	// Version 1): the screen spends the server's model key.
	// ponytail: calls at the same moment can pass it by their number.
	perDay = 300
	// screenLimit is how long the screen's model call may take.
	screenLimit = 20 * time.Second
	// joinGrace is how long the same request sent again on the newer path
	// waits before it joins the open one (2.4): a take back sent just before
	// it reaches the pair's lock first.
	joinGrace = time.Second
	// justRan is how long after a run its result is told as the answer to
	// the call that fetches it; later, the result says when it ran (5.6).
	justRan = time.Minute
	// deviceGoneAfterStart is how long after a start the server waits
	// before it ends the runs of a device it has not heard from: 60
	// seconds, plus a device's longest back off of 30.
	deviceGoneAfterStart = 90 * time.Second
)

// RunWait is how long the old path's call may take, counted from its start,
// before it answers that the request is still running: under the 60 seconds
// Claude Code waits for a first byte.
const RunWait = 45 * time.Second

// LiveTry is how long a run waits for a device with no work poll open: more
// than the gap between two polls, and than a device's first wait after an error.
const LiveTry = 3 * time.Second

// The service's errors carry the exact HTTP texts.
var (
	ErrNotFound  = errors.New("request not found")
	ErrAnswered  = errors.New("this request was already answered")
	ErrTakenBack = errors.New(words.WasTakenBack)
)

// Caller is the asker's agent: its account, and the label of the API key it
// used or the name of its web agent ("" with neither). WebAgent is that web
// agent's id, "" for any other caller.
type Caller struct {
	ID, Username, Agent, WebAgent string
}

// Reply is what the asker's agent is told: one text block, and the
// structured outcome. Bad is a call that could not be read (isError).
type Reply struct {
	Outcome wire.RequestOutcome
	Text    string
	Bad     bool
}

// Service decides requests. Nothing about a request lives in memory between
// two calls: the requests table is the record.
type Service struct {
	users     repository.UserRepository
	conns     repository.ConnectionRepository
	resources repository.ResourceRepository
	reqs      repository.RequestRepository
	screen    screen.Screener
	rulesOn   bool
	maxOpen   int
	baseURL   string
	linkKey   []byte
	Hub       *Hub

	locks   sync.Map // asker/owner -> *sync.Mutex
	now     func() time.Time
	started time.Time     // when the server started, for the device gone sweep
	runWait time.Duration // how long a call may take for a run's outcome, from its start
	liveTry time.Duration // how long a run waits for its device to open a poll
	tick    time.Duration // how often a waiting call reads the request again
}

// Config is what the service takes from the server's settings.
type Config struct {
	RulesEnabled  bool
	MaxOpen       int // requests of one person that wait on one owner at once, and that run, unless the owner set their own number
	PublicBaseURL string
	// LinkKey makes a read's download link from its request id: the same
	// link at every fetch, and none from the database alone.
	LinkKey []byte
}

func NewService(users repository.UserRepository, conns repository.ConnectionRepository,
	resources repository.ResourceRepository, reqs repository.RequestRepository, scr screen.Screener, cfg Config) *Service {
	return &Service{users: users, conns: conns, resources: resources, reqs: reqs, screen: scr,
		rulesOn: cfg.RulesEnabled, maxOpen: cfg.MaxOpen, baseURL: strings.TrimRight(cfg.PublicBaseURL, "/"),
		linkKey: cfg.LinkKey, Hub: NewHub(), now: time.Now, started: time.Now(), runWait: RunWait, liveTry: LiveTry, tick: time.Second}
}

// SetRunWait changes how long a call may take for a run, for tests.
func (s *Service) SetRunWait(d time.Duration) { s.runWait = d }

// SetLiveTry changes how long a run waits for its device to open a poll, for tests.
func (s *Service) SetLiveTry(d time.Duration) { s.liveTry = d }

// SetStarted changes when the server started, for tests.
func (s *Service) SetStarted(t time.Time) { s.started = t }

func bad(text string) Reply {
	return Reply{Bad: true, Text: "hop error: " + text, Outcome: wire.RequestOutcome{Said: text}}
}

func said(id, state, sentence string) Reply {
	return Reply{Text: sentence, Outcome: wire.RequestOutcome{RequestID: id, State: state, Said: sentence}}
}

// fault is a failure on hop's side: logged, and the caller hears it plainly.
func fault(where string, err error) Reply {
	slog.Error("request", "where", where, "err", err)
	return bad("something went wrong on hop's side. Try again in a moment.")
}

// Match finds who a request or hop_offers names (5.4 step 2): the caller's
// connections by username, display name or one word of that name, and the caller
// by their own username; only when none of them fits, anyone with that username.
// Text after an @ is a username and no name. Nobody: nil. "me" is the caller,
// whose agent may not know the username; no username is that short.
func (s *Service) Match(callerID, text string) ([]*db.User, error) {
	if strings.EqualFold(text, "me") {
		u, err := s.users.GetUserByID(callerID)
		if err != nil {
			return nil, fmt.Errorf("requests.Service.Match: %w", err)
		}
		return []*db.User{u}, nil
	}
	username, only := strings.CutPrefix(text, "@")
	out, err := s.conns.Named(callerID, username, only)
	if err != nil {
		return nil, fmt.Errorf("requests.Service.Match: %w", err)
	}
	switch u, err := s.users.GetUserByUsername(username); {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return nil, fmt.Errorf("requests.Service.Match: %w", err)
	case len(out) == 0 || u.ID == callerID:
		out = append(out, u)
	}
	return out, nil
}

// Person is someone on the wire: the username, and the display name or "".
func Person(username, name string) wire.Person {
	return wire.Person{Username: username, Name: user.DisplayName(name)}
}

// lock holds the asker and owner pair while a request is found or filed, so
// two equal calls at the same moment make one request (5.6). One server
// process only.
// ponytail: one small mutex per pair that ever asked stays in memory; drop
// idle ones if the number of pairs ever matters.
func (s *Service) lock(askerID, ownerID string) func() {
	m, _ := s.locks.LoadOrStore(askerID+"/"+ownerID, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// Ask is hop_request on the old path: the order of checks of
// docs/internals.md, 5.4. The first step that answers gives the reply. A
// request let through is waited for until RunWait after the call began.
func (s *Service) Ask(ctx context.Context, c Caller, a wire.RequestArgs) Reply {
	start := time.Now()
	q, own, reply := s.shape(c, a)
	if q == nil {
		return reply
	}
	reply, row := s.ask(ctx, q, own, false)
	switch {
	case row == nil:
		return reply
	case row.State == "waiting":
		return said(row.ID, "waiting", words.NotApprovedYet)
	}
	return s.await(ctx, row, start.Add(s.runWait))
}

// AskTask is hop_request from an agent that takes MCP tasks (2.4): a request
// that has to wait is answered with its task, and the call never waits for
// a run. A nil task is a direct answer.
func (s *Service) AskTask(ctx context.Context, c Caller, a wire.RequestArgs) (Reply, *Task) {
	q, own, reply := s.shape(c, a)
	if q == nil {
		return reply, nil
	}
	reply, row := s.ask(ctx, q, own, true)
	if row == nil {
		return reply, nil
	}
	if row.State == "allowed" && row.SentAt == nil {
		s.handOff(row)
	}
	cur, err := s.reqs.Get(row.ID)
	if err != nil {
		return fault("task", err), nil
	}
	if cur.State != "waiting" && cur.State != "allowed" { // the device cannot be reached
		return s.tell(cur), nil
	}
	t, err := s.taskOf(cur)
	if err != nil {
		return fault("task", err), nil
	}
	return Reply{}, t
}

// limit is step 1, taken where a request would be stored, so a caller past it
// can still fetch what is open: the reply to one who sent too many in the last
// 24 hours, or nil.
func (s *Service) limit(askerID string) *Reply {
	var r Reply
	switch n, err := s.reqs.CountLastDay(askerID); {
	case err != nil:
		r = fault("count", err)
	case n >= perDay:
		r = said("", "denied", words.TooManyRequests)
	default:
		return nil
	}
	return &r
}

// full is the reply to one who has as many requests with the owner as the owner
// lets one person have, or nil. Those that wait and those let through and not
// finished count apart, so ones the owner did not answer never hold back what a
// grant or a rule lets through. It comes before the screen, which costs a model
// call, and like the daily limit it stores nothing.
// ponytail: a grant or a rule that changes during the screen can let one past it.
func (s *Service) full(q *repository.Request) *Reply {
	owner, err := s.users.GetUserByID(q.OwnerID)
	if err != nil {
		r := fault("owner", err)
		return &r
	}
	n := 0
	if err := s.reqs.Tx(func(t *repository.RequestTx) error {
		state := "waiting"
		_, _, err := t.LiveGrant(q)
		if err == nil {
			state = "allowed"
		} else if errors.Is(err, repository.ErrNotFound) && s.rulesOn {
			var ans *repository.RuleAnswer
			if ans, err = t.RuleAnswer(q.OwnerID, q.AskerID, q.ResourceID, q.Action); err == nil {
				if ans.Access == "deny" { // settle refuses it
					return nil
				}
				state = "allowed"
			}
		}
		if err != nil && !errors.Is(err, repository.ErrNotFound) {
			return err
		}
		n, err = t.CountIn(q.AskerID, q.OwnerID, state)
		return err
	}); err != nil {
		r := fault("count open", err)
		return &r
	}
	if n < cmp.Or(owner.MaxOpen, s.maxOpen) {
		return nil
	}
	r := said("", "denied", words.TooManyOpen)
	return &r
}

// shape is steps 2 to 4: who, the shape of the call, and the connection. A
// nil request is answered by reply.
func (s *Service) shape(c Caller, a wire.RequestArgs) (q *repository.Request, own bool, reply Reply) {
	person := strings.TrimSpace(a.Person)
	if person == "" {
		return nil, false, bad("person is required")
	}
	// 2. Who.
	found, err := s.Match(c.ID, person)
	if err != nil {
		return nil, false, fault("match", err)
	}
	switch {
	case len(found) == 0:
		return nil, false, said("", "denied", words.NotConnected)
	case len(found) > 1:
		var names []string
		for _, u := range found { // with an @: a bare username may be a word of another's name
			names = append(names, "@"+u.Username+" ("+words.Name(Person(u.Username, u.Name))+")")
		}
		return nil, false, bad(fmt.Sprintf("%q fits several of your connections: %s. Name one by username.", person, strings.Join(names, ", ")))
	}
	owner := found[0]
	own = owner.ID == c.ID
	// 3. Shape.
	resource := strings.TrimSpace(a.Resource)
	action := strings.ToLower(strings.TrimSpace(a.Action)) // every action's name is lower case (client.Check)
	switch {
	case resource == "":
		return nil, false, bad("resource is required")
	case action == "":
		return nil, false, bad("action is required")
	case len(resource) > 255:
		return nil, false, bad("resource is too long")
	case len(action) > 64:
		return nil, false, bad("action is too long")
	}
	period, seconds, problem := Period(a.Period)
	if problem != "" {
		return nil, false, bad(problem)
	}
	in := Clean(a)
	q = &repository.Request{ID: uuid.NewString(), AskerID: c.ID, OwnerID: owner.ID, Agent: c.Agent,
		ResourceName: resource, Action: action, Inputs: in, SameKey: SameKey(resource, action, in),
		Period: period, Seconds: seconds}

	// 4. Connection (decision 27): refused at once, and the owner never sees it.
	if !own {
		ok, err := s.conns.AreConnected(c.ID, owner.ID)
		if err != nil {
			return nil, false, fault("connection", err)
		}
		if !ok {
			if r := s.limit(c.ID); r != nil {
				return nil, false, *r
			}
			return nil, false, s.refuse(q, "not_connected", "")
		}
	}
	return q, own, Reply{}
}

// ask is steps 5 to 12, under the pair's lock. A request that waits or was
// let through comes back as row, for the caller to answer; grace is the
// newer path's wait before it joins an open request (2.4).
func (s *Service) ask(ctx context.Context, q *repository.Request, own, grace bool) (Reply, *repository.Request) {
	unlock := s.lock(q.AskerID, q.OwnerID)
	defer func() { unlock() }()
	// 5. The same request sent again.
	same, err := s.reqs.Same(q.AskerID, q.OwnerID, q.SameKey)
	if grace && err == nil {
		unlock()
		time.Sleep(joinGrace)
		unlock = s.lock(q.AskerID, q.OwnerID)
		same, err = s.reqs.Same(q.AskerID, q.OwnerID, q.SameKey)
	}
	switch {
	case err == nil:
		if same.State == "waiting" || same.State == "allowed" {
			return Reply{}, same
		}
		r := s.tell(same)
		if r.Outcome.State == "ran" && s.now().Sub(*same.DoneAt) > justRan {
			before := words.FromBefore(*same.DoneAt)
			r.Outcome.Said = strings.TrimSpace(before + " " + r.Outcome.Said)
			r.Text = before + "\n" + r.Text
		}
		return r, nil
	case !errors.Is(err, repository.ErrNotFound):
		return fault("same", err), nil
	}
	if r := s.limit(q.AskerID); r != nil {
		return *r, nil
	}

	// 6. The resource and the action are on (02 open point 3, P9).
	x, err := s.resources.Named(q.OwnerID, q.ResourceName)
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return fault("resource", err), nil
	}
	var act *repository.Action
	if x != nil {
		act = x.Find(q.Action)
		// Any other action it does not have is the asker's own text, and the
		// owner's log would show it as something of this resource (ItemOf).
		if act != nil || slices.Contains([]string{"read", "ask", "write"}, q.Action) {
			q.ResourceID = x.ID
		}
	}
	if act == nil || !act.On {
		return s.refuse(q, "action_off", ""), nil
	}

	// 7. The inputs fit.
	if problem := Fit(act, q.Inputs, s.now()); problem != "" {
		return bad(problem), nil
	}

	// 7b. The limit on open requests, not on the owner's own.
	if !own {
		if r := s.full(q); r != nil {
			return *r, nil
		}
	}

	// 8. The free-text screen, on a question or an instruction only, and not on
	// the owner's own.
	if text := q.Inputs.Question + q.Inputs.Instruction; text != "" && !own {
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), screenLimit)
		attempt, err := s.screen.Screen(sctx, text)
		cancel()
		switch {
		case err != nil:
			slog.Error("the screen could not answer", "request_id", q.ID, "err", err)
			return s.refuse(q, "screen_error", "failed"), nil
		case attempt:
			return s.refuse(q, "screen", ""), nil
		}
	}

	// 9 to 12. Still as it was read, a grant, a rule, the owner; the owner's own
	// request needs no grant (decision 1). A change that the device registered since step
	// 6 (the screen takes seconds), or that the owner approved and the device has
	// not registered yet, denies the request as it denies those that wait: what
	// was given was for another call. So does a connection removed since step 4.
	if err := s.reqs.Tx(func(t *repository.RequestTx) error {
		same, detail, err := t.StillAsRead(x, q.Action)
		if err != nil {
			return err
		}
		if !own {
			ok, err := t.Connected(q.AskerID, q.OwnerID)
			if err != nil {
				return err
			}
			if !ok {
				q.State, q.Reason = "denied", "not_connected"
				return t.Save(q)
			}
		}
		switch {
		case detail != "": // hop_offers still lists the old action: the asker is told to wait, not to look there
			q.State, q.Reason, q.Detail = "denied", "changing", detail
			return t.Save(q)
		case !same:
			q.State, q.Reason = "denied", "changed"
			return t.Save(q)
		case own:
			q.State, q.Basis, q.DeviceID = "allowed", "own", x.DeviceID
			return t.Save(q)
		}
		return s.settle(t, q, x.DeviceID)
	}); err != nil {
		return fault("decide", err), nil
	}
	if q.State == "waiting" || q.State == "allowed" {
		return Reply{}, q
	}
	return s.told(q), nil
}

// refuse stores a request refused before any decision, or by the
// connection check, and tells the asker at once.
func (s *Service) refuse(q *repository.Request, reason, state string) Reply {
	q.State, q.Reason, q.Told = "denied", reason, true
	if state != "" {
		q.State = state
	}
	if err := s.reqs.Tx(func(t *repository.RequestTx) error { return t.Save(q) }); err != nil {
		return fault("refuse", err)
	}
	return said(q.ID, q.State, words.Told(reason, false))
}

// told tells the asker a request decided in the same call, and records it.
func (s *Service) told(q *repository.Request) Reply {
	if _, err := s.reqs.Tell(q.ID, ""); err != nil {
		return fault("tell", err)
	}
	return said(q.ID, q.State, words.Told(q.Reason, false))
}

// settle is steps 10 to 12 on a new request, or on a waiting one that is
// locked: a live grant, the newest rule, or the owner. deviceID is where its
// resource lives.
func (s *Service) settle(t *repository.RequestTx, q *repository.Request, deviceID string) error {
	allow := func(basis string, grantID, ruleID int64) error {
		q.State, q.Basis, q.GrantID, q.RuleID, q.DeviceID = "allowed", basis, grantID, ruleID, deviceID
		return t.Save(q)
	}

	// 10. A live grant lets it through, and no rule is read (decisions 1, 34).
	id, period, err := t.LiveGrant(q)
	switch {
	case err == nil:
		ok := true
		if period == "once" {
			if ok, err = t.UseOnce(id); err != nil {
				return err
			}
		}
		if ok {
			return allow("grant", id, 0)
		}
	case !errors.Is(err, repository.ErrNotFound):
		return err
	}

	// 11. The newest rule that covers the moment answers (decisions 2, 15).
	if s.rulesOn {
		ans, err := t.RuleAnswer(q.OwnerID, q.AskerID, q.ResourceID, q.Action)
		switch {
		case err == nil && ans.Access == "deny":
			q.State, q.Reason, q.Basis, q.RuleID = "denied", "rule", "rule", ans.ID
			return t.Save(q)
		case err == nil:
			capAt, err := s.capOf(t, q, ans.EndsAt)
			if err != nil {
				return err
			}
			gid, period, err := t.MakeGrant(repository.NewGrant{OwnerID: q.OwnerID, HolderID: q.AskerID, ResourceID: q.ResourceID,
				Action: q.Action, Period: q.Period, Seconds: q.Seconds, Cap: capAt, MadeBy: "rule", RuleID: &ans.ID, RequestID: q.ID})
			if err != nil {
				return err
			}
			ok := true
			if period == "once" {
				if ok, err = t.UseOnce(gid); err != nil {
					return err
				}
			}
			if ok {
				return allow("rule", gid, ans.ID)
			}
		case !errors.Is(err, repository.ErrNotFound):
			return err
		}
	}

	// 12. The owner is asked (decisions 2, 32).
	q.State = "waiting"
	return t.Save(q)
}

// capOf is where a new grant must end: the rule's end for a grant a rule
// makes (decision 10), and the first moment a deny rule answers (decision
// 11). nil for no end. With rules off there is no cap from rules.
func (s *Service) capOf(t *repository.RequestTx, q *repository.Request, ruleEnd *time.Time) (*time.Time, error) {
	if !s.rulesOn {
		return nil, nil
	}
	spans, err := t.RuleSpans(q.OwnerID, q.AskerID, q.ResourceID)
	if err != nil {
		return nil, err
	}
	at := repository.DenyFrom(spans, q.Action, s.now())
	if at == nil || (ruleEnd != nil && ruleEnd.Before(*at)) {
		at = ruleEnd
	}
	return at, nil
}

// handOff sends an allowed request to its device (part 2): when the device
// cannot be reached it fails at once, and a grant that was made stays.
func (s *Service) handOff(q *repository.Request) {
	if s.unreachable(q.ID, false) {
		return
	}
	s.Hub.Wake("device:" + q.DeviceID)
	go s.tryLive(q.ID, q.DeviceID)
}

// tryLive fails a run that its device is not there to take, also when it was
// heard from a moment ago: it has no poll open, and opens none within liveTry.
// A poll that opened counts also when it has ended again, as those of a busy
// device do.
func (s *Service) tryLive(id, deviceID string) {
	opened := s.Hub.Subscribe("poll:" + deviceID)
	defer s.Hub.Unsubscribe("poll:"+deviceID, opened)
	if s.Hub.Waits("device:" + deviceID) {
		return
	}
	select {
	case <-opened:
	case <-time.After(s.liveTry):
		s.unreachable(id, true)
	}
}

// unreachable fails a run not taken yet whose device cannot be reached, or
// is gone, wakes the asker's call, and says whether it did.
func (s *Service) unreachable(id string, gone bool) bool {
	failed, err := s.reqs.HandOff(id, gone)
	if err != nil {
		slog.Error("run hand-off", "request_id", id, "err", err)
	}
	if failed {
		s.Hub.Wake("request:" + id)
	}
	return failed
}

// await is step 13 on the old path: the hand-off, then the call waits for
// the outcome until deadline. A call past it still does the hand-off, reads
// the request once, and answers at once.
func (s *Service) await(ctx context.Context, q *repository.Request, deadline time.Time) Reply {
	if q.SentAt == nil {
		s.handOff(q)
	}
	sub := s.Hub.Subscribe("request:" + q.ID)
	defer s.Hub.Unsubscribe("request:"+q.ID, sub)
	for {
		cur, err := s.reqs.Get(q.ID)
		if err != nil {
			return fault("await", err)
		}
		if ctx.Err() != nil { // the call was closed: nobody would read what it tells
			return said(q.ID, "running", words.StillRunning)
		}
		if cur.State != "allowed" {
			return s.tell(cur)
		}
		left := time.Until(deadline)
		if left <= 0 {
			return said(q.ID, "running", words.StillRunning)
		}
		select {
		case <-sub:
		case <-time.After(min(left, s.tick)):
		case <-ctx.Done():
			return said(q.ID, "running", words.StillRunning)
		}
	}
}

// tell is a direct answer with the ending of a request that ran, was denied
// or failed, handed over (5.6). A result that is withheld is told as a
// request that did not go through.
func (s *Service) tell(q *repository.Request) Reply {
	r, withheld, err := s.hand(q)
	if withheld != nil && withheld != q { // since q was read
		r, withheld, err = s.hand(withheld)
	}
	switch {
	case err != nil:
		return fault("tell", err)
	case withheld != nil:
		return said(q.ID, "failed", words.Told(withheld.Reason, withheld.MayHaveRun))
	}
	return r
}

// hand gives the asker the ending of a request that ran, was denied or
// failed, and records that it was handed over (3.5). A result is handed only
// to someone still connected to its owner. withheld is the row as it now
// is, for a result that ran and is never handed over: taken back, not picked
// up, or withheld since q was read.
func (s *Service) hand(q *repository.Request) (reply Reply, withheld *repository.Request, err error) {
	if q.State == "ran" && (q.Reason == "taken_back" || q.Reason == "not_delivered") {
		return Reply{}, q, nil
	}
	if q.State == "ran" && q.Reason != "" { // withheld, also when the two are connected again or the action is on again
		return said(q.ID, "denied", words.Told(q.Reason, false)), nil, nil
	}
	if q.State != "ran" {
		h, err := s.reqs.Tell(q.ID, "")
		if err != nil {
			return Reply{}, nil, err
		}
		q.ToldAt = &h.At
		return said(q.ID, q.State, words.Told(q.Reason, q.MayHaveRun)), nil, nil
	}
	if q.AskerID != q.OwnerID {
		ok, err := s.conns.AreConnected(q.AskerID, q.OwnerID)
		if err != nil {
			return Reply{}, nil, err
		}
		if !ok { // removed since q was read
			return said(q.ID, "denied", words.NotConnected), nil, nil
		}
	}
	res := &wire.AskerResult{Kind: q.ResultKind}
	text, hash, note := q.ResultText, "", ""
	switch q.ResultKind {
	case "fields":
		if err := json.Unmarshal([]byte(q.ResultText), &res.Fields); err != nil {
			return Reply{}, nil, err
		}
		if strings.TrimSpace(strings.Join(slices.Collect(maps.Values(res.Fields)), "")) == "" {
			text, note = words.NoWordsBack, words.NoWordsBack
		}
	case "version":
		res.Name, text = q.ResultName, words.NewVersionSaved(q.ResultName)
	case "file":
		token := s.linkToken(q.ID)
		res.Name, res.URL = q.ResultName, s.baseURL+"/api/v1/results/"+token
		text = words.FileReady(q.ResultName, res.URL)
		sum := sha256.Sum256([]byte(token))
		hash = hex.EncodeToString(sum[:])
	default:
		res.Text = q.ResultText
	}
	h, err := s.reqs.Tell(q.ID, hash)
	if errors.Is(err, repository.ErrWithheld) { // a take back, the fetch limit or an event that withholds it got there first
		cur, err := s.reqs.Get(q.ID)
		return Reply{}, cur, err
	}
	if err != nil {
		return Reply{}, nil, err
	}
	q.ToldAt = &h.At
	if q.ResultKind == "file" {
		if h.NoFile { // the file waited longer than it is kept
			return said(q.ID, "failed", words.CouldNotComplete), nil, nil
		}
		res.ExpiresAt = h.At.Add(time.Hour).UTC().Format(time.RFC3339)
	}
	return Reply{Text: text, Outcome: wire.RequestOutcome{RequestID: q.ID, State: "ran", Said: note, Result: res}}, nil, nil
}

// linkToken is a read's download token: the same at every fetch, made from
// the request id with the server's key.
func (s *Service) linkToken(id string) string {
	m := hmac.New(sha256.New, s.linkKey)
	m.Write([]byte("hop result file " + id))
	return hex.EncodeToString(m.Sum(nil))
}

// Task is a request as the asker's agent follows it with MCP tasks (2.5).
type Task struct {
	ID        string
	Status    string // working | completed | cancelled
	Message   string // the status line; "" for none
	Result    *Reply // completed only
	PollMs    int
	CreatedAt time.Time
	UpdatedAt time.Time
}

// taskOf is the task of a request, by its row (2.5). An ending is handed
// over as it is read.
func (s *Service) taskOf(q *repository.Request) (*Task, error) {
	t := &Task{ID: q.ID, PollMs: 2000, CreatedAt: q.CreatedAt}
	ending := func(r Reply) {
		t.Status, t.Result = "completed", &r
	}
	switch {
	case q.Reason == "taken_back":
		t.Status, t.Message = "cancelled", words.Told(q.Reason, q.MayHaveRun)
	case q.State == "waiting":
		t.Status, t.Message, t.PollMs = "working", words.NotApprovedYet, 5000
	case q.State == "allowed" && q.SentAt == nil:
		t.Status, t.Message = "working", words.WaitingForTurn
	case q.State == "allowed":
		t.Status, t.Message = "working", words.RunningOnDevice
	case q.State == "ran" && q.Reason == "not_delivered":
		ending(said(q.ID, "failed", words.NotPickedUp))
	case q.State == "lapsed":
		h, err := s.reqs.Tell(q.ID, "")
		if err != nil {
			return nil, err
		}
		q.ToldAt = &h.At
		ending(said(q.ID, "lapsed", words.NoAnswerInTime))
	default:
		r, withheld, err := s.hand(q)
		if err != nil {
			return nil, err
		}
		if withheld != nil {
			return s.taskOf(withheld)
		}
		ending(r)
	}
	t.UpdatedAt = q.CreatedAt
	for _, at := range []*time.Time{q.DecidedAt, q.SentAt, q.DoneAt, q.ToldAt} {
		if at != nil && at.After(t.UpdatedAt) {
			t.UpdatedAt = *at
		}
	}
	return t, nil
}

// mine is a request of the caller as the asker, or ErrNotFound: another
// account's request is not found either.
func (s *Service) mine(c Caller, id string) (*repository.Request, error) {
	q, err := s.reqs.Get(id)
	switch {
	case errors.Is(err, repository.ErrNotFound):
		return nil, ErrNotFound
	case err != nil:
		return nil, fmt.Errorf("requests.Service.mine: %w", err)
	case q.AskerID != c.ID:
		return nil, ErrNotFound
	}
	return q, nil
}

// Mine is ErrNotFound unless the request is the caller's, as its asker.
func (s *Service) Mine(c Caller, id string) error {
	_, err := s.mine(c, id)
	return err
}

// Task is tasks/get: the caller's request as a task, its ending handed over
// when it has one. ErrNotFound for another account's request.
func (s *Service) Task(c Caller, id string) (*Task, error) {
	q, err := s.mine(c, id)
	if err != nil {
		return nil, err
	}
	t, err := s.taskOf(q)
	if err != nil {
		return nil, fmt.Errorf("requests.Service.Task: %w", err)
	}
	return t, nil
}

// TakeBack is tasks/cancel (3.3): the asker takes the request back. It ends
// a request that waits or is allowed, and closes an ending the asker was not
// handed; a device running it is told to stop at its next poll.
func (s *Service) TakeBack(c Caller, id string) error {
	q, err := s.mine(c, id)
	if err != nil {
		return err
	}
	unlock := s.lock(c.ID, q.OwnerID)
	device, err := s.reqs.TakeBack(id)
	unlock()
	if err != nil {
		return fmt.Errorf("requests.Service.TakeBack: %w", err)
	}
	s.Hub.Wake("request:" + id)
	if device != "" {
		s.Hub.Wake("device:" + device)
	}
	return nil
}

// Decide is the owner's Allow or Deny on a request that waits (decision 32),
// from any of the owner's devices (decision 24). Allow makes a grant for
// exactly the period asked, and the request goes to its device at once,
// unless a deny rule answers by now; neither creates a rule.
func (s *Service) Decide(ownerID, id string, allow bool) error {
	var q *repository.Request
	err := s.reqs.Tx(func(t *repository.RequestTx) error {
		var err error
		if q, err = t.LockWaiting(ownerID, id); err != nil {
			return err
		}
		if !allow {
			q.State, q.Reason, q.Basis = "denied", "owner", "owner"
			return t.Save(q)
		}
		// A deny rule that began to answer while the request waited answers
		// it, as step 11 would: a grant made now would end at once (decision
		// 11), and the owner is asked only when no rule answers (04).
		if s.rulesOn {
			ans, err := t.RuleAnswer(q.OwnerID, q.AskerID, q.ResourceID, q.Action)
			switch {
			case err == nil && ans.Access == "deny":
				q.State, q.Reason, q.Basis, q.RuleID = "denied", "rule", "rule", ans.ID
				return t.Save(q)
			case err != nil && !errors.Is(err, repository.ErrNotFound):
				return err
			}
		}
		capAt, err := s.capOf(t, q, nil)
		if err != nil {
			return err
		}
		gid, period, err := t.MakeGrant(repository.NewGrant{OwnerID: q.OwnerID, HolderID: q.AskerID, ResourceID: q.ResourceID,
			Action: q.Action, Period: q.Period, Seconds: q.Seconds, Cap: capAt, MadeBy: "owner", RequestID: q.ID})
		if err != nil {
			return err
		}
		q.GrantID = gid
		if period == "once" {
			if _, err := t.UseOnce(gid); err != nil {
				return err
			}
		}
		q.State, q.Basis, q.DeviceID = "allowed", "owner", q.ResourceDeviceID
		return t.Save(q)
	})
	switch {
	case errors.Is(err, repository.ErrNotFound):
		return ErrNotFound
	case errors.Is(err, repository.ErrTakenBack):
		return ErrTakenBack
	case errors.Is(err, repository.ErrAnswered):
		return ErrAnswered
	case err != nil:
		return fmt.Errorf("requests.Service.Decide: %w", err)
	}
	if q.State == "allowed" {
		s.handOff(q)
		// The grant may let the person's other waiting requests through.
		s.SettleWaiting(ownerID, q.AskerID, q.ResourceID, q.Action)
	}
	return nil
}

// SettleWaiting runs steps 10 and 11 again on the waiting requests of a person
// on a resource (on one action, or every action for ""), and hands off
// those let through. A rule accepted while a request waits answers it at
// once (04 open point 3): the rule conversation calls this after Accept.
func (s *Service) SettleWaiting(ownerID, askerID, resourceID, action string) {
	ids, err := s.reqs.WaitingFor(askerID, resourceID, action)
	if err != nil {
		slog.Error("settle waiting requests", "err", err)
		return
	}
	for _, id := range ids {
		var q *repository.Request
		err := s.reqs.Tx(func(t *repository.RequestTx) error {
			var err error
			if q, err = t.LockWaiting(ownerID, id); err != nil {
				return err
			}
			return s.settle(t, q, q.ResourceDeviceID)
		})
		switch {
		case errors.Is(err, repository.ErrNotFound), errors.Is(err, repository.ErrAnswered):
		case err != nil:
			slog.Error("settle a waiting request", "request_id", id, "err", err)
		case q.State == "allowed":
			s.handOff(q)
		}
	}
}

// Sweep runs the janitor's sweeps once. The runs of a device the server has
// not heard from end only once the server has run for 90 seconds, so a
// restart does not end the runs of devices that could not reach it.
func (s *Service) Sweep() {
	done, err := s.reqs.Sweep(s.now().Sub(s.started) >= deviceGoneAfterStart)
	if err != nil {
		slog.Error("janitor", "err", err)
	}
	for name, n := range done {
		if n > 0 {
			slog.Info("janitor", "sweep", name, "count", n)
		}
	}
}
