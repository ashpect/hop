package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/db"
)

// DeviceCode is one CLI-login handshake row (internal/app/device). Neither
// secret is stored in the clear: UserCodeHash is the SHA-256 of the human
// HOP-XXXXXX code, DeviceSecretHash the SHA-256 of the 32-byte secret only the
// waiting CLI holds. UserID is NULL until someone approves the code — that
// approval is what binds an account to the pending login.
type DeviceCode struct {
	ID               string
	UserCodeHash     string
	DeviceSecretHash string
	Status           string // pending | approved | denied | claimed | expired
	UserID           *string
	Hostname         string
	StartedFrom      string // auth.ClientAddr of the start; "" before the column was there
	CreatedAt        time.Time
	ExpiresAt        time.Time
	ApprovedAt       *time.Time
}

// DeviceCodeRepository persists the short-lived CLI-login codes. Every
// state-changing method is a CONDITIONAL update that also re-checks the TTL in
// SQL, so expiry does not wait for the janitor: a row simply stops being
// actionable at expires_at, whichever way it is touched. The janitor deletes it
// an hour later (RequestRepository.Sweep).
type DeviceCodeRepository interface {
	// Create inserts a pending row with a SQL-computed expiry (NOW()+ttl),
	// keeping the time invariant (never a Go-side timestamp vs NOW()).
	Create(id, userCodeHash, deviceSecretHash, hostname, startedFrom string, ttl time.Duration) error
	// GetByUserCodeHash returns a row by the human code's hash, or ErrNotFound.
	// Used by the browser-side routes, which see the code but never the secret.
	GetByUserCodeHash(userCodeHash string) (*DeviceCode, error)
	// GetByHashes returns a row only when BOTH credentials match it — the
	// waiting CLI's poll. A wrong secret is indistinguishable from a wrong
	// code (ErrNotFound), so polling leaks nothing about codes it doesn't own.
	GetByHashes(userCodeHash, deviceSecretHash string) (*DeviceCode, error)
	// Decide flips a pending, unexpired row to approved (binding userID) or
	// denied. ok=false means it was already decided, claimed, or expired — the
	// caller re-reads to say which.
	Decide(userCodeHash, userID, status string) (ok bool, err error)
	// Claim atomically flips an approved, unexpired row to claimed and returns
	// the bound user. Single-use: exactly one of two racing polls sees
	// claimed=true, so exactly one token is ever minted per code.
	Claim(userCodeHash, deviceSecretHash string) (userID string, claimed bool, err error)
}

type deviceCodeRepository struct {
	conn *sql.DB
}

func NewDeviceCodeRepository(database *db.DB) DeviceCodeRepository {
	return &deviceCodeRepository{conn: database.Conn()}
}

func (r *deviceCodeRepository) Create(id, userCodeHash, deviceSecretHash, hostname, startedFrom string, ttl time.Duration) error {
	_, err := r.conn.ExecContext(
		context.Background(),
		`INSERT INTO device_codes (id, user_code_hash, device_secret_hash, hostname, started_from, expires_at)
		 VALUES (?, ?, ?, ?, ?, DATE_ADD(NOW(), INTERVAL ? SECOND));`,
		id, userCodeHash, deviceSecretHash, hostname, startedFrom, int(ttl.Seconds()),
	)
	return err
}

func (r *deviceCodeRepository) GetByUserCodeHash(userCodeHash string) (*DeviceCode, error) {
	return r.scanOne(`WHERE user_code_hash = ?`, userCodeHash)
}

func (r *deviceCodeRepository) GetByHashes(userCodeHash, deviceSecretHash string) (*DeviceCode, error) {
	return r.scanOne(`WHERE user_code_hash = ? AND device_secret_hash = ?`, userCodeHash, deviceSecretHash)
}

func (r *deviceCodeRepository) scanOne(where string, args ...any) (*DeviceCode, error) {
	row := r.conn.QueryRowContext(
		context.Background(),
		`SELECT id, user_code_hash, device_secret_hash, status, user_id, hostname, started_from,
		        created_at, expires_at, approved_at
		 FROM device_codes `+where+`;`,
		args...,
	)
	var d DeviceCode
	var userID, approvedAt sql.NullString
	var createdAt, expiresAt string
	if err := row.Scan(&d.ID, &d.UserCodeHash, &d.DeviceSecretHash, &d.Status, &userID,
		&d.Hostname, &d.StartedFrom, &createdAt, &expiresAt, &approvedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	d.UserID = nullableString(userID)
	var err error
	if d.CreatedAt, err = parseMySQLTime(createdAt); err != nil {
		return nil, err
	}
	if d.ExpiresAt, err = parseMySQLTime(expiresAt); err != nil {
		return nil, err
	}
	if d.ApprovedAt, err = parseMySQLTimeNullable(approvedAt); err != nil {
		return nil, err
	}
	return &d, nil
}

func (r *deviceCodeRepository) Decide(userCodeHash, userID, status string) (bool, error) {
	// user_id is bound on BOTH decisions: a denial is worth attributing, and
	// binding it costs nothing since a denied row can never be claimed.
	res, err := r.conn.ExecContext(
		context.Background(),
		`UPDATE device_codes
		 SET status = ?, user_id = ?, approved_at = NOW()
		 WHERE user_code_hash = ? AND status = 'pending' AND expires_at > NOW();`,
		status, userID, userCodeHash,
	)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

func (r *deviceCodeRepository) Claim(userCodeHash, deviceSecretHash string) (string, bool, error) {
	// Read the bound owner first (the token must be minted for them), but the
	// authoritative single-use guard is the conditional UPDATE below.
	var userID sql.NullString
	err := r.conn.QueryRowContext(
		context.Background(),
		`SELECT user_id FROM device_codes WHERE user_code_hash = ? AND device_secret_hash = ?;`,
		userCodeHash, deviceSecretHash,
	).Scan(&userID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, ErrNotFound
		}
		return "", false, err
	}
	res, err := r.conn.ExecContext(
		context.Background(),
		`UPDATE device_codes
		 SET status = 'claimed'
		 WHERE user_code_hash = ? AND device_secret_hash = ?
		   AND status = 'approved' AND expires_at > NOW();`,
		userCodeHash, deviceSecretHash,
	)
	if err != nil {
		return "", false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return "", false, err
	}
	return userID.String, n == 1, nil
}
