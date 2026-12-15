package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/db"
)

// RuleWithNames is one of an owner's rules as the screens show it: the person
// it is about by username and name only, and its resource by name. No owner,
// sender or conversation id, no email.
type RuleWithNames struct {
	ID            int64
	Username      string
	Name          string // the person's stored display name
	ResourceID    string
	Resource      string   // the resource's name
	ResourceGone  bool     // the resource left the list
	Actions       []string // the resource's actions, in order
	Action        string   // "" is every action of the resource
	Access        string   // allow | deny
	StartsAt      time.Time
	EndsAt        *time.Time // nil = forever
	Status        string     // active | revoked
	Ended         bool       // ends_at has passed, by the database's clock
	CardSentence  string
	CardParts     string // JSON []words.Part
	TypedSentence string
	Answered      int // requests the rule allowed
	Refused       int // requests the rule denied
	GrantsMade    int // grants with its rule_id
	CreatedAt     time.Time
	RevokedAt     *time.Time
}

// RuleAnswer is the rule that answers a grant request.
type RuleAnswer struct {
	ID     int64
	Access string     // allow | deny
	EndsAt *time.Time // nil = forever
}

// RuleRepository persists the rules table. A row is never edited, only
// revoked. Rules are created only by Accept in the rule conversation, in
// RuleConversationRepository.Finish.
type RuleRepository interface {
	// Answer returns the newest active rule that covers this moment, or
	// ErrNotFound (impl/21-contract.md, 5.4 step 11).
	Answer(ownerID, senderID, resourceID, action string) (*RuleAnswer, error)
	// List returns the owner's rules, newest first, active and revoked.
	List(ownerID string) ([]*RuleWithNames, error)
	// Get returns one of the owner's rules. ErrNotFound also for someone
	// else's rule, so nobody can probe whether a rule exists.
	Get(id int64, ownerID string) (*RuleWithNames, error)
	// Revoke revokes one of the owner's active rules and ends the grants it
	// made (decision 14); ended is how many of them were live. changed is
	// false, with nothing touched, when the rule is already revoked or is not
	// the owner's.
	Revoke(id int64, ownerID string) (changed bool, ended int64, err error)
}

type ruleRepository struct {
	conn *sql.DB
}

func NewRuleRepository(database *db.DB) RuleRepository {
	return &ruleRepository{conn: database.Conn()}
}

// answerQuery is the contract's query: the request's action is passed twice,
// so for a write request the active denies on read are candidates too, and a
// rule with no action covers every action. The newest id wins. AnswerAt is
// the same rule in Go; keep the two in step.
const answerQuery = `SELECT id, access, UNIX_TIMESTAMP(ends_at) FROM rules
	WHERE owner_id = ? AND sender_id = ? AND resource_id = ?
	  AND (action = ? OR action IS NULL OR (? = 'write' AND action = 'read' AND access = 'deny'))
	  AND status = 'active' AND starts_at <= NOW() AND (ends_at IS NULL OR ends_at > NOW())
	ORDER BY id DESC LIMIT 1;`

func (r *ruleRepository) Answer(ownerID, senderID, resourceID, action string) (*RuleAnswer, error) {
	return ruleAnswer(context.Background(), r.conn, ownerID, senderID, resourceID, action)
}

func ruleAnswer(ctx context.Context, ex execer, ownerID, senderID, resourceID, action string) (*RuleAnswer, error) {
	var a RuleAnswer
	var endsAt sql.NullInt64
	err := ex.QueryRowContext(ctx, answerQuery, ownerID, senderID, resourceID, action, action).Scan(&a.ID, &a.Access, &endsAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repository.RuleRepository.Answer: %w", err)
	}
	a.EndsAt = unixTime(endsAt)
	return &a, nil
}

// Covers is whether a rule answers requests for action: the same action, a
// rule with no action, or a deny on read for a write (01-policy-addition.md,
// least access). It does not look at time or status.
func Covers(r *RuleWithNames, action string) bool {
	return r.Action == action || r.Action == "" || (action == "write" && r.Action == "read" && r.Access == "deny")
}

