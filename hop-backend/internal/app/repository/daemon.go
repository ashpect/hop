package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/conscience-ai/netlayer/internal/app/crypto"
	"github.com/conscience-ai/netlayer/internal/app/db"
)

// DaemonRepository is the registry of receiver daemon endpoints. Each user
// has at most one (PK on user_id), and the dispatch layer looks up the URL
// + secret here before forwarding a request (secret travels as the
// X-Hop-Secret header — see docs/daemon.md).
type DaemonRepository interface {
	UpsertDaemon(userID, endpointURL, secret, kind, adapter, mode, inboundToken, transport string) error
	GetDaemonByUserID(userID string) (*db.Daemon, error)
	TouchLastSeen(userID string) error
}

type daemonRepository struct {
	conn   *sql.DB
	cipher *crypto.Cipher
}

// NewDaemonRepository takes the at-rest Cipher: the daemon `secret` and agent
// `inbound_token` are the two values the server must present back on the wire
// (so they can't be hashed) and are sealed here on write / opened on read. A
// pass-through Cipher (dev, no ENCRYPTION_KEY) stores them plaintext.
func NewDaemonRepository(database *db.DB, cipher *crypto.Cipher) DaemonRepository {
	return &daemonRepository{conn: database.Conn(), cipher: cipher}
}

// UpsertDaemon registers (or re-registers) a user's daemon. Re-registering
// rotates the secret — the dashboard shows the new value once and the daemon
// config must be updated to match. kind is 'daemon' (hop-daemon wire contract)
// or 'agent' (bare webhook — Case A); re-registering may switch it.
// adapter/mode/inboundToken carry the connector adapter model (kind='agent');
// the service normalizes them ('generic'/'sync'/” for plain daemons).
// Re-registering clears last_seen: the old receiver's contact says nothing
// about the new one, which sets it again on its first poll or answer.
func (r *daemonRepository) UpsertDaemon(userID, endpointURL, secret, kind, adapter, mode, inboundToken, transport string) error {
	sealedSecret, err := r.cipher.Seal(secret)
	if err != nil {
		return fmt.Errorf("repository.daemonRepository.UpsertDaemon: seal secret: %w", err)
	}
	sealedToken, err := r.cipher.Seal(inboundToken)
	if err != nil {
		return fmt.Errorf("repository.daemonRepository.UpsertDaemon: seal inbound_token: %w", err)
	}
	_, err = r.conn.ExecContext(
		context.Background(),
		`INSERT INTO daemons (user_id, endpoint_url, secret, kind, adapter, mode, inbound_token, transport)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON DUPLICATE KEY UPDATE endpoint_url = VALUES(endpoint_url), secret = VALUES(secret),
		   kind = VALUES(kind), adapter = VALUES(adapter), mode = VALUES(mode),
		   inbound_token = VALUES(inbound_token), transport = VALUES(transport), last_seen = NULL;`,
		userID, endpointURL, sealedSecret, kind, adapter, mode, sealedToken, transport,
	)
	return err
}

// GetDaemonByUserID returns the full daemon row (including the secret — the
// dispatch layer needs both URL and X-Hop-Secret in one lookup).
func (r *daemonRepository) GetDaemonByUserID(userID string) (*db.Daemon, error) {
	row := r.conn.QueryRowContext(
		context.Background(),
		`SELECT user_id, endpoint_url, secret, kind, adapter, mode, inbound_token, transport,
		        last_seen, updated_at
		 FROM daemons WHERE user_id = ?;`,
		userID,
	)
	var d db.Daemon
	var lastSeen sql.NullString
	var updatedAtStr string
	if err := row.Scan(&d.UserID, &d.EndpointURL, &d.Secret, &d.Kind, &d.Adapter, &d.Mode, &d.InboundToken, &d.Transport,
		&lastSeen, &updatedAtStr); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	// Decrypt the two presented-secret columns (legacy plaintext passes
	// through unchanged — see crypto.Cipher.Open).
	var err error
	if d.Secret, err = r.cipher.Open(d.Secret); err != nil {
		return nil, fmt.Errorf("repository.daemonRepository.GetDaemonByUserID: open secret: %w", err)
	}
	if d.InboundToken, err = r.cipher.Open(d.InboundToken); err != nil {
		return nil, fmt.Errorf("repository.daemonRepository.GetDaemonByUserID: open inbound_token: %w", err)
	}
	d.LastSeen, err = parseMySQLTimeNullable(lastSeen)
	if err != nil {
		return nil, err
	}
	d.UpdatedAt, err = parseMySQLTime(updatedAtStr)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// TouchLastSeen is called after a successful dispatch to record liveness.
// It also creates the row if missing (the row may exist from UpsertDaemon
// without ever having been touched).
func (r *daemonRepository) TouchLastSeen(userID string) error {
	_, err := r.conn.ExecContext(
		context.Background(),
		`UPDATE daemons SET last_seen = CURRENT_TIMESTAMP WHERE user_id = ?;`,
		userID,
	)
	return err
}
