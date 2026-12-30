package repository

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/wire"
	"github.com/conscience-ai/netlayer/internal/app/words"
)

// ErrTooMany is Add's answer when 5 other proposals wait on the device.
var ErrTooMany = errors.New("repository: too many proposals waiting")

// ErrDuplicate is the answer for a row whose id exists.
var ErrDuplicate = errors.New("repository: the id exists")

// maxWaiting is how many proposals may wait on one device.
const maxWaiting = 5

// Proposal is a custom resource an agent on a device drafted (the custom
// resources build, contract 5.1). Body is the JSON of its server and actions,
// and of the owner's picks ("on") once it is approved with some.
type Proposal struct {
	ID, OwnerID, DeviceID, DeviceName, Agent, Kind, Key, Name, State string
	Body                                                             []byte
	CreatedAt                                                        time.Time
	DecidedAt                                                        *time.Time
	LiveName                                                         string // the live custom resource of its device and key; "" for none
}

// ProposalRepository persists the proposals table.
type ProposalRepository interface {
	// Add stores a waiting proposal; a waiting one of the same device and key
	// becomes replaced, in the same transaction. ErrTooMany when 5 others wait
	// on the device; ErrDuplicate for an id that exists; ErrNotFound for a removed
	// device. It gives how many it replaced.
	Add(p *Proposal) (int, error)
	// HasApproved is whether the device has an approved proposal of this key.
	HasApproved(deviceID, key string) (bool, error)
	// Get is one proposal of the owner, any state, or ErrNotFound.
	Get(ownerID, id string) (*Proposal, error)
	// Waiting is the owner's waiting proposals, newest first, with their device's name.
	Waiting(ownerID string) ([]*Proposal, error)
	// States is the state of each id among the device's proposals; an id not found is absent.
	States(deviceID string, ids []string) (map[string]string, error)
	// Decide sets approved or denied on a waiting one. ErrNotFound, or ErrAnswered when it is not waiting.
	// picked is its body with the owner's picks, written in the same UPDATE; nil leaves the body as it is.
	// Approving a change of a live resource also refuses the requests, as changed, that would still go out
	// as a call the change no longer makes, and withholds what such a call gave; StillAsRead refuses those
	// that come until the device registers it.
	Decide(ownerID, id string, approve bool, picked []byte) error
	// Approved is the owner's approved proposals among ids, by id.
	Approved(ownerID string, ids []string) (map[string]*Proposal, error)
}

type proposalRepository struct {
	conn *sql.DB
}

func NewProposalRepository(database *db.DB) ProposalRepository {
	return &proposalRepository{conn: database.Conn()}
}

