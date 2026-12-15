// Pull-transport job claiming (docs/daemon.md §3.5): a laptop daemon
// behind NAT dials OUT instead of being dialed. It authenticates with its
// registration secret (X-Hop-User + X-Hop-Secret), parks on GET
// /api/v1/daemon/jobs?wait=50 until a queued hop exists, claims it (queued →
// dispatched, atomic in SQL), executes, and POSTs the result to
// /api/v1/daemon/jobs/{hop_id}/result. The payload is byte-identical to a
// push dispatch POST (docs/daemon.md §3), so the daemon feeds both transports
// through one handler. `hops` stays the durable queue: an offline-then-back
// daemon picks up pending work, and results dedup on the hop's terminal state.
// A job is only ever a request with a grant. A poll that sends asks=1 may get
// an ask instead: who asks for what, for the owner's notification, with no
// request in it.
package daemon

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/dispatch"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/user"
)

const (
	// jobSchemaVersion matches dispatch.Request — one wire contract.
	jobSchemaVersion = 1
	// maxJobWait caps ?wait= — how long one poll may park server-side. Kept
	// under polite proxy/read timeouts; the daemon just re-polls.
	maxJobWait = 50 * time.Second
	// jobRecheck is the parked poll's fallback re-check cadence; the notifier
	// wake covers the common case within milliseconds.
	jobRecheck = 2 * time.Second
)

// Sentinel errors; the handler maps them onto HTTP statuses.
var (
	ErrBadDaemonAuth = errors.New("unknown daemon or bad secret")                                                // 401
	ErrNotPull       = errors.New("this registration is push-transport — polling is for transport=pull daemons") // 400
	ErrNoSuchJob     = errors.New("no such hop for this receiver")                                               // 404
	ErrJobDone       = errors.New("this hop already has its result (results are one-use)")                       // 409
	ErrBadJobStatus  = errors.New(`status must be "ok", "declined", or "error"`)                                 // 400
)

// notifier wakes parked job polls when a hop is queued, or an ask filed, for
// their receiver. It only cuts latency, in process: correctness comes from
// the DB claim, which the fallback tick re-checks anyway.
type notifier struct {
	mu   sync.Mutex
	subs map[string]map[chan struct{}]struct{}
}

func newNotifier() *notifier {
	return &notifier{subs: make(map[string]map[chan struct{}]struct{})}
}

func (n *notifier) subscribe(userID string) chan struct{} {
	ch := make(chan struct{}, 1)
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.subs[userID] == nil {
		n.subs[userID] = make(map[chan struct{}]struct{})
	}
	n.subs[userID][ch] = struct{}{}
	return ch
}

func (n *notifier) unsubscribe(userID string, ch chan struct{}) {
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.subs[userID], ch)
	if len(n.subs[userID]) == 0 {
		delete(n.subs, userID)
	}
}

func (n *notifier) wake(userID string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for ch := range n.subs[userID] {
		select {
		case ch <- struct{}{}:
		default: // already signalled — the poll will re-check anyway
		}
	}
}

// Wake signals any parked poll for this receiver that a hop was just queued
// or an ask filed. Called by the MCP flow right after the row is written.
func (s *DaemonService) Wake(userID string) { s.notify.wake(userID) }

// Authenticate resolves a polling daemon from its owner username + the
// registration secret (constant-time compare against the decrypted stored
// value). An unknown user, a user with no receiver, a wrong secret and an
// agent registration all give ErrBadDaemonAuth, so the caller can't tell them
// apart. Agent registrations can't poll: their credential (inbound_token)
// belongs to the agent, not to hop. A lookup that fails on the server's side,
// such as with the database down, is returned as it is: a 500, after which
// the daemon polls again, where a 401 would stop it for good.
func (s *DaemonService) Authenticate(username, secret string) (*db.Daemon, error) {
	username = strings.TrimSpace(username)
	if username == "" || secret == "" {
		return nil, ErrBadDaemonAuth
	}
	uid, err := s.users.GetUserIDByUsername(username)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrBadDaemonAuth
	}
	if err != nil {
		return nil, fmt.Errorf("daemon.DaemonService.Authenticate: user: %w", err)
	}
	d, err := s.daemonRepo.GetDaemonByUserID(uid)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, ErrBadDaemonAuth
	}
	if err != nil {
		return nil, fmt.Errorf("daemon.DaemonService.Authenticate: daemon: %w", err)
	}
	if subtle.ConstantTimeCompare([]byte(d.Secret), []byte(secret)) != 1 {
		return nil, ErrBadDaemonAuth
	}
	if d.Kind != "daemon" {
		return nil, ErrBadDaemonAuth
	}
	return d, nil
}

// Owner returns the user the daemon belongs to.
func (s *DaemonService) Owner(d *db.Daemon) (*db.User, error) {
	return s.users.GetUserByID(d.UserID)
}

