// Package requests decides every request (04-grants.md, "How each request is
// decided"), and serves what waits on the owner, the owner's Allow and Deny,
// the activity log, the run hand-off and the asker's download. No parser
// reads a request (decision 23): it names its resource and action itself,
// and only its free text is screened.
package requests

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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
)

// The service's errors carry the exact HTTP texts.
var (
	ErrNotFound = errors.New("request not found")
	ErrAnswered = errors.New("this request was already answered")
)

// Caller is the asker's agent: its account and the label of the API key it
// used ("" with OAuth or the dev header).
type Caller struct {
	ID, Username, Agent string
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
	budget    int
	baseURL   string
	Hub       *Hub

	locks   sync.Map // asker/owner -> *sync.Mutex
	now     func() time.Time
	runWait time.Duration // how long a call waits for a run's outcome
	tick    time.Duration // how often a waiting call reads the request again
}

// Config is what the service takes from the server's settings.
type Config struct {
	RulesEnabled  bool
	AskBudget     int
	PublicBaseURL string
}

func NewService(users repository.UserRepository, conns repository.ConnectionRepository,
	resources repository.ResourceRepository, reqs repository.RequestRepository, scr screen.Screener, cfg Config) *Service {
	return &Service{users: users, conns: conns, resources: resources, reqs: reqs, screen: scr,
		rulesOn: cfg.RulesEnabled, budget: cfg.AskBudget, baseURL: strings.TrimRight(cfg.PublicBaseURL, "/"),
		Hub: NewHub(), now: time.Now, runWait: 110 * time.Second, tick: time.Second}
}

// SetRunWait changes how long a call waits for a run, for tests.
func (s *Service) SetRunWait(d time.Duration) { s.runWait = d }

// Budget is the weekly question budget.
func (s *Service) Budget() int { return s.budget }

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