func (r *proposalRepository) Add(p *Proposal) (int, error) {
	replaced := 0
	err := inTx(r.conn, "repository.ProposalRepository.Add", func(ctx context.Context, tx *sql.Tx) error {
		// The device's row first: two drafts of one device are counted one after
		// the other, and a device removed meanwhile takes none.
		var id string
		err := tx.QueryRowContext(ctx, `SELECT id FROM devices WHERE id = ? AND removed_at IS NULL FOR UPDATE;`, p.DeviceID).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("repository.ProposalRepository.Add: device: %w", err)
		}
		var others int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM proposals WHERE device_id = ? AND state = 'waiting' AND client_key <> ?;`,
			p.DeviceID, p.Key).Scan(&others); err != nil {
			return fmt.Errorf("repository.ProposalRepository.Add: count: %w", err)
		}
		if others >= maxWaiting {
			return ErrTooMany
		}
		res, err := tx.ExecContext(ctx,
			`UPDATE proposals SET state = 'replaced', decided_at = NOW() WHERE device_id = ? AND client_key = ? AND state = 'waiting';`,
			p.DeviceID, p.Key)
		if err != nil {
			return fmt.Errorf("repository.ProposalRepository.Add: replace: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("repository.ProposalRepository.Add: replace: %w", err)
		}
		replaced = int(n)
		_, err = tx.ExecContext(ctx,
			`INSERT INTO proposals (id, owner_id, device_id, agent, kind, client_key, name, body) VALUES (?, ?, ?, ?, ?, ?, ?, ?);`,
			p.ID, p.OwnerID, p.DeviceID, p.Agent, p.Kind, p.Key, p.Name, string(p.Body))
		if isDuplicate(err, "PRIMARY") {
			return ErrDuplicate
		}
		if err != nil {
			return fmt.Errorf("repository.ProposalRepository.Add: insert: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return replaced, nil
}

func (r *proposalRepository) HasApproved(deviceID, key string) (bool, error) {
	var one int
	err := r.conn.QueryRowContext(context.Background(),
		`SELECT 1 FROM proposals WHERE device_id = ? AND client_key = ? AND state = 'approved' LIMIT 1;`, deviceID, key).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("repository.ProposalRepository.HasApproved: %w", err)
	}
	return true, nil
}

// proposalSelect reads proposals with their device's name, removed or not,
// and the name of the live custom resource of their device and key.
const proposalSelect = `SELECT p.id, p.owner_id, p.device_id, d.name, p.agent, p.kind, p.client_key, p.name, p.state, p.body,
	UNIX_TIMESTAMP(p.created_at), UNIX_TIMESTAMP(p.decided_at), COALESCE(x.name, '')
	FROM proposals p JOIN devices d ON d.id = p.device_id
	LEFT JOIN resources x ON x.live_key = CONCAT(p.device_id, '/', p.client_key) AND x.kind = 'custom' WHERE `

func (r *proposalRepository) load(where string, args ...any) ([]*Proposal, error) {
	rows, err := r.conn.QueryContext(context.Background(), proposalSelect+where+`;`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Proposal{}
	for rows.Next() {
		var p Proposal
		var body string
		var created int64
		var decided sql.NullInt64
		if err := rows.Scan(&p.ID, &p.OwnerID, &p.DeviceID, &p.DeviceName, &p.Agent, &p.Kind, &p.Key, &p.Name, &p.State, &body,
			&created, &decided, &p.LiveName); err != nil {
			return nil, err
		}
		p.Body, p.CreatedAt, p.DecidedAt = []byte(body), fromUnix(created), unixTime(decided)
		if p.State == "waiting" && p.LiveName != "" { // sent as an add while the one before it was being approved
			p.Kind = "change"
		}
		out = append(out, &p)
	}
	return out, rows.Err()
}

func (r *proposalRepository) Get(ownerID, id string) (*Proposal, error) {
	out, err := r.load(`p.owner_id = ? AND p.id = ?`, ownerID, id)
	if err != nil {
		return nil, fmt.Errorf("repository.ProposalRepository.Get: %w", err)
	}
	if len(out) == 0 {
		return nil, ErrNotFound
	}
	return out[0], nil
}

func (r *proposalRepository) Waiting(ownerID string) ([]*Proposal, error) {
	out, err := r.load(`p.owner_id = ? AND p.state = 'waiting' ORDER BY p.created_at DESC, p.id`, ownerID)
	if err != nil {
		return nil, fmt.Errorf("repository.ProposalRepository.Waiting: %w", err)
	}
	return out, nil
}

func (r *proposalRepository) States(deviceID string, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.conn.QueryContext(context.Background(),
		`SELECT id, state FROM proposals WHERE device_id = ? AND id IN (`+placeholders(len(ids))+`);`,
		append([]any{deviceID}, anys(ids)...)...)
	if err != nil {
		return nil, fmt.Errorf("repository.ProposalRepository.States: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, state string
		if err := rows.Scan(&id, &state); err != nil {
			return nil, fmt.Errorf("repository.ProposalRepository.States: %w", err)
		}
		out[id] = state
	}
	return out, rows.Err()
}

func (r *proposalRepository) Decide(ownerID, id string, approve bool, picked []byte) error {
	p, err := r.Get(ownerID, id)
	if err != nil {
		return err
	}
	state := "denied"
	if approve {
		state = "approved"
	}
	return inTx(r.conn, "repository.ProposalRepository.Decide", func(ctx context.Context, tx *sql.Tx) error {
		// The resource first, as Sync and StillAsRead lock it.
		var resource, runs string
		if approve {
			err := tx.QueryRowContext(ctx, `SELECT id, COALESCE(proposal_id, '') FROM resources WHERE live_key = CONCAT(?, '/', ?) AND kind = 'custom' FOR UPDATE;`,
				p.DeviceID, p.Key).Scan(&resource, &runs)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("repository.ProposalRepository.Decide: resource: %w", err)
			}
		}
		res, err := tx.ExecContext(ctx,
			`UPDATE proposals SET state = ?, decided_at = NOW(), body = COALESCE(?, body) WHERE id = ? AND state = 'waiting';`,
			state, nullStr(string(picked)), id)
		if err := oneRow("repository.ProposalRepository.Decide", res, err); err != nil {
			if errors.Is(err, ErrNotFound) {
				return ErrAnswered
			}
			return err
		}
		if resource == "" || runs == id {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE resources SET next_proposal = ? WHERE id = ?;`, id, resource); err != nil {
			return fmt.Errorf("repository.ProposalRepository.Decide: next: %w", err)
		}
		stays, err := callsThatStay(ctx, tx, p.DeviceID, p.Key, runs, id)
		if err != nil {
			return fmt.Errorf("repository.ProposalRepository.Decide: %w", err)
		}
		if err := denyForChange(ctx, tx, words.NotTakenYet(p.DeviceName), resource, stays); err != nil {
			return fmt.Errorf("repository.ProposalRepository.Decide: %w", err)
		}
		return nil
	})
}