// NextJob parks up to wait for a queued hop addressed to this daemon's owner,
// claims it, and returns the dispatch payload. With asks, and no job waiting,
// it hands out the owner's next waiting ask instead, once. All nil = nothing
// arrived (HTTP 204). Every poll, empty or not, touches last_seen, which
// makes the dashboard's daemon dot an honest liveness heartbeat for pull
// transports.
func (s *DaemonService) NextJob(ctx context.Context, d *db.Daemon, wait time.Duration, asks bool) (*dispatch.Request, *repository.WaitingAsk, error) {
	if d.Transport != "pull" {
		return nil, nil, ErrNotPull
	}
	_ = s.daemonRepo.TouchLastSeen(d.UserID)
	if wait < 0 {
		wait = 0
	}
	if wait > maxJobWait {
		wait = maxJobWait
	}
	deadline := time.Now().Add(wait)
	wake := s.notify.subscribe(d.UserID)
	defer s.notify.unsubscribe(d.UserID, wake)

	for {
		hop, err := s.hops.ClaimNextQueued(d.UserID)
		if err == nil {
			job, err := s.buildJob(hop)
			return job, nil, err
		}
		if !errors.Is(err, repository.ErrNotFound) {
			return nil, nil, err
		}
		if asks {
			ask, err := s.requests.ClaimNextAsk(d.UserID)
			if err == nil {
				// The owner's card names the asker as the rules' sentences do: a
				// name that could pose as someone else goes out empty.
				ask.SenderName = user.DisplayName(ask.SenderName)
				return nil, ask, nil
			}
			if !errors.Is(err, repository.ErrNotFound) {
				return nil, nil, err
			}
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return nil, nil, nil
		}
		tick := jobRecheck
		if remaining < tick {
			tick = remaining
		}
		select {
		case <-ctx.Done():
			return nil, nil, nil
		case <-wake:
		case <-time.After(tick):
		}
		// A registration while this poll waited made a new secret, and the old
		// one stops working at once: this poll gets nothing more.
		// ponytail: a registration between this read and the next claim
		// still loses one job or ask to the old poll; closing that would need
		// the claim itself to check the secret.
		cur, err := s.daemonRepo.GetDaemonByUserID(d.UserID)
		if errors.Is(err, repository.ErrNotFound) {
			return nil, nil, ErrBadDaemonAuth
		}
		if err != nil {
			return nil, nil, fmt.Errorf("daemon.DaemonService.NextJob: daemon: %w", err)
		}
		if subtle.ConstantTimeCompare([]byte(cur.Secret), []byte(d.Secret)) != 1 {
			return nil, nil, ErrBadDaemonAuth
		}
	}
}

// buildJob renders a claimed hop as the wire payload — the same shape a push
// dispatch POSTs, so the daemon's existing /hop handler logic executes it.
// The message is the persisted cleaned instruction (falling back to the raw
// message for rows that predate the column).
func (s *DaemonService) buildJob(h *db.Hop) (*dispatch.Request, error) {
	sender, err := s.users.GetUserByID(h.FromUserID)
	if err != nil {
		return nil, fmt.Errorf("daemon.DaemonService.buildJob: sender lookup: %w", err)
	}
	msg := h.Message
	if h.Instruction != nil && *h.Instruction != "" {
		msg = *h.Instruction
	}
	var rt, action, toUserID string
	if h.ResourceType != nil {
		rt = *h.ResourceType
	}
	if h.Action != nil {
		action = *h.Action
	}
	if h.ToUserID != nil {
		toUserID = *h.ToUserID
	}
	return &dispatch.Request{
		SchemaVersion: jobSchemaVersion,
		HopID:         h.ID,
		From:          dispatch.From{UserID: h.FromUserID, Username: sender.Username},
		ToUserID:      toUserID,
		Scope:         dispatch.Scope{ResourceType: rt, Action: action},
		Message:       msg,
	}, nil
}

// CompleteJob records the daemon's result for a claimed hop. Same status
// vocabulary as a synchronous daemon reply (ok | declined | error); the
// atomic UPDATE dedups on terminal state, so a retried result is a 409 —
// never a double-apply.
func (s *DaemonService) CompleteJob(d *db.Daemon, hopID, status, responseText string, artifactCount int) error {
	var final db.HopStatus
	switch status {
	case "ok":
		final = db.HopStatusResponded
	case "declined":
		final = db.HopStatusDeclined
	case "error":
		final = db.HopStatusFailed
	default:
		return ErrBadJobStatus
	}

	if final == db.HopStatusFailed && strings.TrimSpace(responseText) == "" {
		responseText = db.NoErrorDetail
	}
	responseText = db.FitText(responseText)
	var respText, reason *string
	if final == db.HopStatusFailed {
		reason = &responseText
	} else {
		respText = &responseText
	}

	claimed, err := s.hops.CompleteQueued(hopID, d.UserID, final, respText, reason, artifactCount)
	if err != nil {
		return err
	}
	if claimed {
		_ = s.daemonRepo.TouchLastSeen(d.UserID)
		return nil
	}

	// Claim missed — diagnose for an honest status code without revealing
	// other users' hops.
	hop, err := s.hops.GetByID(hopID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ErrNoSuchJob
		}
		return err
	}
	if hop.ToUserID == nil || *hop.ToUserID != d.UserID {
		return ErrNoSuchJob
	}
	return ErrJobDone
}
