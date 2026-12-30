package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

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
	LastAskedAt *time.Time // the newest request the other person sent the user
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
	// one's rules about the other, the grants, the requests that have not run,
	// and the results not handed over yet. ErrNotFound, with nothing changed,
	// when the two are not connected.
	Remove(userID, otherID string) error
	// Get returns the pair's row, or ErrNotFound.
	Get(a, b string) (*db.Connection, error)
	AreConnected(a, b string) (bool, error)
	// Named lists the user's accepted connections whose username is the text, or
	// unless username is set, whose name or a word of it is, by username. The
	// columns compare them, so capitals and accents do not count, as for a username.
	Named(userID, text string, username bool) ([]*db.User, error)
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

// Remove clears both directions in one transaction, tried up to three times
// while MySQL reports a deadlock (decision 28): the connection row first, so
// a rule being saved or a request being decided, which reads that row with a
// shared lock, either commits first and is met here or finds no connection;
// then each one's rules about the other; then the requests between the two
// that have not run, and the results not handed over; then the grants each
// holds on the other's resources.
func (r *connectionRepository) Remove(userID, otherID string) error {
	return inTx(r.conn, "repository.ConnectionRepository.Remove", func(ctx context.Context, tx *sql.Tx) error {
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
		between := `(r.asker_id = ? AND r.owner_id = ?) OR (r.asker_id = ? AND r.owner_id = ?)`
		if err := deny(ctx, tx, "connection_removed", between, userID, otherID, otherID, userID); err != nil {
			return fmt.Errorf("repository.ConnectionRepository.Remove: requests: %w", err)
		}
		if err := withhold(ctx, tx, "connection_removed", between, userID, otherID, otherID, userID); err != nil {
			return fmt.Errorf("repository.ConnectionRepository.Remove: %w", err)
		}
		if _, err := endAs(ctx, tx, "connection_removed",
			`(g.owner_id = ? AND g.holder_id = ?) OR (g.owner_id = ? AND g.holder_id = ?)`,
			userID, otherID, otherID, userID); err != nil {
			return fmt.Errorf("repository.ConnectionRepository.Remove: grants: %w", err)
		}
		return nil
	})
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

func (r *connectionRepository) AreConnected(a, b string) (bool, error) {
	ok, err := areConnected(context.Background(), r.conn, a, b, "")
	if err != nil {
		return false, fmt.Errorf("repository.ConnectionRepository.AreConnected: %w", err)
	}
	return ok, nil
}

// areConnected is the plan's query, with lock "FOR SHARE" inside a
// transaction: the pair is ordered in SQL, so the ids may come in any order.
func areConnected(ctx context.Context, ex execer, a, b, lock string) (bool, error) {
	var one int
	err := ex.QueryRowContext(ctx,
		`SELECT 1 FROM connections
		 WHERE user_low = LEAST(?, ?) AND user_high = GREATEST(?, ?) AND status = 'accepted' `+lock+`;`,
		a, b, a, b,
	).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (r *connectionRepository) Named(userID, text string, username bool) ([]*db.User, error) {
	if strings.ContainsAny(text, `%_\`) { // a name holds none of them, and LIKE would read them
		username = true
	}
	// LIKE and not LOCATE, which on MySQL 8.4 does not find "José" for "jose".
	rows, err := r.conn.QueryContext(context.Background(),
		`SELECT u.id, u.username, u.name FROM connections c
		 JOIN users u ON u.id = IF(c.user_low = ?, c.user_high, c.user_low)
		 WHERE (c.user_low = ? OR c.user_high = ?) AND c.status = 'accepted'
		   AND (u.username = ? OR NOT ? AND CONCAT(' ', u.name, ' ') LIKE CONCAT('% ', ?, ' %'))
		 ORDER BY u.username;`, userID, userID, userID, text, username, text)
	if err != nil {
		return nil, fmt.Errorf("repository.ConnectionRepository.Named: %w", err)
	}
	defer rows.Close()
	var out []*db.User
	for rows.Next() {
		var u db.User
		if err := rows.Scan(&u.ID, &u.Username, &u.Name); err != nil {
			return nil, fmt.Errorf("repository.ConnectionRepository.Named: %w", err)
		}
		out = append(out, &u)
	}
	return out, rows.Err()
}

func (r *connectionRepository) List(userID string) ([]*ConnectionWithUser, error) {
	rows, err := r.conn.QueryContext(
		context.Background(),
		`SELECT u.id, u.username, u.name, c.status, c.requested_by, c.created_at, c.accepted_at,
		        (SELECT UNIX_TIMESTAMP(MAX(q.created_at)) FROM requests q
		         WHERE q.asker_id = u.id AND q.owner_id = ? AND (q.reason IS NULL OR q.reason <> 'not_connected'))
		 FROM connections c
		 JOIN users u ON u.id = IF(c.user_low = ?, c.user_high, c.user_low)
		 WHERE c.user_low = ? OR c.user_high = ?
		 ORDER BY u.username;`,
		userID, userID, userID, userID,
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
		var asked sql.NullInt64
		if err := rows.Scan(&c.UserID, &c.Username, &c.Name, &c.Status, &c.RequestedBy, &createdAt, &acceptedAt, &asked); err != nil {
			return nil, fmt.Errorf("repository.ConnectionRepository.List: %w", err)
		}
		if c.CreatedAt, err = parseMySQLTime(createdAt); err != nil {
			return nil, err
		}
		if c.AcceptedAt, err = parseMySQLTimeNullable(acceptedAt); err != nil {
			return nil, err
		}
		c.LastAskedAt = unixTime(asked)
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
