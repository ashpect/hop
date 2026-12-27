package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/db"
)

// Grant is one grant with the names the owner's screens show.
type Grant struct {
	ID                            int64
	OwnerID, HolderID, ResourceID string
	Action, Period, MadeBy        string
	EndsAt                        *time.Time
	CreatedAt                     time.Time
	RuleID                        *int64
	RuleAction, RuleAccess        string // the rule that made it: its action ("" for every action) and access
	Holder, Owner                 Person
	ResourceName                  string
}

// Person is someone on hop by username and stored display name.
type Person struct{ Username, Name string }

// NewGrant is a grant to make (decisions 33 and 34). Cap is the end that a
// rule's end, or the start of a deny rule, puts on it (decisions 10 and 11);
// nil for none. Seconds is the span of a span grant.
type NewGrant struct {
	OwnerID, HolderID, ResourceID, Action string
	Period                                string // once | span | forever
	Seconds                               int64
	Cap                                   *time.Time
	MadeBy                                string // owner | rule
	RuleID                                *int64
	RequestID                             string
}

// GrantFilter picks grants for GET /api/v1/grants.
type GrantFilter struct {
	Held       bool   // the owner's grants on others' resources, not grants on the owner's
	PersonID   string // the other side
	ResourceID string
}

// GrantRepository persists grants. Grants are made only together with a
// request, by RequestRepository.
type GrantRepository interface {
	// List returns live grants, the soonest to end first and those with no
	// end last (decision 36).
	List(userID string, f GrantFilter) ([]*Grant, error)
	// Revoke ends one of the owner's grants. ErrNotFound for someone else's
	// or an unknown one; a grant already ended answers nil.
	Revoke(ownerID string, id int64) error
	// RevokeEverything ends every live grant the person holds on the owner's
	// resources and revokes every active allow rule about them; deny rules
	// stay (decision 25).
	RevokeEverything(ownerID, personID string) (grants, rules int64, err error)
}

type grantRepository struct {
	conn *sql.DB
}

func NewGrantRepository(database *db.DB) GrantRepository {
	return &grantRepository{conn: database.Conn()}
}

// liveGrant is the live grant of a person on a resource's action that also
// meets and, one for a time before a once grant, or ErrNotFound.
func liveGrant(ctx context.Context, ex execer, holderID, resourceID, action, and string, args ...any) (id int64, period string, err error) {
	err = ex.QueryRowContext(ctx,
		`SELECT g.id, g.period FROM grants g WHERE g.holder_id = ? AND g.resource_id = ? AND g.action = ? AND `+live+and+`
		 ORDER BY g.period = 'once', g.id LIMIT 1;`,
		append([]any{holderID, resourceID, action}, args...)...).Scan(&id, &period)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", ErrNotFound
	}
	return id, period, err
}

