package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/db"
)

// WebAgent is an agent connected straight to the server over OAuth, with no
// device. ClientName is its app's registered name, as registered, and
// RedirectURI where its newest sign in went back to.
type WebAgent struct {
	ID, ClientName, RedirectURI string
	CreatedAt                   time.Time
	LastAskedAt                 *time.Time
}

// WebAgentRepository keeps web_agents. The code exchange opens a row
// (OAuthRepository.ExchangeCode).
type WebAgentRepository interface {
	// List is a person's open web agents that can still get in, newest first:
	// one whose newest refresh token ran out has to connect again.
	List(userID string) ([]*WebAgent, error)
	// Open is the open row of a person and an OAuth client, or ErrNotFound:
	// the lookup of every /mcp call with an OAuth token. A token issued before
	// the row was opened is of a connection that ended, so it finds none.
	Open(userID, clientID string, issued time.Time) (id, clientName string, err error)
	// TouchLastUsed records a call, at most once a minute.
	TouchLastUsed(id string) error
	// TouchLastAsked records a hop_request.
	TouchLastAsked(id string) error
	// Disconnect ends a person's web agent, its refresh tokens and its unused
	// codes. One that had ended stays so; ErrNotFound for an unknown id or
	// another person's.
	Disconnect(userID, id string) error
}

type webAgentRepository struct{ conn *sql.DB }

func NewWebAgentRepository(database *db.DB) WebAgentRepository {
	return &webAgentRepository{conn: database.Conn()}
}

func (r *webAgentRepository) List(userID string) ([]*WebAgent, error) {
	rows, err := r.conn.QueryContext(context.Background(),
		`SELECT w.id, c.client_name, w.created_at, w.last_asked_at,
		        COALESCE((SELECT o.redirect_uri FROM oauth_codes o WHERE o.client_id = w.client_id AND o.user_id = w.user_id
		                  AND o.consumed = 1 ORDER BY o.created_at DESC LIMIT 1), '')
		 FROM web_agents w JOIN oauth_clients c ON c.client_id = w.client_id
		 WHERE w.user_id = ? AND w.ended_at IS NULL
		   AND EXISTS (SELECT 1 FROM oauth_refresh_tokens t WHERE t.user_id = w.user_id AND t.client_id = w.client_id AND t.expires_at > NOW())
		 ORDER BY w.created_at DESC, w.id;`, userID)
	if err != nil {
		return nil, fmt.Errorf("repository.WebAgentRepository.List: %w", err)
	}
	defer rows.Close()
	var out []*WebAgent
	for rows.Next() {
		var a WebAgent
		var created string
		var asked sql.NullString
		if err := rows.Scan(&a.ID, &a.ClientName, &created, &asked, &a.RedirectURI); err != nil {
			return nil, fmt.Errorf("repository.WebAgentRepository.List: %w", err)
		}
		if a.CreatedAt, err = parseMySQLTime(created); err != nil {
			return nil, fmt.Errorf("repository.WebAgentRepository.List: %w", err)
		}
		if a.LastAskedAt, err = parseMySQLTimeNullable(asked); err != nil {
			return nil, fmt.Errorf("repository.WebAgentRepository.List: %w", err)
		}
		out = append(out, &a)
	}
	return out, rows.Err()
}

func (r *webAgentRepository) Open(userID, clientID string, issued time.Time) (id, clientName string, err error) {
	err = r.conn.QueryRowContext(context.Background(),
		`SELECT w.id, c.client_name FROM web_agents w JOIN oauth_clients c ON c.client_id = w.client_id
		 WHERE w.user_id = ? AND w.client_id = ? AND w.ended_at IS NULL AND w.created_at <= FROM_UNIXTIME(?);`,
		userID, clientID, issued.Unix()).Scan(&id, &clientName)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrNotFound
	}
	if err != nil {
		return "", "", fmt.Errorf("repository.WebAgentRepository.Open: %w", err)
	}
	return id, clientName, nil
}

func (r *webAgentRepository) TouchLastUsed(id string) error {
	_, err := r.conn.ExecContext(context.Background(),
		`UPDATE web_agents SET last_used_at = NOW()
		 WHERE id = ? AND (last_used_at IS NULL OR last_used_at < NOW() - INTERVAL 1 MINUTE);`, id)
	return err
}

func (r *webAgentRepository) TouchLastAsked(id string) error {
	_, err := r.conn.ExecContext(context.Background(), `UPDATE web_agents SET last_asked_at = NOW() WHERE id = ?;`, id)
	return err
}

// Disconnect takes its locks in the order of ExchangeCode and RotateRefresh:
// a code, the refresh tokens, the agent. So one of them either comes first and
// is ended here, or finds its code or token gone.
func (r *webAgentRepository) Disconnect(userID, id string) error {
	return inTx(r.conn, "repository.WebAgentRepository.Disconnect", func(ctx context.Context, tx *sql.Tx) error {
		var client string
		err := tx.QueryRowContext(ctx, `SELECT client_id FROM web_agents WHERE id = ? AND user_id = ?;`, id, userID).Scan(&client)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("repository.WebAgentRepository.Disconnect: %w", err)
		}
		for _, q := range []string{
			`UPDATE oauth_codes SET consumed = 1 WHERE user_id = ? AND client_id = ? AND consumed = 0;`,
			`UPDATE oauth_refresh_tokens SET revoked = 1 WHERE user_id = ? AND client_id = ? AND revoked = 0;`,
			`UPDATE web_agents SET ended_at = NOW() WHERE user_id = ? AND client_id = ? AND ended_at IS NULL;`,
		} {
			if _, err := tx.ExecContext(ctx, q, userID, client); err != nil {
				return fmt.Errorf("repository.WebAgentRepository.Disconnect: %w", err)
			}
		}
		return nil
	})
}

// openWebAgent makes the row of a person and an OAuth client, or opens it
// again: connected from now, when it had ended. Now is this server's clock, as
// in the access token that is made right after: Open compares the two.
func openWebAgent(ctx context.Context, ex execer, userID, clientID string) error {
	now := time.Now().Unix()
	_, err := ex.ExecContext(ctx,
		`INSERT INTO web_agents (id, user_id, client_id, created_at) VALUES (?, ?, ?, FROM_UNIXTIME(?))
		 ON DUPLICATE KEY UPDATE created_at = IF(ended_at IS NULL, created_at, FROM_UNIXTIME(?)), ended_at = NULL;`,
		uuid.NewString(), userID, clientID, now, now)
	if err != nil {
		return fmt.Errorf("open web agent: %w", err)
	}
	return nil
}