// AnswerAt is Answer's query in Go, at any moment, on rules the caller
// already holds (an owner's rules as List returns them): the newest rule
// about this person and resource that is active, covers the action and
// covers the moment at, or nil.
func AnswerAt(rules []*RuleWithNames, username, resourceID, action string, at time.Time) *RuleWithNames {
	var newest *RuleWithNames
	for _, r := range rules {
		if r.Username == username && r.ResourceID == resourceID && Covers(r, action) &&
			r.Status == "active" && !r.StartsAt.After(at) && (r.EndsAt == nil || r.EndsAt.After(at)) &&
			(newest == nil || r.ID > newest.ID) {
			newest = r
		}
	}
	return newest
}

// DenyFrom is the first moment from now on where the newest rule that covers
// the action answers deny, or nil: a new grant ends there (decision 11).
// rules are one person's active rules on one resource. Answers change only
// where a rule starts or ends, so those moments are the ones to look at.
func DenyFrom(rules []*RuleWithNames, action string, now time.Time) *time.Time {
	cuts := []time.Time{now}
	for _, r := range rules {
		if r.StartsAt.After(now) {
			cuts = append(cuts, r.StartsAt)
		}
		if r.EndsAt != nil && r.EndsAt.After(now) {
			cuts = append(cuts, *r.EndsAt)
		}
	}
	slices.SortFunc(cuts, time.Time.Compare)
	for _, c := range cuts {
		var newest *RuleWithNames
		for _, r := range rules {
			if r.Status == "active" && Covers(r, action) && !r.StartsAt.After(c) && (r.EndsAt == nil || r.EndsAt.After(c)) &&
				(newest == nil || r.ID > newest.ID) {
				newest = r
			}
		}
		if newest != nil && newest.Access == "deny" {
			return &c
		}
	}
	return nil
}

// ruleSpans reads one person's active rules on one resource that have not
// ended, for DenyFrom.
func ruleSpans(ctx context.Context, ex execer, ownerID, senderID, resourceID string) ([]*RuleWithNames, error) {
	rows, err := ex.QueryContext(ctx,
		`SELECT id, COALESCE(action, ''), access, UNIX_TIMESTAMP(starts_at), UNIX_TIMESTAMP(ends_at) FROM rules
		 WHERE owner_id = ? AND sender_id = ? AND resource_id = ? AND status = 'active'
		   AND (ends_at IS NULL OR ends_at > NOW());`, ownerID, senderID, resourceID)
	if err != nil {
		return nil, fmt.Errorf("rule spans: %w", err)
	}
	defer rows.Close()
	var out []*RuleWithNames
	for rows.Next() {
		r := &RuleWithNames{ResourceID: resourceID, Status: "active"}
		var starts int64
		var ends sql.NullInt64
		if err := rows.Scan(&r.ID, &r.Action, &r.Access, &starts, &ends); err != nil {
			return nil, fmt.Errorf("rule spans: %w", err)
		}
		r.StartsAt, r.EndsAt = fromUnix(starts), unixTime(ends)
		out = append(out, r)
	}
	return out, rows.Err()
}