// useOnce takes the one run of a once grant. false when another request
// took it first, or it ended meanwhile.
func useOnce(ctx context.Context, ex execer, grantID int64) (bool, error) {
	res, err := ex.ExecContext(ctx, `UPDATE grants g SET g.used_at = NOW() WHERE g.id = ? AND g.period = 'once' AND `+live+`;`, grantID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// makeGrant makes a grant, or for one with a time returns the live one that
// appeared at the same moment, with its period. The open row of the same
// person, resource and action whose time is over is closed first, so the unique
// key holds one. A once grant is always a row of its own, beside any other: it
// serves only its own request (LiveGrant). MySQL's LEAST with NULL is NULL, so
// a missing cap is left out of the end.
func makeGrant(ctx context.Context, ex execer, g NewGrant) (int64, string, error) {
	if g.Period != "once" { // a once grant has no open_key: closing one would only lock the gap the others insert into
		if _, err := ex.ExecContext(ctx,
			`UPDATE grants g SET g.ended_at = NOW(), g.end_reason = 'ran_out'
			 WHERE g.open_key = CONCAT(?, '/', ?, '/', ?) AND NOT `+live+`;`,
			g.HolderID, g.ResourceID, g.Action); err != nil {
			return 0, "", fmt.Errorf("make grant: close: %w", err)
		}
	}
	var capAt any
	if g.Cap != nil {
		capAt = g.Cap.Unix()
	}
	ends, args := `FROM_UNIXTIME(?)`, []any{capAt}
	if g.Period == "span" {
		ends = `IF(? IS NULL, DATE_ADD(NOW(), INTERVAL ? SECOND), LEAST(DATE_ADD(NOW(), INTERVAL ? SECOND), FROM_UNIXTIME(?)))`
		args = []any{capAt, g.Seconds, g.Seconds, capAt}
	}
	var request any
	if g.RequestID != "" {
		request = g.RequestID
	}
	res, err := ex.ExecContext(ctx,
		`INSERT INTO grants (owner_id, holder_id, resource_id, action, period, ends_at, made_by, rule_id, request_id)
		 VALUES (?, ?, ?, ?, ?, `+ends+`, ?, ?, ?);`,
		append(append([]any{g.OwnerID, g.HolderID, g.ResourceID, g.Action, g.Period}, args...), g.MadeBy, g.RuleID, request)...)
	if isDuplicate(err, "uniq_grants_open") {
		id, period, err := liveGrant(ctx, ex, g.HolderID, g.ResourceID, g.Action, ` AND g.period <> 'once'`)
		if err != nil {
			return 0, "", fmt.Errorf("make grant: the live grant: %w", err)
		}
		return id, period, nil
	}
	if err != nil {
		return 0, "", fmt.Errorf("make grant: %w", err)
	}
	id, err := res.LastInsertId()
	return id, g.Period, err
}

const grantSelect = `SELECT g.id, g.owner_id, g.holder_id, g.resource_id, g.action, g.period, g.made_by,
	UNIX_TIMESTAMP(g.ends_at), UNIX_TIMESTAMP(g.created_at), g.rule_id, COALESCE(ru.action, ''), COALESCE(ru.access, ''),
	hu.username, hu.name, ou.username, ou.name, x.name
	FROM grants g
	JOIN users hu ON hu.id = g.holder_id
	JOIN users ou ON ou.id = g.owner_id
	JOIN resources x ON x.id = g.resource_id
	LEFT JOIN rules ru ON ru.id = g.rule_id
	WHERE ` + live

func (r *grantRepository) List(userID string, f GrantFilter) ([]*Grant, error) {
	where, args := ` AND g.owner_id = ?`, []any{userID}
	other := `g.holder_id`
	if f.Held {
		where, other = ` AND g.holder_id = ?`, `g.owner_id`
	}
	if f.PersonID != "" {
		where += ` AND ` + other + ` = ?`
		args = append(args, f.PersonID)
	}
	if f.ResourceID != "" {
		where += ` AND g.resource_id = ?`
		args = append(args, f.ResourceID)
	}
	rows, err := r.conn.QueryContext(context.Background(),
		grantSelect+where+` ORDER BY g.ends_at IS NULL, g.ends_at, g.id;`, args...)
	if err != nil {
		return nil, fmt.Errorf("repository.GrantRepository.List: %w", err)
	}
	defer rows.Close()
	out := []*Grant{}
	for rows.Next() {
		var g Grant
		var ends sql.NullInt64
		var created int64
		var rule sql.NullInt64
		if err := rows.Scan(&g.ID, &g.OwnerID, &g.HolderID, &g.ResourceID, &g.Action, &g.Period, &g.MadeBy,
			&ends, &created, &rule, &g.RuleAction, &g.RuleAccess,
			&g.Holder.Username, &g.Holder.Name, &g.Owner.Username, &g.Owner.Name, &g.ResourceName); err != nil {
			return nil, fmt.Errorf("repository.GrantRepository.List: %w", err)
		}
		g.EndsAt, g.CreatedAt = unixTime(ends), fromUnix(created)
		if rule.Valid {
			g.RuleID = &rule.Int64
		}
		out = append(out, &g)
	}
	return out, rows.Err()
}

func (r *grantRepository) Revoke(ownerID string, id int64) error {
	var one int
	err := r.conn.QueryRowContext(context.Background(),
		`SELECT 1 FROM grants WHERE id = ? AND owner_id = ?;`, id, ownerID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("repository.GrantRepository.Revoke: %w", err)
	}
	return inTx(r.conn, "repository.GrantRepository.Revoke", func(ctx context.Context, tx *sql.Tx) error {
		if _, err := endGrantsDenying(ctx, tx, "revoked", `g.id = ? AND g.owner_id = ?`, id, ownerID); err != nil {
			return fmt.Errorf("repository.GrantRepository.Revoke: %w", err)
		}
		return nil
	})
}

func (r *grantRepository) RevokeEverything(ownerID, personID string) (grants, rules int64, err error) {
	err = inTx(r.conn, "repository.GrantRepository.RevokeEverything", func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`UPDATE rules SET status = 'revoked', revoked_at = NOW()
			 WHERE owner_id = ? AND sender_id = ? AND access = 'allow' AND status = 'active';`, ownerID, personID)
		if err != nil {
			return fmt.Errorf("repository.GrantRepository.RevokeEverything: rules: %w", err)
		}
		if rules, err = res.RowsAffected(); err != nil {
			return err
		}
		grants, err = endGrantsDenying(ctx, tx, "revoked", `g.owner_id = ? AND g.holder_id = ?`, ownerID, personID)
		if err != nil {
			return fmt.Errorf("repository.GrantRepository.RevokeEverything: grants: %w", err)
		}
		return nil
	})
	return grants, rules, err
}
