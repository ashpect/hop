package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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

// OAuthRequest is a sign in that waits for its person on the app's Allow page
// (stored under the hash of its id). Live is false once it was answered or its
// time ran out.
type OAuthRequest struct {
	ClientID      string
	ClientName    string
	RedirectURI   string
	CodeChallenge string
	Scope         string
	Resource      string
	State         string
	Live          bool
}

// OAuthRepository persists the OAuth authorization-server state.
type OAuthRepository interface {
	CreateClient(clientID string, redirectURIsJSON, clientName string) error
	GetClient(clientID string) (*OAuthClient, error)

	CreateRequest(idHash string, q *OAuthRequest, ttl time.Duration) error
	// GetRequest returns a sign in's request, live or not, or ErrNotFound.
	GetRequest(idHash string) (*OAuthRequest, error)
	// AnswerRequest answers a live request, once: with a codeHash the person
	// userID allows it, and the code is stored with the answer; with "" they
	// deny it. A request that is not live is returned and changes nothing.
	AnswerRequest(idHash, codeHash, userID string, codeTTL time.Duration) (*OAuthRequest, error)

	// ExchangeCode atomically swaps a code for a refresh token and opens the
	// person's web agent. ok=false means the code was unknown, already used, or
	// expired (replay-safe), or that good, which says whether it is the
	// caller's, refused it: such a code is used up all the same.
	ExchangeCode(codeHash, refreshHash string, refreshTTL time.Duration, good func(*OAuthCode) bool) (row *OAuthCode, ok bool, err error)

	// RotateRefresh atomically revokes a valid refresh token, stores the next
	// one in its place, and returns its data. ok=false => unknown, revoked,
	// expired, or its web agent was disconnected. One of another client is
	// revoked and returned, and gets no next one.
	RotateRefresh(tokenHash, clientID, nextHash string, ttl time.Duration) (row *OAuthRefresh, ok bool, err error)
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

// ponytail: anyone can start a sign in and old rows stay, as in device_codes;
// sweep them with the janitor if the table grows.
func (r *oauthRepository) CreateRequest(idHash string, q *OAuthRequest, ttl time.Duration) error {
	_, err := r.conn.ExecContext(
		context.Background(),
		`INSERT INTO oauth_requests (id_hash, client_id, redirect_uri, code_challenge, scope, resource, state, expires_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, DATE_ADD(NOW(), INTERVAL ? SECOND));`,
		idHash, q.ClientID, q.RedirectURI, q.CodeChallenge, q.Scope, q.Resource, []byte(q.State), int(ttl.Seconds()),
	)
	return err
}

func (r *oauthRepository) GetRequest(idHash string) (*OAuthRequest, error) {
	return getRequest(context.Background(), r.conn, idHash, "")
}

// getRequest reads a request, with lock "FOR UPDATE OF q" inside a transaction.
func getRequest(ctx context.Context, ex execer, idHash, lock string) (*OAuthRequest, error) {
	var q OAuthRequest
	err := ex.QueryRowContext(ctx,
		`SELECT q.client_id, c.client_name, q.redirect_uri, q.code_challenge, q.scope, q.resource, q.state,
		        q.used_at IS NULL AND q.expires_at > NOW()
		 FROM oauth_requests q JOIN oauth_clients c ON c.client_id = q.client_id WHERE q.id_hash = ? `+lock+`;`, idHash,
	).Scan(&q.ClientID, &q.ClientName, &q.RedirectURI, &q.CodeChallenge, &q.Scope, &q.Resource, &q.State, &q.Live)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repository.OAuthRepository: request: %w", err)
	}
	return &q, nil
}

func (r *oauthRepository) AnswerRequest(idHash, codeHash, userID string, codeTTL time.Duration) (q *OAuthRequest, err error) {
	err = inTx(r.conn, "repository.OAuthRepository.AnswerRequest", func(ctx context.Context, tx *sql.Tx) error {
		if q, err = getRequest(ctx, tx, idHash, "FOR UPDATE OF q"); err != nil || !q.Live {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE oauth_requests SET used_at = NOW() WHERE id_hash = ?;`, idHash); err != nil {
			return fmt.Errorf("repository.OAuthRepository.AnswerRequest: %w", err)
		}
		if codeHash == "" {
			return nil
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO oauth_codes (code_hash, client_id, user_id, redirect_uri, code_challenge, scope, resource, expires_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, DATE_ADD(NOW(), INTERVAL ? SECOND));`,
			codeHash, q.ClientID, userID, q.RedirectURI, q.CodeChallenge, q.Scope, q.Resource, int(codeTTL.Seconds())); err != nil {
			return fmt.Errorf("repository.OAuthRepository.AnswerRequest: code: %w", err)
		}
		return nil
	})
	return q, err
}