func (r *proposalRepository) Approved(ownerID string, ids []string) (map[string]*Proposal, error) {
	out := map[string]*Proposal{}
	if len(ids) == 0 {
		return out, nil
	}
	list, err := r.load(`p.owner_id = ? AND p.state = 'approved' AND p.id IN (`+placeholders(len(ids))+`)`,
		append([]any{ownerID}, anys(ids)...)...)
	if err != nil {
		return nil, fmt.Errorf("repository.ProposalRepository.Approved: %w", err)
	}
	for _, p := range list {
		out[p.ID] = p
	}
	return out, nil
}

// OtherCalls names the actions of a definition that are not, call for call, an
// action of the one before: another server, tool or arguments, or other values
// people can send. Nothing given on the old name is for them. A prompt, a line
// of words or what comes back is not a call. was is nil when nobody knows it:
// then it names them all. Sync ends what was given by it, and the owner's page
// says so by it.
func OtherCalls(was, now []byte) []string {
	_, other := calls(was, now)
	return other
}

// callsThatStay names the actions whose call is the same in the approved
// proposal next as in the one that runs.
func callsThatStay(ctx context.Context, tx *sql.Tx, deviceID, key, runs, next string) ([]string, error) {
	was, err := approvedBody(ctx, tx, deviceID, key, runs)
	if err != nil {
		return nil, fmt.Errorf("the proposal that runs: %w", err)
	}
	now, err := approvedBody(ctx, tx, deviceID, key, next)
	if err != nil {
		return nil, fmt.Errorf("the next proposal: %w", err)
	}
	same, _ := calls(was, now)
	return same, nil
}

// calls names the actions of now by whether was makes the same call of them.
func calls(was, now []byte) (same, other []string) {
	type definition struct {
		Server  wire.ProposalServer   `json:"server"`
		Actions []wire.ProposalAction `json:"actions"`
	}
	var a, b definition
	_, _ = json.Unmarshal(was, &a), json.Unmarshal(now, &b) // written by Propose from checked drafts
	for _, y := range b.Actions {
		if !sameServer(a.Server, b.Server) || !slices.ContainsFunc(a.Actions, func(x wire.ProposalAction) bool {
			return x.Name == y.Name && x.Tool == y.Tool && sameJSON(x.Arguments, y.Arguments) &&
				reflect.DeepEqual(x.Needs, y.Needs) && reflect.DeepEqual(x.Limits, y.Limits)
		}) {
			other = append(other, y.Name)
		} else {
			same = append(same, y.Name)
		}
	}
	return same, other
}

// sameServer goes by the marks the device sends too (words.ShownServer): of a
// url server's whole address, and of the claude.ai account a connector was
// drafted with. A connector with no account's mark, as every one of before has,
// is not another for that.
func sameServer(a, b wire.ProposalServer) bool {
	var m, n string
	a.Name, m = words.CutMark(a.Name)
	b.Name, n = words.CutMark(b.Name)
	return a == b && (m == n || m == "" || n == "")
}

// sameJSON is whether two JSON texts hold the same value. Numbers are compared
// as written: as floats, two long ids can be one.
func sameJSON(a, b []byte) bool {
	read := func(b []byte) (v any) {
		d := json.NewDecoder(bytes.NewReader(b))
		d.UseNumber()
		_ = d.Decode(&v)
		return v
	}
	return reflect.DeepEqual(read(a), read(b))
}
