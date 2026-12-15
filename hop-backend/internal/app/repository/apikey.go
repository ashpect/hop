package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/conscience-ai/netlayer/internal/app/db"
)

// ApiKeyRepository stores per-user API keys for the /mcp connection. Only the
// SHA-256 hash of each key is persisted (key_hash, UNIQUE); validation looks a
// presented key up by its hash. See internal/app/apikey + docs/contract.md.
type ApiKeyRepository interface {
	Create(key *db.APIKey) error
	ListByUser(userID string) ([]*db.APIKey, error)
	// GetActiveByKeyHash returns the non-revoked key with this hash, or
	// ErrNotFound (unknown or revoked) — the /mcp authentication lookup.
	GetActiveByKeyHash(keyHash string) (*db.APIKey, error)
	// Revoke marks a key dead, scoped to userID so a caller can only revoke
	// their own. Idempotent: revoking an absent/already-revoked key is success.
	Revoke(id, userID string) error
	// TouchLastUsed records liveness after a successful authentication.
	TouchLastUsed(id string) error
}

type apiKeyRepository struct {
	conn *sql.DB
}

func NewApiKeyRepository(database *db.DB) ApiKeyRepository {
	return &apiKeyRepository{conn: database.Conn()}
}

func (r *apiKeyRepository) Create(key *db.APIKey) error {
	_, err := r.conn.ExecContext(
		context.Background(),
		`INSERT INTO api_keys (id, user_id, key_hash, prefix, label) VALUES (?, ?, ?, ?, ?);`,
		key.ID, key.UserID, key.KeyHash, key.Prefix, key.Label,
	)
	return err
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
	row := r.conn.QueryRowContext(
		context.Background(),
		`SELECT id, user_id, prefix, label, created_at, last_used_at, revoked_at
		 FROM api_keys WHERE key_hash = ? AND revoked_at IS NULL;`,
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
	_, err := r.conn.ExecContext(
		context.Background(),
		`UPDATE api_keys SET revoked_at = CURRENT_TIMESTAMP
		 WHERE id = ? AND user_id = ? AND revoked_at IS NULL;`,
		id, userID,
	)
	return err
}

func (r *apiKeyRepository) TouchLastUsed(id string) error {
	_, err := r.conn.ExecContext(
		context.Background(),
		`UPDATE api_keys SET last_used_at = CURRENT_TIMESTAMP WHERE id = ?;`,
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
