package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/db"
)

// PairingCode is one device-flow-style pairing row. The plaintext code is
// never stored — only CodeHash (SHA-256). See internal/app/pairing.
type PairingCode struct {
	ID        string
	UserID    string
	Status    string // pending | claimed | expired
	APIKeyID  *string
	CreatedAt time.Time
	ExpiresAt time.Time
	ClaimedAt *time.Time
}

// PairingRepository persists short-lived pairing codes for the connect flow.
type PairingRepository interface {
	// Create inserts a pending code with a SQL-computed expiry (NOW()+ttl),
	// keeping the time invariant (never a Go-side timestamp vs NOW()).
	Create(id, userID, codeHash string, ttl time.Duration) error
	// GetByHash returns a code row by its hash, or ErrNotFound.
	GetByHash(codeHash string) (*PairingCode, error)
	// GetByID returns a code row by id scoped to its owner (status polling).
	GetByID(id, userID string) (*PairingCode, error)
	// Claim flips a pending, unexpired code to claimed and stores the key it
	// makes, in one transaction: the key exists only when the claim won.
	// Returns claimed=false, and stores nothing, when the code was already
	// claimed, expired, or unknown.
	Claim(codeHash string, key *db.APIKey) (claimed bool, err error)
}

type pairingRepository struct {
	conn *sql.DB
}

func NewPairingRepository(database *db.DB) PairingRepository {
	return &pairingRepository{conn: database.Conn()}
}

func (r *pairingRepository) Create(id, userID, codeHash string, ttl time.Duration) error {
	_, err := r.conn.ExecContext(
		context.Background(),
		`INSERT INTO pairing_codes (id, user_id, code_hash, expires_at)
		 VALUES (?, ?, ?, DATE_ADD(NOW(), INTERVAL ? SECOND));`,
		id, userID, codeHash, int(ttl.Seconds()),
	)
	return err
}

func (r *pairingRepository) GetByHash(codeHash string) (*PairingCode, error) {
	return r.scanOne(`WHERE code_hash = ?`, codeHash)
}

func (r *pairingRepository) GetByID(id, userID string) (*PairingCode, error) {
	return r.scanOne(`WHERE id = ? AND user_id = ?`, id, userID)
}

func (r *pairingRepository) scanOne(where string, args ...any) (*PairingCode, error) {
	row := r.conn.QueryRowContext(
		context.Background(),
		`SELECT id, user_id, status, api_key_id, created_at, expires_at, claimed_at
		 FROM pairing_codes `+where+`;`,
		args...,
	)
	var p PairingCode
	var apiKeyID, claimedAt sql.NullString
	var createdAt, expiresAt string
	if err := row.Scan(&p.ID, &p.UserID, &p.Status, &apiKeyID, &createdAt, &expiresAt, &claimedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	p.APIKeyID = nullableString(apiKeyID)
	var err error
	if p.CreatedAt, err = parseMySQLTime(createdAt); err != nil {
		return nil, err
	}
	if p.ExpiresAt, err = parseMySQLTime(expiresAt); err != nil {
		return nil, err
	}
	if p.ClaimedAt, err = parseMySQLTimeNullable(claimedAt); err != nil {
		return nil, err
	}
	return &p, nil
}

// Claim's conditional UPDATE is the single-use guard: a second claim waits on
// the row's lock, then matches nothing. The key's INSERT runs only after the
// flip landed, and both commit together.
func (r *pairingRepository) Claim(codeHash string, key *db.APIKey) (bool, error) {
	ctx := context.Background()
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("repository.pairingRepository.Claim: begin: %w", err)
	}
	defer tx.Rollback() // a no-op after Commit
	res, err := tx.ExecContext(ctx,
		`UPDATE pairing_codes
		 SET status = 'claimed', api_key_id = ?, claimed_at = NOW()
		 WHERE code_hash = ? AND status = 'pending' AND expires_at > NOW();`,
		key.ID, codeHash,
	)
	if err != nil {
		return false, fmt.Errorf("repository.pairingRepository.Claim: flip: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("repository.pairingRepository.Claim: flip: %w", err)
	}
	if n != 1 {
		return false, nil // claimed, expired or unknown: the rollback stores nothing
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO api_keys (id, user_id, key_hash, prefix, label) VALUES (?, ?, ?, ?, ?);`,
		key.ID, key.UserID, key.KeyHash, key.Prefix, key.Label,
	); err != nil {
		return false, fmt.Errorf("repository.pairingRepository.Claim: key: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("repository.pairingRepository.Claim: commit: %w", err)
	}
	return true, nil
}
