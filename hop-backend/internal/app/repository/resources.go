package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// ErrNoAction is the answer for an action a resource does not have.
var ErrNoAction = errors.New("repository: no such action")

// Resource is the server half of one resource (02-resources.md).
type Resource struct {
	ID, OwnerID, DeviceID, Key, Name, Kind, About string
	DeviceName                                    string
	ProposalID                                    string   // custom: the proposal the device says it runs, or ""
	NextProposal                                  string   // custom: the newer one the owner approved and the device has not registered yet, or ""
	Actions                                       []Action // in the client's order
	Shared                                        int      // people with a live grant on it
	LastAccessedAt                                *time.Time
	CreatedAt                                     time.Time
}

// Action is one action of a resource, with its switch.
type Action struct {
	Name  string
	Needs wire.Needs
	Gives wire.Gives
	On    bool
	Held  int // live grants on it
	// Limits are what the approved proposal its device runs says of each date
	// and number param, by name; nil when no proposal defines the resource.
	Limits map[string]wire.Limit
}

// Find returns the named action, or nil.
func (r *Resource) Find(action string) *Action {
	for i := range r.Actions {
		if r.Actions[i].Name == action {
			return &r.Actions[i]
		}
	}
	return nil
}

// ResourceRepository persists resources and actions.
type ResourceRepository interface {
	// Sync makes the device's live resources what the client sent, in one
	// transaction (docs/internals.md, 4.4). The list is checked before. A
	// resource that takes an approved proposal with the owner's picks gets
	// its switches from them, once.
	Sync(ownerID, deviceID string, list []wire.ClientResource) ([]wire.SyncedResource, error)
	// List returns the owner's live resources, by device name and then name.
	List(ownerID string) ([]*Resource, error)
	// Get returns one live resource of the owner, or ErrNotFound.
	Get(ownerID, id string) (*Resource, error)
	// Named returns the owner's live resource with that name, compared as the
	// database compares names (case and accents ignored), or ErrNotFound.
	Named(ownerID, name string) (*Resource, error)
	// Switch turns one action on or off. Off denies its requests that have
	// not run and withholds what the others gave, with the reason action_off;
	// grants stay (02 open point 3). An approved change that the device has not
	// registered yet takes it too.
	// ErrNotFound for the resource, ErrNoAction for the action.
	Switch(ownerID, resourceID, action string, on bool) error
}

type resourceRepository struct {
	conn *sql.DB
}

func NewResourceRepository(database *db.DB) ResourceRepository {
	return &resourceRepository{conn: database.Conn()}
}

// held is one row of a device's live resources before a sync.
type held struct {
	id, name, kind, about, proposal string
	actions                         map[string]heldAction
}

type heldAction struct {
	needs, gives string
	position     int
}