// ruleSelect is the row shape scanRule reads. Rule times go through
// UNIX_TIMESTAMP: read raw, they come back in the session's time zone. The
// counts read the owner's requests by idx_requests_owner.
const ruleSelect = `SELECT r.id, COALESCE(u.username, '(unknown)'), COALESCE(u.name, ''),
		        r.resource_id, COALESCE(x.name, ''), (x.id IS NULL OR x.gone_at IS NOT NULL),
		        COALESCE((SELECT GROUP_CONCAT(a.name ORDER BY a.position, a.id SEPARATOR '\n') FROM actions a WHERE a.resource_id = r.resource_id), ''),
		        COALESCE(r.action, ''), r.access,
		        UNIX_TIMESTAMP(r.starts_at), UNIX_TIMESTAMP(r.ends_at), r.status, (r.ends_at IS NOT NULL AND r.ends_at <= NOW()),
		        r.card_sentence, r.card_parts, r.typed_sentence,
		        (SELECT COUNT(*) FROM requests q WHERE q.owner_id = r.owner_id AND q.rule_id = r.id AND q.basis = 'rule'
		           AND NOT (q.state = 'denied' AND q.reason = 'rule')),
		        (SELECT COUNT(*) FROM requests q WHERE q.owner_id = r.owner_id AND q.rule_id = r.id AND q.state = 'denied' AND q.reason = 'rule'),
		        (SELECT COUNT(*) FROM grants g WHERE g.rule_id = r.id),
		        UNIX_TIMESTAMP(r.created_at), UNIX_TIMESTAMP(r.revoked_at)
		 FROM rules r LEFT JOIN users u ON u.id = r.sender_id LEFT JOIN resources x ON x.id = r.resource_id`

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
	rows, err := r.conn.QueryContext(context.Background(), ruleSelect+` WHERE r.owner_id = ? AND r.id = ?;`, ownerID, id)
	if err != nil {
		return nil, fmt.Errorf("repository.RuleRepository.Get: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("repository.RuleRepository.Get: %w", err)
		}
		return nil, ErrNotFound
	}
	rule, err := scanRule(rows)
	if err != nil {
		return nil, fmt.Errorf("repository.RuleRepository.Get: %w", err)
	}
	return rule, nil
}

// Revoke runs the revoke transaction, up to three times in all while MySQL
// reports a deadlock: a revoke can deadlock with a connection remove of the
// same pair.
func (r *ruleRepository) Revoke(id int64, ownerID string) (bool, int64, error) {
	changed, ended := false, int64(0)
	err := inTx(r.conn, "repository.RuleRepository.Revoke", func(ctx context.Context, tx *sql.Tx) error {
		changed, ended = false, 0
		n, err := revokeRule(ctx, tx, ownerID, id)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("repository.RuleRepository.Revoke: %w", err)
		}
		changed, ended = true, n
		return nil
	})
	return changed, ended, err
}

// revokeRule revokes one active rule of the owner and ends the grants it
// made, first denying the requests allowed on them that their device has not
// taken (decision 14). It returns how many of those grants were live, and
// ErrNotFound, with nothing touched, when the rule is not an active rule of
// the owner: a second revoke, or one by someone else, ends nothing.
func revokeRule(ctx context.Context, tx *sql.Tx, ownerID string, id int64) (int64, error) {
	res, err := tx.ExecContext(ctx,
		`UPDATE rules SET status = 'revoked', revoked_at = NOW()
		 WHERE id = ? AND owner_id = ? AND status = 'active';`, id, ownerID)
	if err := oneRow("rule", res, err); err != nil {
		return 0, err
	}
	n, err := endGrantsDenying(ctx, tx, "rule_revoked", `g.rule_id = ?`, id)
	if err != nil {
		return 0, fmt.Errorf("grants: %w", err)
	}
	return n, nil
}

func scanRule(s scanner) (*RuleWithNames, error) {
	var rule RuleWithNames
	var startsAt, createdAt int64
	var endsAt, revokedAt sql.NullInt64
	var actions string
	if err := s.Scan(&rule.ID, &rule.Username, &rule.Name,
		&rule.ResourceID, &rule.Resource, &rule.ResourceGone, &actions,
		&rule.Action, &rule.Access,
		&startsAt, &endsAt, &rule.Status, &rule.Ended,
		&rule.CardSentence, &rule.CardParts, &rule.TypedSentence,
		&rule.Answered, &rule.Refused, &rule.GrantsMade,
		&createdAt, &revokedAt); err != nil {
		return nil, err
	}
	if actions != "" {
		rule.Actions = strings.Split(actions, "\n")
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
