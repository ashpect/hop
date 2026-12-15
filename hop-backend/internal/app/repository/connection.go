package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/conscience-ai/netlayer/internal/app/db"
)

// ConnectionWithUser is one of a user's connection rows seen from that user's
// side: the other person and the row's state. It never carries an email.
type ConnectionWithUser struct {
	UserID      string // the other person
	Username    string
	Name        string
	Status      db.ConnectionStatus
	RequestedBy string
	CreatedAt   time.Time
	AcceptedAt  *time.Time
}

// ConnectionRepository persists the connections table. Every statement orders
// the pair in SQL with LEAST/GREATEST, so callers pass the two ids in any order.
type ConnectionRepository interface {
	// Request asks to connect. A repeat of your own ask changes nothing; an
	// ask while the other person's ask to you is pending accepts the pair.
	Request(fromID, toID string) error
	// Accept accepts the pending ask requesterID sent to userID.
	// ErrNotFound when there is no such ask.
	Accept(userID, requesterID string) error
	// Decline deletes a pending row of the pair, whoever asked (decline or
	// cancel). ErrNotFound when there is none.
	Decline(userID, otherID string) error
	// Remove ends an accepted connection and clears both directions: each
	// one's rules about the other, the grants, and the asks still waiting,
	// with the requests waiting on them. ErrNotFound, with nothing changed,
	// when the two are not connected.
	Remove(userID, otherID string) error
	// Get returns the pair's row, or ErrNotFound.
	Get(a, b string) (*db.Connection, error)
	AreConnected(a, b string) (bool, error)
	// List returns every row the user is in, ordered by the other's username.
	List(userID string) ([]*ConnectionWithUser, error)
}

type connectionRepository struct {
	conn *sql.DB
}

func NewConnectionRepository(database *db.DB) ConnectionRepository {
	return &connectionRepository{conn: database.Conn()}
}

// Request is one INSERT ... ON DUPLICATE KEY UPDATE (11-data.md). accepted_at
// is assigned before status because MySQL applies the assignments left to
// right; the requested_by test keeps a repeat of your own ask from accepting it.
func (r *connectionRepository) Request(fromID, toID string) error {
	_, err := r.conn.ExecContext(
		context.Background(),
		`INSERT INTO connections (user_low, user_high, requested_by, status)
		 VALUES (LEAST(?, ?), GREATEST(?, ?), ?, 'pending') AS new_row
		 ON DUPLICATE KEY UPDATE
		   accepted_at = IF(connections.status = 'pending' AND connections.requested_by <> new_row.requested_by,
		                    NOW(), connections.accepted_at),
		   status      = IF(connections.requested_by <> new_row.requested_by, 'accepted', connections.status);`,
		fromID, toID, fromID, toID, fromID,
	)
	if err != nil {
		return fmt.Errorf("repository.ConnectionRepository.Request: %w", err)
	}
	return nil
}

func (r *connectionRepository) Accept(userID, requesterID string) error {
	res, err := r.conn.ExecContext(
		context.Background(),
		`UPDATE connections SET accepted_at = NOW(), status = 'accepted'
		 WHERE user_low = LEAST(?, ?) AND user_high = GREATEST(?, ?)
		   AND status = 'pending' AND requested_by = ?;`,
		userID, requesterID, userID, requesterID, requesterID,
	)
	return oneRow("repository.ConnectionRepository.Accept", res, err)
}

func (r *connectionRepository) Decline(userID, otherID string) error {
	res, err := r.conn.ExecContext(
		context.Background(),
		`DELETE FROM connections
		 WHERE user_low = LEAST(?, ?) AND user_high = GREATEST(?, ?) AND status = 'pending';`,
		userID, otherID, userID, otherID,
	)
	return oneRow("repository.ConnectionRepository.Decline", res, err)
}

// Remove runs the clearing transaction, up to three times in all while MySQL
// reports a deadlock (error 1213), as 11-data.md asks. MySQL has already
// rolled the deadlocked transaction back, so each try starts clean.
func (r *connectionRepository) Remove(userID, otherID string) error {
	err := r.remove(userID, otherID)
	var mysqlErr *mysql.MySQLError
	for try := 2; try <= 3 && errors.As(err, &mysqlErr) && mysqlErr.Number == 1213; try++ {
		err = r.remove(userID, otherID)
	}
	return err
}