// Match finds who a request or hop_offers names (5.4 step 2): an exact
// username of anyone first, case ignored, the caller's own included; or else
// every accepted connection whose display name, or one word of it, is the
// text, case ignored. Nobody: nil.
func (s *Service) Match(callerID, text string) ([]*db.User, error) {
	u, err := s.users.GetUserByUsername(text)
	if err == nil {
		return []*db.User{u}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("requests.Service.Match: %w", err)
	}
	conns, err := s.conns.List(callerID)
	if err != nil {
		return nil, fmt.Errorf("requests.Service.Match: %w", err)
	}
	var out []*db.User
	for _, c := range conns {
		if c.Status != db.ConnectionStatusAccepted {
			continue
		}
		if strings.EqualFold(c.Name, text) || slices.ContainsFunc(strings.Fields(c.Name),
			func(w string) bool { return strings.EqualFold(w, text) }) {
			out = append(out, &db.User{ID: c.UserID, Username: c.Username, Name: c.Name})
		}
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

// Ask is hop_request: the order of checks of impl/21-contract.md, 5.4. The
// first step that answers gives the reply.
func (s *Service) Ask(ctx context.Context, c Caller, a wire.RequestArgs) Reply {
	person := strings.TrimSpace(a.Person)
	if person == "" {
		return bad("person is required")
	}
	// 1. The limit.
	n, err := s.reqs.CountLastDay(c.ID)
	if err != nil {
		return fault("count", err)
	}
	if n >= perDay {
		return said("", "denied", words.TooManyRequests)
	}
	// 2. Who.
	found, err := s.Match(c.ID, person)
	if err != nil {
		return fault("match", err)
	}
	switch {
	case len(found) == 0:
		return said("", "denied", words.NotConnected)
	case len(found) > 1:
		var names []string
		for _, u := range found {
			names = append(names, u.Username+" ("+words.Name(Person(u.Username, u.Name))+")")
		}
		return bad(fmt.Sprintf("%q fits several of your connections: %s. Name one by username.", person, strings.Join(names, ", ")))
	}
	owner := found[0]
	own := owner.ID == c.ID
	// 3. Shape.
	resource, action := strings.TrimSpace(a.Resource), strings.TrimSpace(a.Action)
	switch {
	case resource == "":
		return bad("resource is required")
	case action == "":
		return bad("action is required")
	case len(resource) > 255:
		return bad("resource is too long")
	case len(action) > 64:
		return bad("action is too long")
	}
	period, seconds, problem := Period(a.Period)
	if problem != "" {
		return bad(problem)
	}
	in := Clean(a)
	q := &repository.Request{ID: uuid.NewString(), AskerID: c.ID, OwnerID: owner.ID, Agent: c.Agent,
		ResourceName: resource, Action: action, Inputs: in, SameKey: SameKey(resource, action, in),
		Period: period, Seconds: seconds}

	// 4. Connection (decision 27): refused at once, and the owner never sees it.
	if !own {
		ok, err := s.conns.AreConnected(c.ID, owner.ID)
		if err != nil {
			return fault("connection", err)
		}
		if !ok {
			return s.refuse(q, "not_connected", "")
		}
	}

	unlock := s.lock(c.ID, owner.ID)
	reply, run := s.ask(ctx, q, own)
	unlock()
	if run != nil {
		return s.await(ctx, run)
	}
	return reply
}

// ask is steps 5 to 12, under the pair's lock. A request that was let
// through comes back as run, for step 13 outside the lock.
func (s *Service) ask(ctx context.Context, q *repository.Request, own bool) (Reply, *repository.Request) {
	// 5. The same request sent again.
	same, err := s.reqs.Same(q.AskerID, q.OwnerID, q.SameKey)
	switch {
	case err == nil:
		switch same.State {
		case "waiting":
			return said(same.ID, "waiting", words.NotApprovedYet), nil
		case "allowed":
			return Reply{}, same
		}
		return s.tell(same), nil
	case !errors.Is(err, repository.ErrNotFound):
		return fault("same", err), nil
	}

	// 6. The resource and the action are on (02 open point 3, P9).
	x, err := s.resources.Named(q.OwnerID, q.ResourceName)
	if err != nil && !errors.Is(err, repository.ErrNotFound) {
		return fault("resource", err), nil
	}
	var act *repository.Action
	if x != nil {
		act = x.Find(q.Action)
		q.ResourceID = x.ID
	}
	if act == nil || !act.On {
		return s.refuse(q, "action_off", ""), nil
	}

	// 7. The inputs fit.
	if problem := Fit(q.Action, act.Needs, q.Inputs); problem != "" {
		return bad(problem), nil
	}

	// The owner's own request needs no grant (decision 1).
	if own {
		q.State, q.Basis, q.DeviceID = "allowed", "own", x.DeviceID
		if err := s.reqs.Tx(func(t *repository.RequestTx) error { return t.Save(q) }); err != nil {
			return fault("save own", err), nil
		}
		return Reply{}, q
	}

	// 8. The free-text screen, on a question or an instruction only.
	if text := q.Inputs.Question + q.Inputs.Instruction; text != "" {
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

	// 9 to 12. The budget, a grant, a rule, the owner.
	if err := s.reqs.Tx(func(t *repository.RequestTx) error {
		return s.settle(t, q, x.DeviceID, act.Needs.Kind)
	}); err != nil {
		return fault("decide", err), nil
	}
	switch q.State {
	case "waiting":
		return said(q.ID, "waiting", words.NotApprovedYet), nil
	case "allowed":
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
	return said(q.ID, q.State, words.Told(reason))
}

// told tells the asker a request decided in the same call, and records it.
func (s *Service) told(q *repository.Request) Reply {
	if _, err := s.reqs.Tell(q.ID, ""); err != nil {
		return fault("tell", err)
	}
	return said(q.ID, q.State, words.Told(q.Reason))
}

// settle is steps 9 to 12 on a new request, or on a waiting one that is
// locked: the budget, a live grant, the newest rule, or the owner. deviceID
// is where its resource lives; needs is what its action needs.
func (s *Service) settle(t *repository.RequestTx, q *repository.Request, deviceID, needs string) error {
	used := 0
	if needs == "question" {
		n, err := t.QuestionsUsed(q.AskerID, q.ResourceID, weekStart(s.now()))
		if err != nil {
			return err
		}
		if n >= s.budget {
			q.State, q.Reason, q.Basis = "denied", "budget", ""
			return t.Save(q)
		}
		used = n
	}
	allow := func(basis string, grantID, ruleID int64) error {
		q.State, q.Basis, q.GrantID, q.RuleID, q.DeviceID = "allowed", basis, grantID, ruleID, deviceID
		if needs == "question" {
			q.QuestionNo = used + 1
		}
		return t.Save(q)
	}

	// 10. A live grant lets it through, and no rule is read (decisions 1, 34).
	id, period, err := t.LiveGrant(q.AskerID, q.ResourceID, q.Action)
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
	failed, err := s.reqs.HandOff(q.ID)
	if err != nil {
		slog.Error("run hand-off", "request_id", q.ID, "err", err)
		return
	}
	if failed {
		s.Hub.Wake("request:" + q.ID)
		return
	}
	s.Hub.Wake("device:" + q.DeviceID)
}

// await is step 13: the hand-off, then the call waits for the outcome.
func (s *Service) await(ctx context.Context, q *repository.Request) Reply {
	if q.SentAt == nil {
		s.handOff(q)
	}
	sub := s.Hub.Subscribe("request:" + q.ID)
	defer s.Hub.Unsubscribe("request:"+q.ID, sub)
	deadline := time.Now().Add(s.runWait)
	for {
		cur, err := s.reqs.Get(q.ID)
		if err != nil {
			return fault("await", err)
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

// tell gives the asker the outcome of a request that ran, was denied or
// failed, and records that it was told (5.6): a result goes out once.
func (s *Service) tell(q *repository.Request) Reply {
	if q.State != "ran" {
		if _, err := s.reqs.Tell(q.ID, ""); err != nil {
			return fault("tell", err)
		}
		return said(q.ID, q.State, words.Told(q.Reason))
	}
	res := &wire.AskerResult{Kind: q.ResultKind}
	text := q.ResultText
	token := ""
	switch q.ResultKind {
	case "fields":
		if err := json.Unmarshal([]byte(q.ResultText), &res.Fields); err != nil {
			return fault("tell fields", err)
		}
	case "version":
		res.Name, text = q.ResultName, words.NewVersionSaved(q.ResultName)
	case "file":
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			return fault("tell file", err)
		}
		token = hex.EncodeToString(b)
		res.Name, res.URL = q.ResultName, s.baseURL+"/api/v1/results/"+token
		text = words.FileReady(q.ResultName, res.URL)
	default:
		res.Text = q.ResultText
	}
	hash := ""
	if token != "" {
		sum := sha256.Sum256([]byte(token))
		hash = hex.EncodeToString(sum[:])
	}
	expires, err := s.reqs.Tell(q.ID, hash)
	if err != nil {
		return fault("tell", err)
	}
	if q.ResultKind == "file" {
		if expires == nil { // the file waited longer than it is kept
			return said(q.ID, "failed", words.CouldNotComplete)
		}
		res.ExpiresAt = expires.Format(time.RFC3339)
	}
	return Reply{Text: text, Outcome: wire.RequestOutcome{RequestID: q.ID, State: "ran", Result: res}}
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
		used := 0
		if q.NeedsKind == "question" {
			if used, err = t.QuestionsUsed(q.AskerID, q.ResourceID, weekStart(s.now())); err != nil {
				return err
			}
			if used >= s.budget { // the grant stays; this question is past the budget
				q.State, q.Reason = "denied", "budget"
				return t.Save(q)
			}
			q.QuestionNo = used + 1
		}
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

// SettleWaiting runs steps 9 to 11 again on the waiting requests of a person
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
			return s.settle(t, q, q.ResourceDeviceID, q.NeedsKind)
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

// Sweep runs the janitor's sweeps once.
func (s *Service) Sweep() {
	done, err := s.reqs.Sweep()
	if err != nil {
		slog.Error("janitor", "err", err)
	}
	for name, n := range done {
		if n > 0 {
			slog.Info("janitor", "sweep", name, "count", n)
		}
	}
}
