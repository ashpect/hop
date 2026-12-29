package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/wire"
	"github.com/conscience-ai/netlayer/internal/app/words"
)

// ErrAnswered is the answer for a request that is no longer waiting, or a
// run that already has its result.
var ErrAnswered = errors.New("repository: already answered")

// ErrTakenBack is the answer for a request the asker took back before the
// owner answered it. It is also ErrAnswered.
var ErrTakenBack = fmt.Errorf("repository: taken back: %w", ErrAnswered)

// ErrWithheld is the answer for a result that ran but is never handed to the
// asker: it was taken back, not picked up in time, or its connection was
// removed or its grant revoked.
var ErrWithheld = errors.New("repository: result withheld")

// Request is one row of the requests table (docs/internals.md, part 2).
// An empty string or a zero stands for NULL.
type Request struct {
	ID, AskerID, OwnerID, Agent string
	ResourceID                  string // "" when it named no live resource, or an action it does not have
	ResourceName, Action        string
	Inputs                      wire.Inputs
	SameKey                     string
	Period                      string // once | span | forever
	Seconds                     int64  // span only
	State, Reason, Basis        string
	RuleID, GrantID             int64
	DeviceID                    string
	QuestionNo                  int
	ResultKind, ResultText      string
	ResultName                  string
	MayHaveRun                  bool   // a custom run its device took: its call may have gone out
	Detail                      string // for the owner: the device's own reason for a failed run, or that an approved change is on its way (StillAsRead)
	Told                        bool   // insert with told_at set: the asker is told in the same call
	ToldAt, DecidedAt           *time.Time
	SentAt, DoneAt              *time.Time
	CreatedAt                   time.Time

	// Read with a request that is decided again, and never stored.
	ResourceDeviceID string // the device that holds its resource
	NeedsKind        string // what its action needs
	stored           bool
}

// Waiting is one request that waits on the owner, for the request card.
type Waiting struct {
	ID                           string
	Asker                        Person
	ResourceID, ResourceName     string
	DeviceID, DeviceName, Action string
	Inputs                       wire.Inputs
	Period                       string
	Seconds                      int64
	CreatedAt                    time.Time
}

// Item is one request of the activity log with what the log shows of it.
type Item struct {
	Request
	Asker, Owner Person
	DeviceName   string
	Grant        *GrantRef
	Rule         *RuleRef
}

// GrantRef is the grant a request ran under, or was made for it.
type GrantRef struct {
	ID             int64
	Period, MadeBy string
	EndsAt         *time.Time
	Live           bool
}

// RuleRef is the rule that answered a request.
type RuleRef struct {
	ID              int64
	Action, Access  string // Action "" is every action
	Sentence, Parts string // the card sentence and its parts as JSON
	CreatedAt       time.Time
}

// ActivityFilter picks items of the log (docs/internals.md, 3.9).
type ActivityFilter struct {
	Side          string // in | out | all
	PersonID      string
	ResourceID    string
	Basis, States []string
	Since, Before *time.Time
	ID            string
	Limit         int
}

// Run is a request handed to a device, as its result is checked.
type Run struct {
	ID, State, Action string
	Gives             wire.Gives
}

// Finished is what a device hands in for a run.
type Finished struct {
	Failed     string // "" for ran; unreachable, timeout or run when it did not run
	NoCall     bool   // failed: the device says that no call went out
	Detail     string // failed: the device's reason
	Kind       string // text | fields | version | file
	Text, Name string
	Data       []byte
}

// RequestRepository persists requests and result_files.
type RequestRepository interface {
	// CountLastDay counts the asker's requests over the last 24 hours.
	CountLastDay(askerID string) (int, error)
	// Same returns the newest request with this key that the asker was not
	// told the outcome of and that did not lapse, or ErrNotFound (5.6). An
	// ending nobody fetched joins it for 24 hours, but not that its device
	// could not be reached when nothing ran: the next send tries again.
	Same(askerID, ownerID, sameKey string) (*Request, error)
	Get(id string) (*Request, error)
	// Tx runs f in one transaction with the steps that decide a request.
	Tx(f func(t *RequestTx) error) error
	// HandOff fails an allowed request at once when its device cannot be
	// reached (part 2, "The run hand-off"), and says whether it did.
	HandOff(id string) (failed bool, err error)
	// Tell records that the asker was handed the ending, in one transaction
	// with the row locked. For a file, tokenHash is the SHA-256 of the
	// link's token, kept at the first hand-over, for an hour from it.
	// ErrWithheld for a result that ran and is never handed over.
	Tell(id, tokenHash string) (Handed, error)
	// TakeBack is the asker's take back (tasks/cancel), by the row's state:
	// it ends a request that waits or is allowed, and closes an ending the
	// asker was not handed. device is the device to wake: the one running it.
	TakeBack(id string) (device string, err error)
	// RunStates is the state of each of these requests sent to this device;
	// an id the device was not sent is left out.
	RunStates(deviceID string, ids []string) (map[string]string, error)
	// WaitingFor lists the ids of the waiting requests of a person on a
	// resource's action, or on every action for "", oldest first.
	WaitingFor(askerID, resourceID, action string) ([]string, error)
	// Waiting lists the requests that wait on the owner, newest first.
	Waiting(ownerID string) ([]*Waiting, error)
	Activity(userID string, f ActivityFilter) ([]*Item, error)
	// Claim hands a device its allowed requests that were not sent, oldest
	// first, at most max, and marks them sent. Each is handed out once.
	Claim(deviceID string, max int) ([]wire.Run, error)
	// RunOn returns a request sent to this device, or ErrNotFound.
	RunOn(deviceID, id string) (*Run, error)
	// Finish stores a run's result. ErrAnswered when it already has one.
	Finish(id string, f Finished) error
	// Download returns a read's file for an unexpired token, or ErrNotFound.
	Download(tokenHash string) (name string, data []byte, err error)
	// Sweep runs the janitor's sweeps (part 2) and counts what each did.
	// deviceGone runs the sweep of runs whose device was not seen for 60
	// seconds.
	Sweep(deviceGone bool) (map[string]int64, error)
}