// remove clears both directions in one transaction, in this order: the
// connection row, each one's rules about the other, the grants each holds on
// the other's resources, the requests waiting on the asks between the two,
// then the asks themselves. The connection row goes first: an ask being filed
// or approved, and a rule being saved, read that row with a shared lock, so
// each one either commits first and is cleared below, or waits and then finds
// no connection. Rules go before grants: with grants first, a rule answering
// at the same moment deadlocked (11-data.md, tested). One statement per table
// covers both directions, so two removes of the same pair take their locks in
// the same order.
func (r *connectionRepository) remove(userID, otherID string) error {
	ctx := context.Background()
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("repository.ConnectionRepository.Remove: begin: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx,
		`DELETE FROM connections
		 WHERE user_low = LEAST(?, ?) AND user_high = GREATEST(?, ?) AND status = 'accepted';`,
		userID, otherID, userID, otherID,
	)
	// Not connected: nothing has changed.
	if err := oneRow("repository.ConnectionRepository.Remove: connection", res, err); err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE rules SET status = 'revoked', revoked_at = NOW()
		 WHERE status = 'active'
		   AND ((owner_id = ? AND sender_id = ?) OR (owner_id = ? AND sender_id = ?));`,
		userID, otherID, otherID, userID,
	); err != nil {
		return fmt.Errorf("repository.ConnectionRepository.Remove: rules: %w", err)
	}

	if _, err := tx.ExecContext(ctx,
		`DELETE FROM access_grants
		 WHERE (user_id = ? AND resource_id IN (SELECT id FROM resources WHERE owner_id = ?))
		    OR (user_id = ? AND resource_id IN (SELECT id FROM resources WHERE owner_id = ?));`,
		userID, otherID, otherID, userID,
	); err != nil {
		return fmt.Errorf("repository.ConnectionRepository.Remove: grants: %w", err)
	}

	// The requests waiting on the asks below are refused like a rejected
	// prompt's (AccessRequestRepository.Reject), while the asks still read
	// pending. A hop whose ask was answered before is left as it is.
	if _, err := tx.ExecContext(ctx,
		`UPDATE hops h JOIN access_requests ar ON h.id = ar.hop_id OR h.approval_request_id = ar.id
		 SET h.status = 'denied', h.status_reason = ?, h.decision_basis = 'connection-removed'
		 WHERE h.to_user_id IN (?, ?) AND h.status = 'pending_approval'
		   AND ar.status = 'pending'
		   AND ((ar.requester_id = ? AND ar.resource_id IN (SELECT id FROM resources WHERE owner_id = ?))
		     OR (ar.requester_id = ? AND ar.resource_id IN (SELECT id FROM resources WHERE owner_id = ?)));`,
		db.NotConnected, userID, otherID, userID, otherID, otherID, userID,
	); err != nil {
		return fmt.Errorf("repository.ConnectionRepository.Remove: waiting requests: %w", err)
	}

	// approver_id stays NULL: nobody decided these asks by hand.
	if _, err := tx.ExecContext(ctx,
		`UPDATE access_requests SET status = 'rejected', decided_at = CURRENT_TIMESTAMP
		 WHERE status = 'pending'
		   AND ((requester_id = ? AND resource_id IN (SELECT id FROM resources WHERE owner_id = ?))
		     OR (requester_id = ? AND resource_id IN (SELECT id FROM resources WHERE owner_id = ?)));`,
		userID, otherID, otherID, userID,
	); err != nil {
		return fmt.Errorf("repository.ConnectionRepository.Remove: asks: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("repository.ConnectionRepository.Remove: commit: %w", err)
	}
	return nil
}

func (r *connectionRepository) Get(a, b string) (*db.Connection, error) {
	row := r.conn.QueryRowContext(
		context.Background(),
		`SELECT id, user_low, user_high, requested_by, status, created_at, accepted_at
		 FROM connections WHERE user_low = LEAST(?, ?) AND user_high = GREATEST(?, ?);`,
		a, b, a, b,
	)
	var c db.Connection
	var createdAt string
	var acceptedAt sql.NullString
	err := row.Scan(&c.ID, &c.UserLow, &c.UserHigh, &c.RequestedBy, &c.Status, &createdAt, &acceptedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repository.ConnectionRepository.Get: %w", err)
	}
	if c.CreatedAt, err = parseMySQLTime(createdAt); err != nil {
		return nil, err
	}
	if c.AcceptedAt, err = parseMySQLTimeNullable(acceptedAt); err != nil {
		return nil, err
	}
	return &c, nil
}

// AreConnected is the plan's query: the pair is ordered in SQL, so the ids
// may come in any order.
func (r *connectionRepository) AreConnected(a, b string) (bool, error) {
	var one int
	err := r.conn.QueryRowContext(
		context.Background(),
		`SELECT 1 FROM connections
		 WHERE user_low = LEAST(?, ?) AND user_high = GREATEST(?, ?) AND status = 'accepted';`,
		a, b, a, b,
	).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("repository.ConnectionRepository.AreConnected: %w", err)
	}
	return true, nil
}

func (r *connectionRepository) List(userID string) ([]*ConnectionWithUser, error) {
	rows, err := r.conn.QueryContext(
		context.Background(),
		`SELECT u.id, u.username, u.name, c.status, c.requested_by, c.created_at, c.accepted_at
		 FROM connections c
		 JOIN users u ON u.id = IF(c.user_low = ?, c.user_high, c.user_low)
		 WHERE c.user_low = ? OR c.user_high = ?
		 ORDER BY u.username;`,
		userID, userID, userID,
	)
	if err != nil {
		return nil, fmt.Errorf("repository.ConnectionRepository.List: %w", err)
	}
	defer rows.Close()

	var out []*ConnectionWithUser
	for rows.Next() {
		var c ConnectionWithUser
		var createdAt string
		var acceptedAt sql.NullString
		if err := rows.Scan(&c.UserID, &c.Username, &c.Name, &c.Status, &c.RequestedBy, &createdAt, &acceptedAt); err != nil {
			return nil, fmt.Errorf("repository.ConnectionRepository.List: %w", err)
		}
		if c.CreatedAt, err = parseMySQLTime(createdAt); err != nil {
			return nil, err
		}
		if c.AcceptedAt, err = parseMySQLTimeNullable(acceptedAt); err != nil {
			return nil, err
		}
		out = append(out, &c)
	}
	return out, rows.Err()
}

// oneRow turns an Exec result into nil, ErrNotFound (no row changed) or a
// wrapped error.
func oneRow(where string, res sql.Result, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %w", where, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("%s: %w", where, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