func (r *oauthRepository) ExchangeCode(codeHash, refreshHash string, refreshTTL time.Duration, good func(*OAuthCode) bool) (*OAuthCode, bool, error) {
	var c OAuthCode
	ok := false
	err := inTx(r.conn, "repository.OAuthRepository.ExchangeCode", func(ctx context.Context, tx *sql.Tx) error {
		ok = false
		err := tx.QueryRowContext(ctx,
			`SELECT client_id, user_id, redirect_uri, code_challenge, scope, resource
			 FROM oauth_codes WHERE code_hash = ? AND consumed = 0 AND expires_at > NOW() FOR UPDATE;`,
			codeHash,
		).Scan(&c.ClientID, &c.UserID, &c.RedirectURI, &c.CodeChallenge, &c.Scope, &c.Resource)
		if errors.Is(err, sql.ErrNoRows) {
			return nil // unknown, replay or expired
		}
		if err != nil {
			return fmt.Errorf("repository.OAuthRepository.ExchangeCode: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE oauth_codes SET consumed = 1 WHERE code_hash = ?;`, codeHash); err != nil {
			return fmt.Errorf("repository.OAuthRepository.ExchangeCode: %w", err)
		}
		if ok = good(&c); !ok {
			return nil
		}
		if err := createRefresh(ctx, tx, refreshHash, &OAuthRefresh{c.ClientID, c.UserID, c.Scope, c.Resource}, refreshTTL); err != nil {
			return fmt.Errorf("repository.OAuthRepository.ExchangeCode: %w", err)
		}
		if err := openWebAgent(ctx, tx, c.UserID, c.ClientID); err != nil {
			return fmt.Errorf("repository.OAuthRepository.ExchangeCode: %w", err)
		}
		return nil
	})
	return &c, ok && err == nil, err
}

func createRefresh(ctx context.Context, ex execer, tokenHash string, rt *OAuthRefresh, ttl time.Duration) error {
	_, err := ex.ExecContext(ctx,
		`INSERT INTO oauth_refresh_tokens (token_hash, client_id, user_id, scope, resource, expires_at)
		 VALUES (?, ?, ?, ?, ?, DATE_ADD(NOW(), INTERVAL ? SECOND));`,
		tokenHash, rt.ClientID, rt.UserID, rt.Scope, rt.Resource, int(ttl.Seconds()))
	if err != nil {
		return fmt.Errorf("create refresh token: %w", err)
	}
	return nil
}

func (r *oauthRepository) RotateRefresh(tokenHash, clientID, nextHash string, ttl time.Duration) (*OAuthRefresh, bool, error) {
	var rt OAuthRefresh
	ok := false
	err := inTx(r.conn, "repository.OAuthRepository.RotateRefresh", func(ctx context.Context, tx *sql.Tx) error {
		ok = false
		// Disconnect ends the refresh tokens before the agent: one at the same
		// moment waits here for the token, and then ends the next one too.
		err := tx.QueryRowContext(ctx,
			`SELECT t.client_id, t.user_id, t.scope, t.resource
			 FROM oauth_refresh_tokens t JOIN web_agents w ON w.user_id = t.user_id AND w.client_id = t.client_id
			 WHERE t.token_hash = ? AND t.revoked = 0 AND t.expires_at > NOW() AND w.ended_at IS NULL
			 FOR UPDATE OF t;`,
			tokenHash,
		).Scan(&rt.ClientID, &rt.UserID, &rt.Scope, &rt.Resource)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("repository.OAuthRepository.RotateRefresh: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE oauth_refresh_tokens SET revoked = 1 WHERE token_hash = ?;`, tokenHash); err != nil {
			return fmt.Errorf("repository.OAuthRepository.RotateRefresh: %w", err)
		}
		if rt.ClientID == clientID {
			if err := createRefresh(ctx, tx, nextHash, &rt, ttl); err != nil {
				return fmt.Errorf("repository.OAuthRepository.RotateRefresh: %w", err)
			}
		}
		ok = true
		return nil
	})
	return &rt, ok && err == nil, err
}
