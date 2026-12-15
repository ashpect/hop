package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/db"
)

// OAuthClient is a dynamically-registered MCP client (public, PKCE). Only
// non-secret data — there is no client secret.
type OAuthClient struct {
	ClientID     string
	RedirectURIs []string
	ClientName   string
	CreatedAt    time.Time
}

// OAuthCode is one issued authorization code (stored hashed).
type OAuthCode struct {
	ClientID      string
	UserID        string
	RedirectURI   string
	CodeChallenge string
	Scope         string
	Resource      string
}

// OAuthRefresh is the data behind a refresh token (stored hashed).
type OAuthRefresh struct {
	ClientID string
	UserID   string
	Scope    string
	Resource string
}

// OAuthRepository persists the OAuth authorization-server state.
type OAuthRepository interface {
	CreateClient(clientID string, redirectURIsJSON, clientName string) error
	GetClient(clientID string) (*OAuthClient, error)

	CreateCode(codeHash, clientID, userID, redirectURI, codeChallenge, scope, resource string, ttl time.Duration) error
	// ConsumeCode atomically claims a code: it returns the row and marks it
	// consumed only if it is unconsumed and unexpired. claimed=false means the
	// code was unknown, already used, or expired (replay-safe).
	ConsumeCode(codeHash string) (row *OAuthCode, claimed bool, err error)

	CreateRefresh(tokenHash, clientID, userID, scope, resource string, ttl time.Duration) error
	// UseRefresh atomically revokes a valid refresh token and returns its
	// data (rotation). ok=false => unknown, revoked, or expired.
	UseRefresh(tokenHash string) (row *OAuthRefresh, ok bool, err error)
}

type oauthRepository struct {
	conn *sql.DB
}

func NewOAuthRepository(database *db.DB) OAuthRepository {
	return &oauthRepository{conn: database.Conn()}
}

func (r *oauthRepository) CreateClient(clientID, redirectURIsJSON, clientName string) error {
	_, err := r.conn.ExecContext(
		context.Background(),
		`INSERT INTO oauth_clients (client_id, redirect_uris, client_name) VALUES (?, ?, ?);`,
		clientID, redirectURIsJSON, clientName,
	)
	return err
}

func (r *oauthRepository) GetClient(clientID string) (*OAuthClient, error) {
	row := r.conn.QueryRowContext(
		context.Background(),
		`SELECT client_id, redirect_uris, client_name, created_at FROM oauth_clients WHERE client_id = ?;`,
		clientID,
	)
	var c OAuthClient
	var urisJSON, createdAt string
	if err := row.Scan(&c.ClientID, &urisJSON, &c.ClientName, &createdAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if err := json.Unmarshal([]byte(urisJSON), &c.RedirectURIs); err != nil {
		return nil, err
	}
	var err error
	if c.CreatedAt, err = parseMySQLTime(createdAt); err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *oauthRepository) CreateCode(codeHash, clientID, userID, redirectURI, codeChallenge, scope, resource string, ttl time.Duration) error {
	_, err := r.conn.ExecContext(
		context.Background(),
		`INSERT INTO oauth_codes (code_hash, client_id, user_id, redirect_uri, code_challenge, scope, resource, expires_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, DATE_ADD(NOW(), INTERVAL ? SECOND));`,
		codeHash, clientID, userID, redirectURI, codeChallenge, scope, resource, int(ttl.Seconds()),
	)
	return err
}

func (r *oauthRepository) ConsumeCode(codeHash string) (*OAuthCode, bool, error) {
	ctx := context.Background()
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()

	var c OAuthCode
	var consumed int
	var expiresAt string
	err = tx.QueryRowContext(ctx,
		`SELECT client_id, user_id, redirect_uri, code_challenge, scope, resource, consumed, expires_at
		 FROM oauth_codes WHERE code_hash = ? FOR UPDATE;`,
		codeHash,
	).Scan(&c.ClientID, &c.UserID, &c.RedirectURI, &c.CodeChallenge, &c.Scope, &c.Resource, &consumed, &expiresAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, nil // unknown code
		}
		return nil, false, err
	}
	exp, err := parseMySQLTime(expiresAt)
	if err != nil {
		return nil, false, err
	}
	if consumed != 0 || time.Now().UTC().After(exp) {
		return nil, false, nil // replay or expired
	}
	if _, err := tx.ExecContext(ctx, `UPDATE oauth_codes SET consumed = 1 WHERE code_hash = ?;`, codeHash); err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	return &c, true, nil
}

func (r *oauthRepository) CreateRefresh(tokenHash, clientID, userID, scope, resource string, ttl time.Duration) error {
	_, err := r.conn.ExecContext(
		context.Background(),
		`INSERT INTO oauth_refresh_tokens (token_hash, client_id, user_id, scope, resource, expires_at)
		 VALUES (?, ?, ?, ?, ?, DATE_ADD(NOW(), INTERVAL ? SECOND));`,
		tokenHash, clientID, userID, scope, resource, int(ttl.Seconds()),
	)
	return err
}

func (r *oauthRepository) UseRefresh(tokenHash string) (*OAuthRefresh, bool, error) {
	ctx := context.Background()
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()

	var rt OAuthRefresh
	var revoked int
	var expiresAt string
	err = tx.QueryRowContext(ctx,
		`SELECT client_id, user_id, scope, resource, revoked, expires_at
		 FROM oauth_refresh_tokens WHERE token_hash = ? FOR UPDATE;`,
		tokenHash,
	).Scan(&rt.ClientID, &rt.UserID, &rt.Scope, &rt.Resource, &revoked, &expiresAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, err
	}
	exp, err := parseMySQLTime(expiresAt)
	if err != nil {
		return nil, false, err
	}
	if revoked != 0 || time.Now().UTC().After(exp) {
		return nil, false, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE oauth_refresh_tokens SET revoked = 1 WHERE token_hash = ?;`, tokenHash); err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	return &rt, true, nil
}