func (r *resourceRepository) Sync(ownerID, deviceID string, list []wire.ClientResource) ([]wire.SyncedResource, error) {
	var out []wire.SyncedResource
	err := inTx(r.conn, "repository.ResourceRepository.Sync", func(ctx context.Context, tx *sql.Tx) error {
		out = nil
		had, err := heldOf(ctx, tx, deviceID)
		if err != nil {
			return fmt.Errorf("repository.ResourceRepository.Sync: %w", err)
		}
		// What goes first, so its name and key are free for what comes.
		var gone []string
		for key, h := range had {
			if c := byKey(list, key); c == nil || c.Kind != h.kind {
				gone = append(gone, h.id)
				delete(had, key)
			}
		}
		if err := goneResources(ctx, tx, gone); err != nil {
			return fmt.Errorf("repository.ResourceRepository.Sync: %w", err)
		}
		// The names that change are free too, so two resources of one list can
		// take each other's. One that only carries its number did not change.
		for _, c := range list {
			if h, ok := had[c.Key]; ok && c.Name != h.name && !numbered(h.name, c.Name) {
				if _, err := tx.ExecContext(ctx, `UPDATE resources SET name = id WHERE id = ?;`, h.id); err != nil {
					return fmt.Errorf("repository.ResourceRepository.Sync: rename: %w", err)
				}
			}
		}
		for _, c := range list {
			h, ok := had[c.Key]
			var picks, anew []string
			var takes string // the approved change it takes, when what ran before is known
			if p := proposalOf(c); p != "" && p != h.proposal {
				now, err := approvedBody(ctx, tx, deviceID, c.Key, p)
				if err != nil {
					return fmt.Errorf("repository.ResourceRepository.Sync: proposal: %w", err)
				}
				if picks, err = picksOf(now); err != nil {
					return fmt.Errorf("repository.ResourceRepository.Sync: picks: %w", err)
				}
				if ok && now != nil {
					was, err := approvedBody(ctx, tx, deviceID, c.Key, h.proposal)
					if err != nil {
						return fmt.Errorf("repository.ResourceRepository.Sync: proposal: %w", err)
					}
					anew = OtherCalls(was, now)
					if was != nil {
						takes = p
					}
				}
			}
			if !ok {
				id := uuid.NewString()
				if _, err := uniqueName(c.Name, func(name string) error {
					_, err := tx.ExecContext(ctx,
						`INSERT INTO resources (id, owner_id, device_id, client_key, name, kind, about, proposal_id) VALUES (?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''));`,
						id, ownerID, deviceID, c.Key, name, c.Kind, c.About, proposalOf(c))
					return err
				}); err != nil {
					return fmt.Errorf("repository.ResourceRepository.Sync: insert: %w", err)
				}
				h = held{id: id, kind: c.Kind, about: c.About, actions: map[string]heldAction{}}
			} else {
				if c.Name != h.name {
					if _, err := uniqueName(c.Name, func(name string) error {
						_, err := tx.ExecContext(ctx, `UPDATE resources SET name = ? WHERE id = ?;`, name, h.id)
						return err
					}); err != nil {
						return fmt.Errorf("repository.ResourceRepository.Sync: rename: %w", err)
					}
				}
				if c.About != h.about {
					if _, err := tx.ExecContext(ctx, `UPDATE resources SET about = ? WHERE id = ?;`, c.About, h.id); err != nil {
						return fmt.Errorf("repository.ResourceRepository.Sync: about: %w", err)
					}
				}
				if p := proposalOf(c); p != h.proposal {
					if _, err := tx.ExecContext(ctx, `UPDATE resources SET proposal_id = NULLIF(?, ''), next_proposal = NULLIF(next_proposal, ?) WHERE id = ?;`, p, p, h.id); err != nil {
						return fmt.Errorf("repository.ResourceRepository.Sync: proposal: %w", err)
					}
				}
			}
			if err := syncActions(ctx, tx, ownerID, h, c.Actions, anew, takes); err != nil {
				return fmt.Errorf("repository.ResourceRepository.Sync: actions: %w", err)
			}
			if picks == nil {
				continue
			}
			for _, a := range c.Actions {
				if err := setSwitch(ctx, tx, h.id, a.Name, slices.Contains(picks, a.Name)); err != nil {
					return fmt.Errorf("repository.ResourceRepository.Sync: picks: %w", err)
				}
			}
		}
		// What the server now holds for this device, in the client's order.
		for _, c := range list {
			var s wire.SyncedResource
			if err := tx.QueryRowContext(ctx,
				`SELECT id, name FROM resources WHERE device_id = ? AND client_key = ? AND gone_at IS NULL;`,
				deviceID, c.Key).Scan(&s.ID, &s.Name); err != nil {
				return fmt.Errorf("repository.ResourceRepository.Sync: read back: %w", err)
			}
			s.Key, s.Actions = c.Key, []wire.SyncedAction{}
			rows, err := tx.QueryContext(ctx, `SELECT name, is_on FROM actions WHERE resource_id = ? ORDER BY position, id;`, s.ID)
			if err != nil {
				return fmt.Errorf("repository.ResourceRepository.Sync: read back: %w", err)
			}
			for rows.Next() {
				var a wire.SyncedAction
				if err := rows.Scan(&a.Name, &a.On); err != nil {
					rows.Close()
					return err
				}
				s.Actions = append(s.Actions, a)
			}
			rows.Close()
			out = append(out, s)
		}
		return nil
	})
	if out == nil && err == nil {
		out = []wire.SyncedResource{}
	}
	return out, err
}

// proposalOf is the proposal a resource names, or "" for one that cannot be
// a proposal's id: the client's own word, which client.Check does not read.
func proposalOf(c wire.ClientResource) string {
	if len(c.Proposal) > 36 {
		return ""
	}
	return c.Proposal
}

