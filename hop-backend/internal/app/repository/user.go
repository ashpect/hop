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

// UserRepository defines the interface for user-related database operations
type UserRepository interface {
	AddUser(u *db.User) (*db.User, error)
	GetUserByUsername(username string) (*db.User, error)
	GetUserIDByUsername(username string) (string, error)
	GetUserByID(id string) (*db.User, error)
	// GetUserByGoogleSub finds the account linked to a Google account (the
	// ID token's sub), case counted. ErrNotFound when none is.
	GetUserByGoogleSub(sub string) (*db.User, error)
	// GetUserByEmail finds the account whose email the database's collation
	// takes as email (case and accents ignored), or ErrNotFound. The caller
	// decides what counts as the same email.
	GetUserByEmail(email string) (*db.User, error)
	// LinkGoogleSub links a Google account to an account that has none. false
	// when no row changed: the account has one already, or is gone. A sub
	// that another account has answers MySQL's duplicate key error.
	LinkGoogleSub(userID, sub string) (bool, error)

	// UpdateProfile overwrites only the fields passed non-nil (name, timezone,
	// max_open — the PUT /me surface). All-nil is a no-op.
	UpdateProfile(userID string, name, timezone *string, maxOpen *int) error
}

// userRepository implements UserRepository
type userRepository struct {
	conn *sql.DB
}

// NewUserRepository creates a new user repository
func NewUserRepository(database *db.DB) UserRepository {
	return &userRepository{
		conn: database.Conn(),
	}
}

// AddUser creates a new user in the database. An empty GoogleSub or Email is
// stored as NULL, never "": both columns carry a UNIQUE index and MySQL treats
// NULLs as distinct, so "" would let exactly one account without one exist.
func (r *userRepository) AddUser(u *db.User) (*db.User, error) {
	googleSub := sql.NullString{String: u.GoogleSub, Valid: u.GoogleSub != ""}
	email := sql.NullString{String: u.Email, Valid: u.Email != ""}
	_, err := r.conn.ExecContext(
		context.Background(),
		`INSERT INTO users (id, username, name, email, password, google_sub, created_at) VALUES (?,?,?,?,?,?,?);`,
		u.ID, u.Username, u.Name, email, u.Password, googleSub, u.CreatedAt,
	)
	if err != nil {
		return nil, err
	}

	// Return the created user (without password for security)
	createdUser := *u
	createdUser.Password = ""
	return &createdUser, nil
}

// userColumns is the shared SELECT list; scanUserRow keeps the lookups
// reading the same shape (email and google_sub may be NULL, hence the
// NullStrings).
const userColumns = `id, username, name, email, password, timezone, google_sub, COALESCE(max_open, 0), created_at`

func scanUserRow(row *sql.Row) (*db.User, error) {
	var u db.User
	var email, googleSub sql.NullString
	var createdAtStr string
	if err := row.Scan(&u.ID, &u.Username, &u.Name, &email, &u.Password,
		&u.Timezone, &googleSub, &u.MaxOpen, &createdAtStr); err != nil {
		return nil, err
	}
	u.Email = email.String
	u.GoogleSub = googleSub.String
	// Parse the MySQL timestamp string to time.Time (the DSN sets no
	// parseTime; the session zone is pinned UTC).
	var err error
	u.CreatedAt, err = time.Parse("2006-01-02 15:04:05", createdAtStr)
	if err != nil {
		// Try alternative format with microseconds
		u.CreatedAt, err = time.Parse("2006-01-02 15:04:05.000000", createdAtStr)
		if err != nil {
			return nil, fmt.Errorf("failed to parse created_at: %v", err)
		}
	}
	return &u, nil
}

// GetUserByUsername retrieves a user by username from the database
func (r *userRepository) GetUserByUsername(username string) (*db.User, error) {
	return scanUserRow(r.conn.QueryRowContext(
		context.Background(),
		`SELECT `+userColumns+` FROM users WHERE username = ?;`,
		username,
	))
}

// GetUserByGoogleSub finds the account linked to a Google account, or
// ErrNotFound. The column's collation is binary, so case counts.
func (r *userRepository) GetUserByGoogleSub(sub string) (*db.User, error) {
	if sub == "" {
		return nil, ErrNotFound
	}
	return r.getOne("GetUserByGoogleSub", `google_sub = ?`, sub)
}

// GetUserByEmail finds the account the email column's collation matches to
// email, or ErrNotFound.
func (r *userRepository) GetUserByEmail(email string) (*db.User, error) {
	if email == "" {
		return nil, ErrNotFound
	}
	return r.getOne("GetUserByEmail", `email = ?`, email)
}

// getOne reads the one account where holds, or ErrNotFound.
func (r *userRepository) getOne(what, where string, arg string) (*db.User, error) {
	u, err := scanUserRow(r.conn.QueryRowContext(context.Background(),
		`SELECT `+userColumns+` FROM users WHERE `+where+`;`, arg))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repository.UserRepository.%s: %w", what, err)
	}
	return u, nil
}

// LinkGoogleSub sets google_sub on an account that has none.
func (r *userRepository) LinkGoogleSub(userID, sub string) (bool, error) {
	res, err := r.conn.ExecContext(context.Background(),
		`UPDATE users SET google_sub = ? WHERE id = ? AND google_sub IS NULL;`, sub, userID)
	if err != nil {
		return false, fmt.Errorf("repository.UserRepository.LinkGoogleSub: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("repository.UserRepository.LinkGoogleSub: %w", err)
	}
	return n == 1, nil
}

func (r *userRepository) GetUserIDByUsername(username string) (string, error) {
	row := r.conn.QueryRowContext(
		context.Background(),
		`SELECT id FROM users WHERE username = ?;`,
		username,
	)
	var id string
	err := row.Scan(&id)
	if err != nil {
		return "", err
	}
	return id, nil
}

// GetUserByID retrieves a user by ID from the database
func (r *userRepository) GetUserByID(id string) (*db.User, error) {
	return scanUserRow(r.conn.QueryRowContext(
		context.Background(),
		`SELECT `+userColumns+` FROM users WHERE id = ?;`,
		id,
	))
}

// UpdateProfile overwrites only the non-nil fields. Column list is fixed —
// the placeholders vary, the identifiers never come from input.
func (r *userRepository) UpdateProfile(userID string, name, timezone *string, maxOpen *int) error {
	set := make([]string, 0, 3)
	args := make([]any, 0, 4)
	if name != nil {
		set = append(set, "name = ?")
		args = append(args, *name)
	}
	if timezone != nil {
		set = append(set, "timezone = ?")
		args = append(args, *timezone)
	}
	if maxOpen != nil {
		set = append(set, "max_open = ?")
		args = append(args, *maxOpen)
	}
	if len(set) == 0 {
		return nil
	}
	args = append(args, userID)
	_, err := r.conn.ExecContext(
		context.Background(),
		`UPDATE users SET `+strings.Join(set, ", ")+` WHERE id = ?;`,
		args...,
	)
	if err != nil {
		return fmt.Errorf("repository.UserRepository.UpdateProfile: %w", err)
	}
	return nil
}