// Handed is what Tell found.
type Handed struct {
	At     time.Time // when the asker was first handed the ending
	NoFile bool      // a read's first hand-over found no file kept
}

type requestRepository struct {
	conn *sql.DB
}

func NewRequestRepository(database *db.DB) RequestRepository {
	return &requestRepository{conn: database.Conn()}
}

func (r *requestRepository) CountLastDay(askerID string) (int, error) {
	var n int
	err := r.conn.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM requests WHERE asker_id = ? AND created_at > NOW() - INTERVAL 24 HOUR;`, askerID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("repository.RequestRepository.CountLastDay: %w", err)
	}
	return n, nil
}

// requestColumns is the row shape scanRequest reads, on the alias r.
const requestColumns = `r.id, r.asker_id, r.owner_id, r.agent, COALESCE(r.resource_id, ''), r.resource_name, r.action,
	r.inputs, r.same_key, r.period, COALESCE(r.period_seconds, 0), r.state, COALESCE(r.reason, ''), COALESCE(r.basis, ''),
	COALESCE(r.rule_id, 0), COALESCE(r.grant_id, 0), COALESCE(r.device_id, ''), COALESCE(r.question_no, 0),
	COALESCE(r.result_kind, ''), COALESCE(r.result_text, ''), COALESCE(r.result_name, ''),
	UNIX_TIMESTAMP(r.told_at), UNIX_TIMESTAMP(r.created_at), UNIX_TIMESTAMP(r.decided_at),
	UNIX_TIMESTAMP(r.sent_at), UNIX_TIMESTAMP(r.done_at), r.may_have_run, COALESCE(r.detail, '')`

func scanRequest(s scanner, extra ...any) (*Request, error) {
	var q Request
	var inputs string
	var told, decided, sent, done sql.NullInt64
	var created int64
	dest := []any{&q.ID, &q.AskerID, &q.OwnerID, &q.Agent, &q.ResourceID, &q.ResourceName, &q.Action,
		&inputs, &q.SameKey, &q.Period, &q.Seconds, &q.State, &q.Reason, &q.Basis,
		&q.RuleID, &q.GrantID, &q.DeviceID, &q.QuestionNo,
		&q.ResultKind, &q.ResultText, &q.ResultName,
		&told, &created, &decided, &sent, &done, &q.MayHaveRun, &q.Detail}
	if err := s.Scan(append(dest, extra...)...); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(inputs), &q.Inputs); err != nil {
		return nil, fmt.Errorf("inputs of %s: %w", q.ID, err)
	}
	q.ToldAt, q.DecidedAt, q.SentAt, q.DoneAt = unixTime(told), unixTime(decided), unixTime(sent), unixTime(done)
	q.CreatedAt, q.stored = fromUnix(created), true
	return &q, nil
}

func (r *requestRepository) Same(askerID, ownerID, sameKey string) (*Request, error) {
	q, err := scanRequest(r.conn.QueryRowContext(context.Background(),
		`SELECT `+requestColumns+` FROM requests r
		 WHERE r.asker_id = ? AND r.owner_id = ? AND r.same_key = ? AND r.told_at IS NULL AND r.state <> 'lapsed'
		   AND NOT (r.state = 'failed' AND r.reason = 'unreachable' AND r.sent_at IS NULL)
		   AND (r.state IN ('waiting', 'allowed', 'ran') OR COALESCE(r.done_at, r.decided_at, r.created_at) > NOW() - INTERVAL 24 HOUR)
		 ORDER BY r.created_at DESC, r.id DESC LIMIT 1;`, askerID, ownerID, sameKey))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repository.RequestRepository.Same: %w", err)
	}
	return q, nil
}

func (r *requestRepository) Get(id string) (*Request, error) {
	q, err := scanRequest(r.conn.QueryRowContext(context.Background(),
		`SELECT `+requestColumns+` FROM requests r WHERE r.id = ?;`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repository.RequestRepository.Get: %w", err)
	}
	return q, nil
}

// RequestTx is one transaction that decides a request.
type RequestTx struct {
	ctx context.Context
	tx  *sql.Tx
}

func (r *requestRepository) Tx(f func(t *RequestTx) error) error {
	return inTx(r.conn, "repository.RequestRepository.Tx", func(ctx context.Context, tx *sql.Tx) error {
		return f(&RequestTx{ctx: ctx, tx: tx})
	})
}

// StillAsRead is whether a request for an action may still run as x was read:
// x is live, it runs the same definition, and the owner approved no change that
// its device has not registered yet and that makes another call of the action,
// or drops it. For such a change detail says so to the owner. It waits for a
// registration (Sync) or an approval (Decide) that goes on and holds back the
// next one, so it comes first in its transaction: the grants and rules read
// after it are then those they left.
func (t *RequestTx) StillAsRead(x *Resource, action string) (same bool, detail string, err error) {
	var next string
	if err := t.tx.QueryRowContext(t.ctx,
		`SELECT gone_at IS NULL AND COALESCE(proposal_id, '') = ?, COALESCE(next_proposal, '') FROM resources WHERE id = ? FOR SHARE;`,
		x.ProposalID, x.ID).Scan(&same, &next); err != nil {
		return false, "", fmt.Errorf("lock resource: %w", err)
	}
	if !same || next == "" {
		return same, "", nil
	}
	stays, err := callsThatStay(t.ctx, t.tx, x.DeviceID, x.Key, x.ProposalID, next)
	if err != nil || slices.Contains(stays, action) {
		return err == nil, "", err
	}
	return false, words.NotTakenYet(x.DeviceName), nil
}

// Connected is whether the two are connected. A removal that goes on is waited
// for, and the next one waits until this transaction ends, and then finds what
// it saved.
func (t *RequestTx) Connected(a, b string) (bool, error) {
	ok, err := areConnected(t.ctx, t.tx, a, b, "FOR SHARE")
	if err != nil {
		return false, fmt.Errorf("lock connection: %w", err)
	}
	return ok, nil
}

// LiveGrant is the live grant that lets q through: its id and period, or
// ErrNotFound. A once grant whose run came back serves only the request it
// was given for, sent again: the owner allowed those values and no others. The
// grant's row says which resource, whatever it is called by now, so only the
// inputs are compared, byte for byte, as Save writes them.
func (t *RequestTx) LiveGrant(q *Request) (int64, string, error) {
	inputs, err := json.Marshal(q.Inputs)
	if err != nil {
		return 0, "", err
	}
	return liveGrant(t.ctx, t.tx, q.AskerID, q.ResourceID, q.Action,
		` AND (g.period <> 'once' OR EXISTS (SELECT 1 FROM requests q WHERE q.id = g.request_id AND CAST(q.inputs AS BINARY) = CAST(? AS BINARY)))`, string(inputs))
}

// UseOnce takes the one run of a once grant; false when it is gone.
func (t *RequestTx) UseOnce(grantID int64) (bool, error) { return useOnce(t.ctx, t.tx, grantID) }

// MakeGrant makes a grant, or for one with a time returns the live one of the
// same person, resource and action.
func (t *RequestTx) MakeGrant(g NewGrant) (int64, string, error) { return makeGrant(t.ctx, t.tx, g) }

// QuestionsUsed counts the asker's questions on a resource since a moment
// (part 2, "The question budget").
func (t *RequestTx) QuestionsUsed(askerID, resourceID string, since time.Time) (int, error) {
	var n int
	err := t.tx.QueryRowContext(t.ctx,
		`SELECT COUNT(*) FROM requests WHERE asker_id = ? AND resource_id = ? AND question_no IS NOT NULL
		   AND created_at >= FROM_UNIXTIME(?);`, askerID, resourceID, since.Unix()).Scan(&n)
	return n, err
}

// WaitingFrom counts the asker's requests that wait on an owner.
func (t *RequestTx) WaitingFrom(askerID, ownerID string) (int, error) {
	var n int
	err := t.tx.QueryRowContext(t.ctx,
		`SELECT COUNT(*) FROM requests WHERE owner_id = ? AND asker_id = ? AND state = 'waiting';`, ownerID, askerID).Scan(&n)
	return n, err
}

// RuleAnswer is the newest active rule that covers now, or ErrNotFound.
func (t *RequestTx) RuleAnswer(ownerID, senderID, resourceID, action string) (*RuleAnswer, error) {
	return ruleAnswer(t.ctx, t.tx, ownerID, senderID, resourceID, action)
}

// RuleSpans is one person's active rules on one resource that have not ended.
func (t *RequestTx) RuleSpans(ownerID, senderID, resourceID string) ([]*RuleWithNames, error) {
	return ruleSpans(t.ctx, t.tx, ownerID, senderID, resourceID)
}

// LockWaiting reads a request of the owner that waits, locking it, with its
// resource's device and what its action needs. ErrNotFound when there is no
// such request of the owner; ErrAnswered when it no longer waits, and
// ErrTakenBack when the asker took it back.
func (t *RequestTx) LockWaiting(ownerID, id string) (*Request, error) {
	var deviceID, needsKind string
	q, err := scanRequest(t.tx.QueryRowContext(t.ctx,
		`SELECT `+requestColumns+`, COALESCE(x.device_id, ''), COALESCE(JSON_UNQUOTE(JSON_EXTRACT(a.needs, '$.kind')), '')
		 FROM requests r LEFT JOIN resources x ON x.id = r.resource_id
		 LEFT JOIN actions a ON a.resource_id = r.resource_id AND a.name = r.action
		 WHERE r.id = ? AND r.owner_id = ? FOR UPDATE OF r;`, id, ownerID), &deviceID, &needsKind)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("lock request: %w", err)
	}
	switch {
	case q.State != "waiting" && q.Reason == "taken_back":
		return nil, ErrTakenBack
	case q.State != "waiting":
		return nil, ErrAnswered
	}
	q.ResourceDeviceID, q.NeedsKind = deviceID, needsKind
	return q, nil
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullInt[T int | int64](n T) any {
	if n == 0 {
		return nil
	}
	return n
}

// Save inserts a new request, or writes the decision of one that waited. A
// request that is no longer waiting is not changed: ErrAnswered.
func (t *RequestTx) Save(q *Request) error {
	inputs, err := json.Marshal(q.Inputs)
	if err != nil {
		return err
	}
	if !q.stored {
		var seconds any
		if q.Period == "span" {
			seconds = q.Seconds
		}
		_, err := t.tx.ExecContext(t.ctx,
			`INSERT INTO requests (id, asker_id, owner_id, agent, resource_id, resource_name, action, inputs, same_key,
			                       period, period_seconds, state, reason, basis, rule_id, grant_id, device_id, question_no,
			                       detail, told_at, decided_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, IF(?, NOW(), NULL), IF(? = 'waiting', NULL, NOW()));`,
			q.ID, q.AskerID, q.OwnerID, q.Agent, nullStr(q.ResourceID), q.ResourceName, q.Action, string(inputs), q.SameKey,
			q.Period, seconds, q.State, nullStr(q.Reason), nullStr(q.Basis), nullInt(q.RuleID), nullInt(q.GrantID),
			nullStr(q.DeviceID), nullInt(q.QuestionNo), nullStr(q.Detail), q.Told, q.State)
		if err != nil {
			return fmt.Errorf("save request: %w", err)
		}
		q.stored = true
		return nil
	}
	if q.State == "waiting" {
		return nil
	}
	res, err := t.tx.ExecContext(t.ctx,
		`UPDATE requests SET state = ?, reason = ?, basis = ?, rule_id = ?, grant_id = ?, device_id = ?, question_no = ?,
		        decided_at = NOW()
		 WHERE id = ? AND state = 'waiting';`,
		q.State, nullStr(q.Reason), nullStr(q.Basis), nullInt(q.RuleID), nullInt(q.GrantID), nullStr(q.DeviceID),
		nullInt(q.QuestionNo), q.ID)
	if err := oneRow("save request", res, err); err != nil {
		if errors.Is(err, ErrNotFound) {
			return ErrAnswered
		}
		return err
	}
	return nil
}

func (r *requestRepository) HandOff(id string) (bool, error) {
	ctx := context.Background()
	res, err := r.conn.ExecContext(ctx,
		`UPDATE requests r LEFT JOIN grants g ON g.id = r.grant_id AND g.period = 'once'
		 SET r.state = 'failed', r.reason = 'unreachable', r.done_at = NOW(), r.question_no = NULL, g.used_at = NULL
		 WHERE r.id = ? AND r.state = 'allowed' AND r.sent_at IS NULL
		   AND NOT EXISTS (SELECT 1 FROM devices d WHERE d.id = r.device_id AND `+reachable+`);`, id)
	if err != nil {
		return false, fmt.Errorf("repository.RequestRepository.HandOff: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// Tell locks the row first, so a take back or the fetch limit that lands in
// the same moment either waits and finds it handed over, or wins (3.5).
func (r *requestRepository) Tell(id, tokenHash string) (Handed, error) {
	var h Handed
	err := inTx(r.conn, "repository.RequestRepository.Tell", func(ctx context.Context, tx *sql.Tx) error {
		h = Handed{}
		var state, reason string
		var first bool
		err := tx.QueryRowContext(ctx, `SELECT state, COALESCE(reason, ''), told_at IS NULL FROM requests WHERE id = ? FOR UPDATE;`, id).
			Scan(&state, &reason, &first)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("repository.RequestRepository.Tell: %w", err)
		}
		if state == "ran" && reason != "" {
			return ErrWithheld
		}
		if _, err := tx.ExecContext(ctx, `UPDATE requests SET told_at = NOW() WHERE id = ? AND told_at IS NULL;`, id); err != nil {
			return fmt.Errorf("repository.RequestRepository.Tell: %w", err)
		}
		if tokenHash != "" {
			res, err := tx.ExecContext(ctx,
				`UPDATE result_files f JOIN requests r ON r.id = f.request_id
				 SET f.token_hash = ?, f.expires_at = r.told_at + INTERVAL 1 HOUR
				 WHERE f.request_id = ? AND f.token_hash IS NULL AND f.expires_at > NOW();`, tokenHash, id)
			if err != nil {
				return fmt.Errorf("repository.RequestRepository.Tell: file: %w", err)
			}
			n, err := res.RowsAffected()
			if err != nil {
				return fmt.Errorf("repository.RequestRepository.Tell: file: %w", err)
			}
			h.NoFile = first && n == 0
		}
		var at int64
		if err := tx.QueryRowContext(ctx, `SELECT UNIX_TIMESTAMP(told_at) FROM requests WHERE id = ?;`, id).Scan(&at); err != nil {
			return fmt.Errorf("repository.RequestRepository.Tell: %w", err)
		}
		h.At = fromUnix(at)
		return nil
	})
	return h, err
}

func (r *requestRepository) TakeBack(id string) (string, error) {
	device := ""
	err := inTx(r.conn, "repository.RequestRepository.TakeBack", func(ctx context.Context, tx *sql.Tx) error {
		device = ""
		var state, deviceID string
		var told, sent bool
		err := tx.QueryRowContext(ctx,
			`SELECT state, COALESCE(device_id, ''), told_at IS NOT NULL, sent_at IS NOT NULL FROM requests WHERE id = ? FOR UPDATE;`, id).
			Scan(&state, &deviceID, &told, &sent)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("repository.RequestRepository.TakeBack: %w", err)
		}
		var steps []string
		switch {
		case state == "waiting":
			steps = []string{`UPDATE requests SET state = 'failed', reason = 'taken_back', decided_at = NOW(), done_at = NOW(), told_at = NOW()
				WHERE id = ? AND state = 'waiting';`}
		case state == "allowed":
			steps = []string{`UPDATE requests r LEFT JOIN grants g ON g.id = r.grant_id AND g.period = 'once' AND NOT r.may_have_run
				SET r.state = 'failed', r.reason = 'taken_back', r.done_at = NOW(), r.told_at = NOW(),
				    r.question_no = IF(r.sent_at IS NULL, NULL, r.question_no), g.used_at = NULL
				WHERE r.id = ? AND r.state = 'allowed';`}
			if sent {
				device = deviceID
			}
		case state == "ran" && !told:
			// The result stays for the owner's Activity; the asker never gets it.
			steps = []string{`UPDATE requests r LEFT JOIN grants g ON g.id = r.grant_id AND g.period = 'once' AND r.result_kind <> 'version' AND NOT r.may_have_run
				SET r.reason = 'taken_back', r.told_at = NOW(), g.used_at = NULL
				WHERE r.id = ? AND r.state = 'ran' AND r.told_at IS NULL;`,
				`DELETE FROM result_files WHERE request_id = ?;`}
		case (state == "denied" || state == "failed") && !told:
			// The ending stands; the same request sent after it is a new one.
			steps = []string{`UPDATE requests SET told_at = NOW() WHERE id = ? AND state IN ('denied', 'failed') AND told_at IS NULL;`}
		}
		for _, q := range steps {
			if _, err := tx.ExecContext(ctx, q, id); err != nil {
				return fmt.Errorf("repository.RequestRepository.TakeBack: %w", err)
			}
		}
		return nil
	})
	return device, err
}

func (r *requestRepository) RunStates(deviceID string, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.conn.QueryContext(context.Background(),
		`SELECT id, state FROM requests WHERE device_id = ? AND sent_at IS NOT NULL AND id IN (`+placeholders(len(ids))+`);`,
		append([]any{deviceID}, anys(ids)...)...)
	if err != nil {
		return nil, fmt.Errorf("repository.RequestRepository.RunStates: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, state string
		if err := rows.Scan(&id, &state); err != nil {
			return nil, fmt.Errorf("repository.RequestRepository.RunStates: %w", err)
		}
		out[id] = state
	}
	return out, rows.Err()
}

func (r *requestRepository) WaitingFor(askerID, resourceID, action string) ([]string, error) {
	rows, err := r.conn.QueryContext(context.Background(),
		`SELECT id FROM requests WHERE asker_id = ? AND resource_id = ? AND (? = '' OR action = ?) AND state = 'waiting'
		 ORDER BY created_at, id;`, askerID, resourceID, action, action)
	if err != nil {
		return nil, fmt.Errorf("repository.RequestRepository.WaitingFor: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (r *requestRepository) Waiting(ownerID string) ([]*Waiting, error) {
	rows, err := r.conn.QueryContext(context.Background(),
		`SELECT r.id, u.username, u.name, x.id, x.name, d.id, d.name, r.action, r.inputs, r.period,
		        COALESCE(r.period_seconds, 0), UNIX_TIMESTAMP(r.created_at)
		 FROM requests r JOIN users u ON u.id = r.asker_id
		 JOIN resources x ON x.id = r.resource_id JOIN devices d ON d.id = x.device_id
		 WHERE r.owner_id = ? AND r.state = 'waiting' AND r.asker_id <> r.owner_id
		 ORDER BY r.created_at DESC, r.id DESC;`, ownerID)
	if err != nil {
		return nil, fmt.Errorf("repository.RequestRepository.Waiting: %w", err)
	}
	defer rows.Close()
	out := []*Waiting{}
	for rows.Next() {
		var w Waiting
		var inputs string
		var created int64
		if err := rows.Scan(&w.ID, &w.Asker.Username, &w.Asker.Name, &w.ResourceID, &w.ResourceName,
			&w.DeviceID, &w.DeviceName, &w.Action, &inputs, &w.Period, &w.Seconds, &created); err != nil {
			return nil, fmt.Errorf("repository.RequestRepository.Waiting: %w", err)
		}
		if err := json.Unmarshal([]byte(inputs), &w.Inputs); err != nil {
			return nil, fmt.Errorf("repository.RequestRepository.Waiting: %w", err)
		}
		w.CreatedAt = fromUnix(created)
		out = append(out, &w)
	}
	return out, rows.Err()
}

func (r *requestRepository) Activity(userID string, f ActivityFilter) ([]*Item, error) {
	in := `(r.owner_id = ? AND r.asker_id <> ? AND (r.reason IS NULL OR r.reason <> 'not_connected'))`
	out := `(r.asker_id = ?)`
	var where string
	var args []any
	switch f.Side {
	case "out":
		where, args = out, []any{userID}
		if f.PersonID != "" {
			where += ` AND r.owner_id = ?`
			args = append(args, f.PersonID)
		}
	case "all":
		where, args = `(`+in+` OR `+out+`)`, []any{userID, userID, userID}
		if f.PersonID != "" {
			where += ` AND ((r.owner_id = ? AND r.asker_id = ?) OR (r.asker_id = ? AND r.owner_id = ?))`
			args = append(args, userID, f.PersonID, userID, f.PersonID)
		}
	default:
		where, args = in, []any{userID, userID}
		if f.PersonID != "" {
			where += ` AND r.asker_id = ?`
			args = append(args, f.PersonID)
		}
	}
	if f.ResourceID != "" {
		where += ` AND r.resource_id = ? AND r.owner_id = ?`
		args = append(args, f.ResourceID, userID)
	}
	if len(f.Basis) > 0 {
		where += ` AND r.basis IN (` + placeholders(len(f.Basis)) + `)`
		args = append(args, anys(f.Basis)...)
	}
	if len(f.States) > 0 {
		where += ` AND r.state IN (` + placeholders(len(f.States)) + `)`
		args = append(args, anys(f.States)...)
	}
	if f.Since != nil {
		where += ` AND r.created_at >= FROM_UNIXTIME(?)`
		args = append(args, f.Since.Unix())
	}
	if f.Before != nil {
		where += ` AND r.created_at < FROM_UNIXTIME(?)`
		args = append(args, f.Before.Unix())
	}
	if f.ID != "" {
		where += ` AND r.id = ?`
		args = append(args, f.ID)
	}
	// The name: the owner's spelling for the owner, and what the asker sent
	// for the asker, so a refused request does not tell which names exist
	// (decision 30).
	args = append([]any{userID}, args...)
	rows, err := r.conn.QueryContext(context.Background(),
		`SELECT `+requestColumns+`, au.username, au.name, ou.username, ou.name,
		        IF(r.owner_id = ?, COALESCE(x.name, r.resource_name), r.resource_name), COALESCE(d.name, ''),
		        COALESCE(g.id, 0), COALESCE(g.period, ''), COALESCE(g.made_by, ''), UNIX_TIMESTAMP(g.ends_at), COALESCE(`+live+`, 0),
		        COALESCE(ru.id, 0), COALESCE(ru.action, ''), COALESCE(ru.access, ''), COALESCE(ru.card_sentence, ''),
		        COALESCE(ru.card_parts, '[]'), COALESCE(UNIX_TIMESTAMP(ru.created_at), 0)
		 FROM requests r JOIN users au ON au.id = r.asker_id JOIN users ou ON ou.id = r.owner_id
		 LEFT JOIN resources x ON x.id = r.resource_id
		 LEFT JOIN devices d ON d.id = r.device_id
		 LEFT JOIN grants g ON g.id = r.grant_id
		 LEFT JOIN rules ru ON ru.id = r.rule_id
		 WHERE `+where+`
		 ORDER BY r.created_at DESC, r.id DESC LIMIT ?;`, append(args, f.Limit)...)
	if err != nil {
		return nil, fmt.Errorf("repository.RequestRepository.Activity: %w", err)
	}
	defer rows.Close()
	items := []*Item{}
	for rows.Next() {
		var it Item
		var g GrantRef
		var gEnds sql.NullInt64
		var ru RuleRef
		var ruCreated int64
		var resourceName string
		q, err := scanRequest(rows, &it.Asker.Username, &it.Asker.Name, &it.Owner.Username, &it.Owner.Name,
			&resourceName, &it.DeviceName,
			&g.ID, &g.Period, &g.MadeBy, &gEnds, &g.Live,
			&ru.ID, &ru.Action, &ru.Access, &ru.Sentence, &ru.Parts, &ruCreated)
		if err != nil {
			return nil, fmt.Errorf("repository.RequestRepository.Activity: %w", err)
		}
		it.Request = *q
		it.ResourceName = resourceName
		if g.ID != 0 {
			g.EndsAt = unixTime(gEnds)
			it.Grant = &g
		}
		if ru.ID != 0 {
			ru.CreatedAt = fromUnix(ruCreated)
			it.Rule = &ru
		}
		items = append(items, &it)
	}
	return items, rows.Err()
}

func (r *requestRepository) Claim(deviceID string, max int) ([]wire.Run, error) {
	runs := []wire.Run{}
	if max <= 0 {
		return runs, nil
	}
	err := inTx(r.conn, "repository.RequestRepository.Claim", func(ctx context.Context, tx *sql.Tx) error {
		runs = []wire.Run{}
		rows, err := tx.QueryContext(ctx,
			`SELECT r.id FROM requests r WHERE r.device_id = ? AND r.state = 'allowed' AND r.sent_at IS NULL
			 ORDER BY r.decided_at, r.created_at, r.id LIMIT ? FOR UPDATE SKIP LOCKED;`, deviceID, max)
		if err != nil {
			return fmt.Errorf("repository.RequestRepository.Claim: %w", err)
		}
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if len(ids) == 0 {
			return rows.Err()
		}
		in := `IN (` + placeholders(len(ids)) + `)`
		if _, err := tx.ExecContext(ctx, `UPDATE requests SET sent_at = NOW() WHERE id `+in+`;`, anys(ids)...); err != nil {
			return fmt.Errorf("repository.RequestRepository.Claim: %w", err)
		}
		rows, err = tx.QueryContext(ctx,
			`SELECT r.id, x.client_key, x.name, x.kind, IF(x.kind = 'custom', COALESCE(x.proposal_id, ''), ''), a.name, a.needs, a.gives, a.is_on, r.inputs,
			        UNIX_TIMESTAMP(r.sent_at) + 150
			 FROM requests r JOIN resources x ON x.id = r.resource_id
			 JOIN actions a ON a.resource_id = r.resource_id AND a.name = r.action
			 WHERE r.id `+in+` ORDER BY r.decided_at, r.created_at, r.id;`, anys(ids)...)
		if err != nil {
			return fmt.Errorf("repository.RequestRepository.Claim: %w", err)
		}
		defer rows.Close()
		custom := map[string]string{} // what each custom run gives, by request id
		for rows.Next() {
			var run wire.Run
			var needs, gives, inputs string
			var deadline int64
			if err := rows.Scan(&run.RequestID, &run.Resource.Key, &run.Resource.Name, &run.Resource.Kind, &run.Resource.Proposal,
				&run.Action.Name, &needs, &gives, &run.Action.On, &inputs, &deadline); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(needs), &run.Action.Needs); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(gives), &run.Action.Gives); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(inputs), &run.Inputs); err != nil {
				return err
			}
			run.Deadline = fromUnix(deadline).Format(time.RFC3339)
			if run.Resource.Kind == "custom" {
				custom[run.RequestID] = gives
			}
			runs = append(runs, run)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		// From now on its call may go out, and its result is checked against
		// what the action gives now, not after a change.
		for id, gives := range custom {
			if _, err := tx.ExecContext(ctx, `UPDATE requests SET may_have_run = 1, gives = ? WHERE id = ?;`, gives, id); err != nil {
				return fmt.Errorf("repository.RequestRepository.Claim: %w", err)
			}
		}
		return nil
	})
	return runs, err
}

func (r *requestRepository) RunOn(deviceID, id string) (*Run, error) {
	var run Run
	var gives string
	err := r.conn.QueryRowContext(context.Background(),
		`SELECT r.id, r.state, r.action, COALESCE(r.gives, a.gives, '{}') FROM requests r
		 LEFT JOIN actions a ON a.resource_id = r.resource_id AND a.name = r.action
		 WHERE r.id = ? AND r.device_id = ? AND r.sent_at IS NOT NULL;`, id, deviceID).Scan(&run.ID, &run.State, &run.Action, &gives)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repository.RequestRepository.RunOn: %w", err)
	}
	if err := json.Unmarshal([]byte(gives), &run.Gives); err != nil {
		return nil, fmt.Errorf("repository.RequestRepository.RunOn: %w", err)
	}
	return &run, nil
}

func (r *requestRepository) Finish(id string, f Finished) error {
	return inTx(r.conn, "repository.RequestRepository.Finish", func(ctx context.Context, tx *sql.Tx) error {
		var res sql.Result
		var err error
		switch {
		case f.Failed == "unreachable":
			// Halted on the device: nothing ran, so the row is as when it was
			// never sent (Same).
			res, err = tx.ExecContext(ctx,
				`UPDATE requests r LEFT JOIN grants g ON g.id = r.grant_id AND g.period = 'once'
				 SET r.state = 'failed', r.reason = 'unreachable', r.detail = ?, r.done_at = NOW(), r.sent_at = NULL,
				     r.question_no = NULL, r.may_have_run = 0, g.used_at = NULL
				 WHERE r.id = ? AND r.state = 'allowed';`, nullStr(f.Detail), id)
		case f.Failed != "":
			// Nothing went back and nothing was saved: a once grant gets its run
			// back, unless a call may have gone out. A question counts, since the
			// device took it.
			res, err = tx.ExecContext(ctx,
				`UPDATE requests r LEFT JOIN grants g ON g.id = r.grant_id AND g.period = 'once' AND (? OR NOT r.may_have_run)
				 SET r.state = 'failed', r.reason = ?, r.detail = ?, r.done_at = NOW(), r.may_have_run = r.may_have_run AND NOT ?, g.used_at = NULL
				 WHERE r.id = ? AND r.state = 'allowed';`, f.NoCall, f.Failed, nullStr(f.Detail), f.NoCall, id)
		default:
			res, err = tx.ExecContext(ctx,
				`UPDATE requests SET state = 'ran', result_kind = ?, result_text = ?, result_name = ?, done_at = NOW()
				 WHERE id = ? AND state = 'allowed';`, f.Kind, nullStr(db.FitText(f.Text)), nullStr(f.Name), id)
		}
		if err := oneRow("repository.RequestRepository.Finish", res, err); err != nil {
			if errors.Is(err, ErrNotFound) {
				return ErrAnswered
			}
			return err
		}
		if f.Failed == "" && f.Kind == "file" {
			// Kept an hour past the fetch limit, so a first fetch before that
			// sweep always finds the file; the sweep deletes it at 24 hours.
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO result_files (request_id, name, data, expires_at) VALUES (?, ?, ?, NOW() + INTERVAL 25 HOUR);`,
				id, f.Name, f.Data); err != nil {
				return fmt.Errorf("repository.RequestRepository.Finish: file: %w", err)
			}
		}
		return nil
	})
}

