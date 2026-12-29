package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/conscience-ai/netlayer/internal/app/db"
)

// ApiKeyRepository stores per-user API keys for the /mcp connection. Only the
// SHA-256 hash of each key is persisted (key_hash, UNIQUE); validation looks a
// presented key up by its hash. See internal/app/apikey + docs/contract.md.
type ApiKeyRepository interface {
	// Create stores a key. One with a label, made with a device's credential,
	// takes the place of the device's key with the same label: its client
	// connects one agent again, and may have lost sight of the key it made
	// before.
	Create(key *db.APIKey) error
	ListByUser(userID string) ([]*db.APIKey, error)
	// GetActiveByKeyHash returns the non-revoked key with this hash, or
	// ErrNotFound (unknown, revoked, or made by a device that was removed):
	// the /mcp authentication lookup.
	GetActiveByKeyHash(keyHash string) (*db.APIKey, error)
	// Revoke marks a key dead, scoped to userID so a caller can only revoke
	// their own: ErrNotFound when the user has no such key. One revoked already
	// is success.
	Revoke(id, userID string) error
	// TouchLastUsed records liveness after a successful authentication, at
	// most once every 10 seconds: a task's poll authenticates twice.
	TouchLastUsed(id string) error
}

type apiKeyRepository struct {
	conn *sql.DB
}

func NewApiKeyRepository(database *db.DB) ApiKeyRepository {
	return &apiKeyRepository{conn: database.Conn()}
}

func (r *apiKeyRepository) Create(key *db.APIKey) error {
	return inTx(r.conn, "repository.ApiKeyRepository.Create", func(ctx context.Context, tx *sql.Tx) error {
		if key.DeviceID != "" && key.Label != "" {
			if _, err := tx.ExecContext(ctx,
				`UPDATE api_keys SET revoked_at = NOW() WHERE device_id = ? AND label = ? AND revoked_at IS NULL;`,
				key.DeviceID, key.Label); err != nil {
				return fmt.Errorf("repository.ApiKeyRepository.Create: older: %w", err)
			}
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO api_keys (id, user_id, key_hash, prefix, label, device_id) VALUES (?, ?, ?, ?, ?, ?);`,
			key.ID, key.UserID, key.KeyHash, key.Prefix, key.Label, nullStr(key.DeviceID)); err != nil {
			return fmt.Errorf("repository.ApiKeyRepository.Create: %w", err)
		}
		return nil
	})
}

func (r *apiKeyRepository) ListByUser(userID string) ([]*db.APIKey, error) {
	rows, err := r.conn.QueryContext(
		context.Background(),
		`SELECT id, user_id, prefix, label, created_at, last_used_at, revoked_at
		 FROM api_keys WHERE user_id = ? ORDER BY created_at DESC;`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var keys []*db.APIKey
	for rows.Next() {
		k, err := scanKey(rows)
		if err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

func (r *apiKeyRepository) GetActiveByKeyHash(keyHash string) (*db.APIKey, error) {
	// DeviceRepository.Remove and SignOut revoke a device's keys; the NOT
	// EXISTS also refuses one its credential made in the moment before that commit.
	// ponytail: such a key of a signed out device works again once the device signs in again; Hop's client removes the Claude Code entry that holds it when it signs out. Revoke them in Renew if another client keeps them.
	row := r.conn.QueryRowContext(
		context.Background(),
		`SELECT k.id, k.user_id, k.prefix, k.label, k.created_at, k.last_used_at, k.revoked_at
		 FROM api_keys k WHERE k.key_hash = ? AND k.revoked_at IS NULL
		   AND NOT EXISTS (SELECT 1 FROM devices d WHERE d.id = k.device_id
		     AND (d.removed_at IS NOT NULL OR d.token_hash LIKE 'signed out %'));`,
		keyHash,
	)
	k, err := scanKey(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return k, nil
}

func (r *apiKeyRepository) Revoke(id, userID string) error {
	var one int
	err := r.conn.QueryRowContext(context.Background(),
		`SELECT 1 FROM api_keys WHERE id = ? AND user_id = ?;`, id, userID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("repository.ApiKeyRepository.Revoke: %w", err)
	}
	if _, err := r.conn.ExecContext(
		context.Background(),
		`UPDATE api_keys SET revoked_at = CURRENT_TIMESTAMP
		 WHERE id = ? AND user_id = ? AND revoked_at IS NULL;`,
		id, userID,
	); err != nil {
		return fmt.Errorf("repository.ApiKeyRepository.Revoke: %w", err)
	}
	return nil
}

func (r *apiKeyRepository) TouchLastUsed(id string) error {
	_, err := r.conn.ExecContext(
		context.Background(),
		`UPDATE api_keys SET last_used_at = CURRENT_TIMESTAMP
		 WHERE id = ? AND (last_used_at IS NULL OR last_used_at < NOW() - INTERVAL 10 SECOND);`,
		id,
	)
	return err
}

// scanRow is the subset of *sql.Row / *sql.Rows used by scanKey.
type scanRow interface{ Scan(dest ...any) error }

func scanKey(row scanRow) (*db.APIKey, error) {
	var k db.APIKey
	var createdAt string
	var lastUsed, revoked sql.NullString
	if err := row.Scan(&k.ID, &k.UserID, &k.Prefix, &k.Label, &createdAt, &lastUsed, &revoked); err != nil {
		return nil, err
	}
	var err error
	if k.CreatedAt, err = parseMySQLTime(createdAt); err != nil {
		return nil, err
	}
	if k.LastUsedAt, err = parseMySQLTimeNullable(lastUsed); err != nil {
		return nil, err
	}
	if k.RevokedAt, err = parseMySQLTimeNullable(revoked); err != nil {
		return nil, err
	}
	return &k, nil
}
