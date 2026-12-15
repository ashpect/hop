package repository

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/conscience-ai/netlayer/internal/app/db"
)

// CapabilityRepository stores the receiver agent's self-reported tool
// manifest (hop_sync_capabilities — docs/contract.md). Advisory data:
// nothing in the grant check reads it.
type CapabilityRepository interface {
	// ReplaceForUser swaps the user's whole manifest for the given set
	// (re-sync semantics) in one transaction.
	ReplaceForUser(userID string, caps []db.DaemonCapability) error
	ListForUser(userID string) ([]*db.DaemonCapability, error)
}

type capabilityRepository struct {
	conn *sql.DB
}

func NewCapabilityRepository(database *db.DB) CapabilityRepository {
	return &capabilityRepository{conn: database.Conn()}
}

func (r *capabilityRepository) ReplaceForUser(userID string, caps []db.DaemonCapability) error {
	ctx := context.Background()
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("repository.CapabilityRepository.ReplaceForUser: begin: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `DELETE FROM daemon_capabilities WHERE user_id = ?;`, userID); err != nil {
		return fmt.Errorf("repository.CapabilityRepository.ReplaceForUser: delete: %w", err)
	}
	for _, c := range caps {
		// The key's collation ignores case and accents (Search and search,
		// café_menu and cafe_menu): such a twin updates the row already stored.
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO daemon_capabilities (user_id, tool_name, description, mapped_type)
			 VALUES (?, ?, ?, ?) AS new_row
			 ON DUPLICATE KEY UPDATE description = new_row.description, mapped_type = new_row.mapped_type;`,
			userID, c.ToolName, c.Description, c.MappedType,
		); err != nil {
			return fmt.Errorf("repository.CapabilityRepository.ReplaceForUser: insert %q: %w", c.ToolName, err)
		}
	}
	return tx.Commit()
}

func (r *capabilityRepository) ListForUser(userID string) ([]*db.DaemonCapability, error) {
	rows, err := r.conn.QueryContext(
		context.Background(),
		`SELECT user_id, tool_name, description, mapped_type, updated_at
		 FROM daemon_capabilities WHERE user_id = ? ORDER BY tool_name;`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*db.DaemonCapability
	for rows.Next() {
		var c db.DaemonCapability
		var desc, mapped sql.NullString
		var updatedAtStr string
		if err := rows.Scan(&c.UserID, &c.ToolName, &desc, &mapped, &updatedAtStr); err != nil {
			return nil, err
		}
		c.Description = desc.String
		c.MappedType = nullableString(mapped)
		c.UpdatedAt, err = parseMySQLTime(updatedAtStr)
		if err != nil {
			return nil, err
		}
		out = append(out, &c)
	}
	return out, rows.Err()
}