// approvedBody is the body of an approved proposal of this device and key, or
// nil when it is not one.
func approvedBody(ctx context.Context, tx *sql.Tx, deviceID, key, id string) ([]byte, error) {
	var body []byte
	err := tx.QueryRowContext(ctx,
		`SELECT body FROM proposals WHERE id = ? AND device_id = ? AND client_key = ? AND state = 'approved';`, id, deviceID, key).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return body, err
}

// picksOf is the owner's picks in a proposal's body, or nil with none named.
func picksOf(body []byte) ([]string, error) {
	if body == nil {
		return nil, nil
	}
	var b struct {
		On []string `json:"on"`
	}
	err := json.Unmarshal(body, &b)
	return b.On, err
}

func byKey(list []wire.ClientResource, key string) *wire.ClientResource {
	for i := range list {
		if list[i].Key == key {
			return &list[i]
		}
	}
	return nil
}

// heldOf reads the device's live resources and their actions, locking them.
func heldOf(ctx context.Context, tx *sql.Tx, deviceID string) (map[string]held, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT id, client_key, name, kind, about, COALESCE(proposal_id, '') FROM resources WHERE device_id = ? AND gone_at IS NULL FOR UPDATE;`, deviceID)
	if err != nil {
		return nil, err
	}
	had := map[string]held{}
	byID := map[string]string{}
	for rows.Next() {
		var h held
		var key string
		if err := rows.Scan(&h.id, &key, &h.name, &h.kind, &h.about, &h.proposal); err != nil {
			rows.Close()
			return nil, err
		}
		h.actions = map[string]heldAction{}
		had[key], byID[h.id] = h, key
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = tx.QueryContext(ctx,
		`SELECT a.resource_id, a.name, a.needs, a.gives, a.position FROM actions a JOIN resources x ON x.id = a.resource_id
		 WHERE x.device_id = ? AND x.gone_at IS NULL;`, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		var a heldAction
		if err := rows.Scan(&id, &name, &a.needs, &a.gives, &a.position); err != nil {
			return nil, err
		}
		had[byID[id]].actions[name] = a
	}
	return had, rows.Err()
}

// syncActions makes a resource's actions the ones sent: a new one starts
// on (decision 37: on only makes it requestable, and only a grant lets a
// request through), one that keeps its name keeps its switch, and one that
// is missing goes with what was given on it. One in anew, or that people send
// something else to, starts anew: its grants end, the rules that allow it are
// revoked, its requests that have not run are denied, and what the others gave
// is withheld. A block stays, and so does a rule the owner made after they
// approved the change it takes: the old call was over by then (StillAsRead), so
// it is for the new one. When the device goes back to a change approved before
// the one that ran, no rule stays.
func syncActions(ctx context.Context, tx *sql.Tx, ownerID string, h held, actions []wire.Action, anew []string, takes string) error {
	var drop []string
	for name := range h.actions {
		if !hasAction(actions, name) {
			drop = append(drop, name)
		}
	}
	if err := actionsGone(ctx, tx, ownerID, h.id, drop); err != nil {
		return err
	}
	for i, a := range actions {
		needs, err := json.Marshal(a.Needs)
		if err != nil {
			return err
		}
		gives, err := json.Marshal(a.Gives)
		if err != nil {
			return err
		}
		old, ok := h.actions[a.Name]
		switch {
		case !ok:
			_, err = tx.ExecContext(ctx, `INSERT INTO actions (resource_id, name, needs, gives, is_on, position) VALUES (?, ?, ?, ?, 1, ?);`,
				h.id, a.Name, needs, gives, i)
		case old.needs != string(needs) || old.gives != string(gives) || old.position != i:
			if old.needs != string(needs) {
				anew = append(anew, a.Name) // OtherCalls says the same of a proposal
			}
			_, err = tx.ExecContext(ctx, `UPDATE actions SET needs = ?, gives = ?, position = ? WHERE resource_id = ? AND name = ?;`,
				needs, gives, i, h.id, a.Name)
		}
		if err != nil {
			return err
		}
	}
	return endGiven(ctx, tx, "changed", ownerID, h.id, anew,
		`access = 'allow' AND created_at <= COALESCE((SELECT p.decided_at FROM proposals p, proposals was
		   WHERE p.id = ? AND was.id = ? AND p.decided_at > was.decided_at), NOW())`, takes, h.proposal)
}

func hasAction(actions []wire.Action, name string) bool {
	for _, a := range actions {
		if a.Name == name {
			return true
		}
	}
	return false
}

// nameAt is the name a resource gets when the i forms before it are taken:
// the name, then "<name> (2)", "<name> (3)", and so on. In brackets, as
// "drafts 2" is what Finder calls a real second folder. Never the device's
// name: connections read this one, and do not learn the device (decision 30).
func nameAt(name string, i int) string {
	if i == 0 {
		return name
	}
	return name + " (" + strconv.Itoa(i+1) + ")"
}

// numbered reports whether has is name with a number after it, as nameAt
// writes it.
func numbered(has, name string) bool {
	rest, ok := strings.CutPrefix(has, name+" (")
	rest, closed := strings.CutSuffix(rest, ")")
	_, err := strconv.Atoi(rest)
	return ok && closed && err == nil
}

// FreeName is the name uniqueName will give among the live resources given,
// for the owner to read before the device registers it.
// ponytail: it folds case only. MySQL also reads é as e, and then nothing is
// said.
func FreeName(name string, live []*Resource) string {
	for i := 0; ; i++ {
		try := nameAt(name, i)
		if !slices.ContainsFunc(live, func(x *Resource) bool { return strings.EqualFold(x.Name, try) }) {
			return try
		}
	}
}

// uniqueName runs write with the name, and while it is taken among the owner's
// live resources with the next form of it. It returns the name written.
func uniqueName(name string, write func(string) error) (string, error) {
	for i := 0; ; i++ {
		try := nameAt(name, i)
		err := write(try)
		if isDuplicate(err, "uniq_resources_live_name") && i < 1000 {
			continue
		}
		return try, err
	}
}

// resourceSelect reads live resources with their device's name. Moments go
// through UNIX_TIMESTAMP, so the session's time zone never shifts them.
const resourceSelect = `SELECT x.id, x.owner_id, x.device_id, x.client_key, x.name, x.kind, x.about, d.name, COALESCE(x.proposal_id, ''), COALESCE(x.next_proposal, ''), COALESCE(p.body, '{}'),
	(SELECT COUNT(DISTINCT g.holder_id) FROM grants g WHERE g.resource_id = x.id AND ` + live + `),
	(SELECT UNIX_TIMESTAMP(MAX(r.created_at)) FROM requests r WHERE r.resource_id = x.id AND r.state = 'ran'),
	UNIX_TIMESTAMP(x.created_at)
	FROM resources x JOIN devices d ON d.id = x.device_id
	LEFT JOIN proposals p ON p.id = x.proposal_id AND p.state = 'approved' AND p.device_id = x.device_id AND p.client_key = x.client_key
	WHERE x.gone_at IS NULL AND `

// load reads the resources that match where, with their actions.
func (r *resourceRepository) load(where, order string, args ...any) ([]*Resource, error) {
	ctx := context.Background()
	rows, err := r.conn.QueryContext(ctx, resourceSelect+where+order+`;`, args...)
	if err != nil {
		return nil, err
	}
	out := []*Resource{}
	byID := map[string]*Resource{}
	drafts := map[string][]wire.ProposalAction{} // of each custom resource, by its id
	for rows.Next() {
		var x Resource
		var body []byte
		var accessed sql.NullInt64
		var created int64
		if err := rows.Scan(&x.ID, &x.OwnerID, &x.DeviceID, &x.Key, &x.Name, &x.Kind, &x.About, &x.DeviceName, &x.ProposalID, &x.NextProposal, &body,
			&x.Shared, &accessed, &created); err != nil {
			rows.Close()
			return nil, err
		}
		x.LastAccessedAt, x.CreatedAt, x.Actions = unixTime(accessed), fromUnix(created), []Action{}
		var b struct {
			Actions []wire.ProposalAction `json:"actions"`
		}
		_ = json.Unmarshal(body, &b) // written by Propose from a checked draft
		out = append(out, &x)
		byID[x.ID], drafts[x.ID] = &x, b.Actions
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(out) == 0 {
		return out, err
	}
	ids := make([]string, 0, len(out))
	for _, x := range out {
		ids = append(ids, x.ID)
	}
	rows, err = r.conn.QueryContext(ctx,
		`SELECT a.resource_id, a.name, a.needs, a.gives, a.is_on,
		        (SELECT COUNT(*) FROM grants g WHERE g.resource_id = a.resource_id AND g.action = a.name AND `+live+`)
		 FROM actions a WHERE a.resource_id IN (`+placeholders(len(ids))+`) ORDER BY a.position, a.id;`, anys(ids)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, needs, gives string
		var a Action
		if err := rows.Scan(&id, &a.Name, &needs, &gives, &a.On, &a.Held); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(needs), &a.Needs); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(gives), &a.Gives); err != nil {
			return nil, err
		}
		if i := slices.IndexFunc(drafts[id], func(d wire.ProposalAction) bool { return d.Name == a.Name }); i >= 0 {
			a.Limits = drafts[id][i].Limits
		}
		byID[id].Actions = append(byID[id].Actions, a)
	}
	return out, rows.Err()
}

func (r *resourceRepository) List(ownerID string) ([]*Resource, error) {
	out, err := r.load(`x.owner_id = ?`, ` ORDER BY d.name, x.name, x.id`, ownerID)
	if err != nil {
		return nil, fmt.Errorf("repository.ResourceRepository.List: %w", err)
	}
	return out, nil
}

func (r *resourceRepository) one(method, where string, args ...any) (*Resource, error) {
	out, err := r.load(where, ``, args...)
	if err != nil {
		return nil, fmt.Errorf("repository.ResourceRepository.%s: %w", method, err)
	}
	if len(out) == 0 {
		return nil, ErrNotFound
	}
	return out[0], nil
}

func (r *resourceRepository) Get(ownerID, id string) (*Resource, error) {
	return r.one("Get", `x.owner_id = ? AND x.id = ?`, ownerID, id)
}

func (r *resourceRepository) Named(ownerID, name string) (*Resource, error) {
	return r.one("Named", `x.owner_id = ? AND x.name = ?`, ownerID, name)
}

func (r *resourceRepository) Switch(ownerID, resourceID, action string, on bool) error {
	x, err := r.Get(ownerID, resourceID)
	if err != nil {
		return err
	}
	if x.Find(action) == nil {
		return ErrNoAction
	}
	return inTx(r.conn, "repository.ResourceRepository.Switch", func(ctx context.Context, tx *sql.Tx) error {
		if err := laterPick(ctx, tx, resourceID, action, on); err != nil {
			return fmt.Errorf("repository.ResourceRepository.Switch: picks: %w", err)
		}
		if err := setSwitch(ctx, tx, resourceID, action, on); err != nil {
			return fmt.Errorf("repository.ResourceRepository.Switch: %w", err)
		}
		return nil
	})
}

// laterPick writes a switch into the picks of a change that is approved and
// that the device has not registered yet: Sync takes its switches from them,
// and this one is the owner's later word. It locks the resource first, as
// Sync does.
func laterPick(ctx context.Context, tx *sql.Tx, resourceID, action string, on bool) error {
	var id, body string
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(next_proposal, '') FROM resources WHERE id = ? FOR UPDATE;`, resourceID).Scan(&id)
	if err != nil || id == "" {
		return err
	}
	if err := tx.QueryRowContext(ctx, `SELECT body FROM proposals WHERE id = ?;`, id).Scan(&body); err != nil {
		return err
	}
	var b map[string]json.RawMessage // the handler's shape would leave an empty "on" out, which means no picks
	if err := json.Unmarshal([]byte(body), &b); err != nil {
		return err
	}
	if b["on"] == nil { // approved with no picks: a kept action keeps its switch
		return nil
	}
	picks := []string{}
	if err := json.Unmarshal(b["on"], &picks); err != nil {
		return err
	}
	picks = slices.DeleteFunc(picks, func(p string) bool { return p == action })
	if on {
		picks = append(picks, action)
	}
	if b["on"], err = json.Marshal(picks); err != nil {
		return err
	}
	out, err := json.Marshal(b)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE proposals SET body = ? WHERE id = ?;`, string(out), id)
	return err
}

// setSwitch turns one action on or off; off denies its requests that have
// not run, and withholds what the others gave.
func setSwitch(ctx context.Context, tx *sql.Tx, resourceID, action string, on bool) error {
	if _, err := tx.ExecContext(ctx, `UPDATE actions SET is_on = ? WHERE resource_id = ? AND name = ?;`, on, resourceID, action); err != nil {
		return err
	}
	if on {
		return nil
	}
	if err := deny(ctx, tx, "action_off", `r.resource_id = ? AND r.action = ?`, resourceID, action); err != nil {
		return err
	}
	return withhold(ctx, tx, "action_off", `r.resource_id = ? AND r.action = ?`, resourceID, action)
}
