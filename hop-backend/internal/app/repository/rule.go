package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/conscience-ai/netlayer/internal/app/db"
)

// RuleWithNames is one of an owner's rules as the screens show it: the person
// it is about by username and name only. No owner, sender or conversation id,
// no email.
type RuleWithNames struct {
	ID            int64      `json:"id"`
	Username      string     `json:"username"`
	Name          string     `json:"name"`
	ResourceType  string     `json:"resource_type"`
	Permission    string     `json:"permission"`
	Access        string     `json:"access"` // allow | deny
	StartsAt      time.Time  `json:"starts_at"`
	EndsAt        *time.Time `json:"ends_at"` // nil = forever
	Status        string     `json:"status"`  // active | revoked
	CardSentence  string     `json:"card_sentence"`
	TypedSentence string     `json:"typed_sentence"`
	CreatedAt     time.Time  `json:"created_at"`
	RevokedAt     *time.Time `json:"revoked_at"`
}

// RuleAnswer is the rule that answers a grant request.
type RuleAnswer struct {
	ID     int64
	Access string     // allow | deny
	EndsAt *time.Time // nil = forever
}

// RuleRepository persists the rules table (11-data.md). A row is never
// edited, only revoked. Rules are created only by Accept in the rule
// conversation, in RuleConversationRepository.Finish.
type RuleRepository interface {
	// Answer returns the newest active rule that covers this moment, or
	// ErrNotFound. A deny on read also answers a write request.
	Answer(ownerID, senderID, resourceType, permission string) (*RuleAnswer, error)
	// MakeGrant makes or refreshes the grant an allow rule gives: made by the
	// rule, ending when it ends. A rule no longer active makes nothing, and the
	// insert cannot tell, so the caller checks the grant again.
	MakeGrant(userID, resourceID string, permissionID int, ruleID int64) error
	// List returns the owner's rules, newest first, active and revoked.
	List(ownerID string) ([]*RuleWithNames, error)
	// Get returns one of the owner's rules. ErrNotFound also for someone
	// else's rule, so nobody can probe whether a rule exists.
	Get(id int64, ownerID string) (*RuleWithNames, error)
	// Revoke revokes one of the owner's active rules and deletes the grants it
	// made. changed is false, with nothing touched, when the rule is already
	// revoked or is not the owner's.
	Revoke(id int64, ownerID string) (changed bool, err error)
}

type ruleRepository struct {
	conn *sql.DB
}

func NewRuleRepository(database *db.DB) RuleRepository {
	return &ruleRepository{conn: database.Conn()}
}

// Answer is the plan's query, word for word. The request's permission is
// passed twice: for a write request the active denies on read are candidates
// too, and the newest id wins. An allow never covers the other permission.
// AnswerAt is the same rule in Go; keep the two in step.
func (r *ruleRepository) Answer(ownerID, senderID, resourceType, permission string) (*RuleAnswer, error) {
	var a RuleAnswer
	var endsAt sql.NullInt64
	err := r.conn.QueryRowContext(
		context.Background(),
		`SELECT id, access, UNIX_TIMESTAMP(ends_at) FROM rules
		 WHERE owner_id = ? AND sender_id = ? AND resource_type = ?
		   AND (permission = ? OR (? = 'write' AND permission = 'read' AND access = 'deny'))
		   AND status = 'active' AND starts_at <= NOW() AND (ends_at IS NULL OR ends_at > NOW())
		 ORDER BY id DESC LIMIT 1;`,
		ownerID, senderID, resourceType, permission, permission,
	).Scan(&a.ID, &a.Access, &endsAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repository.RuleRepository.Answer: %w", err)
	}
	a.EndsAt = unixTime(endsAt)
	return &a, nil
}

// AnswerAt is Answer's query in Go, at any moment, on rules the caller already
// holds (an owner's rules as List returns them, the person by username): the
// newest rule about this person and resource that is active, covers the
// permission and covers the moment at, or nil. A deny on read also covers a
// write request; an allow never covers the other permission.
// TestRuleAnswerQueryPicksTheNewestCoveringRule holds the two to the same
// answers.
func AnswerAt(rules []*RuleWithNames, username, resourceType, permission string, at time.Time) *RuleWithNames {
	var newest *RuleWithNames
	for _, r := range rules {
		if r.Username == username && r.ResourceType == resourceType &&
			(r.Permission == permission || (permission == "write" && r.Permission == "read" && r.Access == "deny")) &&
			r.Status == "active" && !r.StartsAt.After(at) && (r.EndsAt == nil || r.EndsAt.After(at)) &&
			(newest == nil || r.ID > newest.ID) {
			newest = r
		}
	}
	return newest
}