func (r *requestRepository) Download(tokenHash string) (string, []byte, error) {
	var name string
	var data []byte
	err := r.conn.QueryRowContext(context.Background(),
		`SELECT name, data FROM result_files WHERE token_hash = ? AND expires_at > NOW();`, tokenHash).Scan(&name, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, ErrNotFound
	}
	if err != nil {
		return "", nil, fmt.Errorf("repository.RequestRepository.Download: %w", err)
	}
	return name, data, nil
}

func (r *requestRepository) Sweep(deviceGone bool) (map[string]int64, error) {
	ctx := context.Background()
	done := map[string]int64{}
	sweeps := []struct{ name, sql string }{
		{"lapsed", `UPDATE requests SET state = 'lapsed', decided_at = NOW()
			WHERE state = 'waiting' AND created_at < NOW() - INTERVAL 24 HOUR;`},
		{"unreachable", `UPDATE requests r LEFT JOIN grants g ON g.id = r.grant_id AND g.period = 'once'
			SET r.state = 'failed', r.reason = 'unreachable', r.done_at = NOW(), r.question_no = NULL, g.used_at = NULL
			WHERE r.state = 'allowed' AND r.sent_at IS NULL
			  AND (NOT EXISTS (SELECT 1 FROM devices d WHERE d.id = r.device_id AND ` + reachable + `)
			       OR r.decided_at < NOW() - INTERVAL 10 MINUTE);`},
		// Not reachable: Answer requests off does not stop a run already taken.
		{"device gone", `UPDATE requests r LEFT JOIN grants g ON g.id = r.grant_id AND g.period = 'once'
			SET r.state = 'failed', r.reason = 'unreachable', r.done_at = NOW(), g.used_at = NULL
			WHERE r.state = 'allowed' AND r.sent_at IS NOT NULL AND NOT r.may_have_run
			  AND NOT EXISTS (SELECT 1 FROM devices d WHERE d.id = r.device_id
			                  AND d.last_seen IS NOT NULL AND d.last_seen > NOW() - INTERVAL 60 SECOND);`},
		{"run time", `UPDATE requests r LEFT JOIN grants g ON g.id = r.grant_id AND g.period = 'once' AND NOT r.may_have_run
			SET r.state = 'failed', r.reason = 'timeout', r.done_at = NOW(), g.used_at = NULL
			WHERE r.state = 'allowed' AND r.sent_at < NOW() - INTERVAL 150 SECOND;`},
		{"fetch limit", `UPDATE requests r LEFT JOIN grants g ON g.id = r.grant_id AND g.period = 'once' AND r.result_kind <> 'version' AND NOT r.may_have_run
			SET r.reason = 'not_delivered', r.told_at = NOW(), g.used_at = NULL
			WHERE r.state = 'ran' AND r.told_at IS NULL AND r.done_at < NOW() - INTERVAL 24 HOUR;`},
		// Also of a run that went on after a removed connection or a Revoke.
		{"fetch limit files", `DELETE f FROM result_files f JOIN requests r ON r.id = f.request_id
			WHERE r.state = 'ran' AND r.reason IS NOT NULL;`},
		{"files", `DELETE FROM result_files WHERE expires_at < NOW();`},
		// Not at once: for a while its page still says that it has ended.
		{"sign ins", `DELETE FROM oauth_requests WHERE expires_at < NOW() - INTERVAL 1 HOUR;`},
		{"device sign ins", `DELETE FROM device_codes WHERE expires_at < NOW() - INTERVAL 1 HOUR;`},
		// An agent remembers its client_id, so one that nobody has allowed yet
		// keeps it a month. Every Allow leaves a code, and tokens and web agents
		// come only from one.
		{"unused clients", `DELETE FROM oauth_clients WHERE created_at < NOW() - INTERVAL 30 DAY
			AND NOT EXISTS (SELECT 1 FROM oauth_codes c WHERE c.client_id = oauth_clients.client_id)
			AND NOT EXISTS (SELECT 1 FROM oauth_requests q WHERE q.client_id = oauth_clients.client_id);`},
	}
	var errs []string
	for _, s := range sweeps {
		if s.name == "device gone" && !deviceGone {
			continue
		}
		res, err := r.conn.ExecContext(ctx, s.sql)
		if err != nil {
			errs = append(errs, s.name+": "+err.Error())
			continue
		}
		done[s.name], _ = res.RowsAffected()
	}
	if errs != nil {
		return done, fmt.Errorf("repository.RequestRepository.Sweep: %s", strings.Join(errs, "; "))
	}
	return done, nil
}
