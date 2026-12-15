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
	// GetUserByClerkID resolves an external Clerk identity (the token's `sub`)
	// to the hop account linked to it. Returns ErrNotFound when no account is
	// linked yet — that's the signal to run the pick-a-username signup step,
	// not a failure.
	GetUserByClerkID(clerkUserID string) (*db.User, error)

	// UpdateProfile overwrites only the fields passed non-nil (name, timezone
	// — the PUT /me surface). All-nil is a no-op.
	UpdateProfile(userID string, name, timezone *string) error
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

// AddUser creates a new user in the database. An empty ClerkUserID or Email is
// stored as NULL, never "": both columns carry a UNIQUE index and MySQL treats
// NULLs as distinct, so "" would let exactly one account without one exist.
func (r *userRepository) AddUser(u *db.User) (*db.User, error) {
	clerkID := sql.NullString{String: u.ClerkUserID, Valid: u.ClerkUserID != ""}
	email := sql.NullString{String: u.Email, Valid: u.Email != ""}
	_, err := r.conn.ExecContext(
		context.Background(),
		`INSERT INTO users (id, username, name, email, password, clerk_user_id, created_at) VALUES (?,?,?,?,?,?,?);`,
		u.ID, u.Username, u.Name, email, u.Password, clerkID, u.CreatedAt,
	)
	if err != nil {
		return nil, err
	}

	// Return the created user (without password for security)
	createdUser := *u
	createdUser.Password = ""
	return &createdUser, nil
}

// userColumns is the shared SELECT list; scanUserRow keeps the three lookups
// reading the same shape (email and clerk_user_id are NULLable — hence the
// NullStrings).
const userColumns = `id, username, name, email, password, timezone, clerk_user_id, created_at`

func scanUserRow(row *sql.Row) (*db.User, error) {
	var u db.User
	var email, clerkID sql.NullString
	var createdAtStr string
	if err := row.Scan(&u.ID, &u.Username, &u.Name, &email, &u.Password,
		&u.Timezone, &clerkID, &createdAtStr); err != nil {
		return nil, err
	}
	u.Email = email.String
	u.ClerkUserID = clerkID.String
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

// GetUserByClerkID resolves a Clerk `sub` to the linked hop account.
// ErrNotFound (not sql.ErrNoRows) when nothing is linked — the caller
// branches on it to start the pick-a-username signup step.
func (r *userRepository) GetUserByClerkID(clerkUserID string) (*db.User, error) {
	if strings.TrimSpace(clerkUserID) == "" {
		return nil, ErrNotFound
	}
	u, err := scanUserRow(r.conn.QueryRowContext(
		context.Background(),
		`SELECT `+userColumns+` FROM users WHERE clerk_user_id = ?;`,
		clerkUserID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repository.UserRepository.GetUserByClerkID: %w", err)
	}
	return u, nil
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
func (r *userRepository) UpdateProfile(userID string, name, timezone *string) error {
	set := make([]string, 0, 2)
	args := make([]any, 0, 3)
	if name != nil {
		set = append(set, "name = ?")
		args = append(args, *name)
	}
	if timezone != nil {
		set = append(set, "timezone = ?")
		args = append(args, *timezone)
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