// MakeGrant copies the rule's end inside SQL, so no time passes through Go,
// and only from a rule still active: without that, a rule revoked a moment
// before still made a grant with no end (11-data.md, tested).
func (r *ruleRepository) MakeGrant(userID, resourceID string, permissionID int, ruleID int64) error {
	_, err := r.conn.ExecContext(
		context.Background(),
		`INSERT INTO access_grants (user_id, resource_id, permission_id, made_by, rule_id, expires_at)
		 SELECT ?, ?, ?, 'rule', r.id, r.ends_at FROM rules r WHERE r.id = ? AND r.status = 'active'
		 ON DUPLICATE KEY UPDATE made_by = 'rule', rule_id = r.id,
		   expires_at = r.ends_at, created_at = NOW();`,
		userID, resourceID, permissionID, ruleID,
	)
	if err != nil {
		return fmt.Errorf("repository.RuleRepository.MakeGrant: %w", err)
	}
	return nil
}

// ruleSelect is the row shape scanRule reads. Rule times go through
// UNIX_TIMESTAMP: read raw, they come back in the session's time zone.
const ruleSelect = `SELECT r.id, COALESCE(u.username, '(unknown)'), COALESCE(u.name, ''),
		        r.resource_type, r.permission, r.access,
		        UNIX_TIMESTAMP(r.starts_at), UNIX_TIMESTAMP(r.ends_at), r.status,
		        r.card_sentence, r.typed_sentence,
		        UNIX_TIMESTAMP(r.created_at), UNIX_TIMESTAMP(r.revoked_at)
		 FROM rules r LEFT JOIN users u ON u.id = r.sender_id`

func (r *ruleRepository) List(ownerID string) ([]*RuleWithNames, error) {
	list, err := listRules(context.Background(), r.conn, ownerID)
	if err != nil {
		return nil, fmt.Errorf("repository.RuleRepository.List: %w", err)
	}
	return list, nil
}

// queryer is a *sql.DB or a *sql.Tx.
type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// listRules is List on a connection or inside a transaction: the rule
// conversation's save reads the rows it just inserted before it commits.
func listRules(ctx context.Context, q queryer, ownerID string) ([]*RuleWithNames, error) {
	rows, err := q.QueryContext(ctx, ruleSelect+` WHERE r.owner_id = ? ORDER BY r.id DESC;`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*RuleWithNames
	for rows.Next() {
		rule, err := scanRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rule)
	}
	return out, rows.Err()
}

func (r *ruleRepository) Get(id int64, ownerID string) (*RuleWithNames, error) {
	rule, err := scanRule(r.conn.QueryRowContext(context.Background(),
		ruleSelect+` WHERE r.owner_id = ? AND r.id = ?;`, ownerID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repository.RuleRepository.Get: %w", err)
	}
	return rule, nil
}

// Revoke runs the revoke transaction, up to three times in all while MySQL
// reports a deadlock (error 1213): a revoke can deadlock with a connection
// remove of the same pair (11-data.md, tested).
func (r *ruleRepository) Revoke(id int64, ownerID string) (bool, error) {
	changed, err := r.revoke(id, ownerID)
	var mysqlErr *mysql.MySQLError
	for try := 2; try <= 3 && errors.As(err, &mysqlErr) && mysqlErr.Number == 1213; try++ {
		changed, err = r.revoke(id, ownerID)
	}
	return changed, err
}

// revoke deletes the rule's grants only when its own update changed a row, so
// a second revoke, or one by someone else, deletes nothing: without that a
// revoke by someone else still deleted the owner's grant (11-data.md, tested
// on 8.4). A grant the owner approved again has no rule_id and stays.
func (r *ruleRepository) revoke(id int64, ownerID string) (bool, error) {
	ctx := context.Background()
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("repository.RuleRepository.Revoke: begin: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx,
		`UPDATE rules SET status = 'revoked', revoked_at = NOW()
		 WHERE id = ? AND owner_id = ? AND status = 'active';`,
		id, ownerID,
	)
	if err := oneRow("repository.RuleRepository.Revoke: rule", res, err); err != nil {
		if errors.Is(err, ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM access_grants WHERE rule_id = ?;`, id); err != nil {
		return false, fmt.Errorf("repository.RuleRepository.Revoke: grants: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("repository.RuleRepository.Revoke: commit: %w", err)
	}
	return true, nil
}

func scanRule(s scanner) (*RuleWithNames, error) {
	var rule RuleWithNames
	var startsAt, createdAt int64
	var endsAt, revokedAt sql.NullInt64
	if err := s.Scan(&rule.ID, &rule.Username, &rule.Name,
		&rule.ResourceType, &rule.Permission, &rule.Access,
		&startsAt, &endsAt, &rule.Status,
		&rule.CardSentence, &rule.TypedSentence,
		&createdAt, &revokedAt); err != nil {
		return nil, err
	}
	rule.StartsAt = time.Unix(startsAt, 0).UTC()
	rule.CreatedAt = time.Unix(createdAt, 0).UTC()
	rule.EndsAt = unixTime(endsAt)
	rule.RevokedAt = unixTime(revokedAt)
	return &rule, nil
}

// unixTime turns a nullable UNIX_TIMESTAMP into a UTC moment. The UTC() keeps
// JSON in "Z" form: time.Unix alone gives the machine's zone.
func unixTime(n sql.NullInt64) *time.Time {
	if !n.Valid {
		return nil
	}
	t := time.Unix(n.Int64, 0).UTC()
	return &t
}
