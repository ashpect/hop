package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/db"
)

// GrantWithNames is the dashboard read-model for one grant row: the raw
// triple joined with the human-readable names the UI needs (who, what, verb),
// and how it was made.
type GrantWithNames struct {
	GranteeID       string     `json:"grantee_id"`
	GranteeUsername string     `json:"grantee_username"`
	ResourceID      string     `json:"resource_id"`
	ResourceType    string     `json:"resource_type"`
	Permission      string     `json:"permission"`
	CreatedAt       time.Time  `json:"created_at"`
	ExpiresAt       *time.Time `json:"expires_at"`
	MadeBy          string     `json:"made_by"` // owner | rule
	RuleID          *int64     `json:"rule_id"` // the rule that made it; nil when the owner did
}

// AccessGrantRepository persists the authorization triple — the table the
// deterministic engine reads. The owner never needs a row here (short-circuit
// in CheckAccess).
type AccessGrantRepository interface {
	Upsert(userID, resourceID string, permissionID int, ttlSeconds int64) error
	CheckAccess(userID, resourceID string, permissionID int) (bool, error)
	// CheckAccessBasis is CheckAccess plus WHY: "owner" or "grant:direct"
	// (empty when not allowed).
	CheckAccessBasis(userID, resourceID string, permissionID int) (bool, string, error)
	ListForOwner(ownerID string) ([]*GrantWithNames, error)
	Revoke(userID, resourceID string, permissionID int) error
	RevokeAllForGrantee(ownerID, granteeID string) error
}

type accessGrantRepository struct {
	conn *sql.DB
}

func NewAccessGrantRepository(database *db.DB) AccessGrantRepository {
	return &accessGrantRepository{conn: database.Conn()}
}

// grantUpsertSQL creates the grant or refreshes an existing one (re-approval
// after expiry just moves expires_at forward). Its arguments are userID,
// resourceID, permissionID, ttlSeconds, ttlSeconds; ttlSeconds 0 = forever
// (NULL). Expiry is computed in MySQL's own clock (DATE_ADD(NOW(), …)) rather
// than passed as a Go time.Time: the driver converts time.Time args to UTC
// while NOW()/CURRENT_TIMESTAMP run in the session timezone, so a Go-side
// timestamp can be born "expired" when the two clocks differ. Shared with
// AccessRequestRepository.Approve.
//
// An approval over a row a rule made makes the grant the owner's again:
// without that, revoking the old rule deleted a grant the owner had just
// approved (11-data.md, tested). The row alias replaces VALUES(), which MySQL
// 8.4 deprecates (warning 1287).
const grantUpsertSQL = `INSERT INTO access_grants (user_id, resource_id, permission_id, expires_at)
		 VALUES (?,?,?, IF(? = 0, NULL, DATE_ADD(NOW(), INTERVAL ? SECOND))) AS new_row
		 ON DUPLICATE KEY UPDATE expires_at = new_row.expires_at, made_by = 'owner', rule_id = NULL,
		   created_at = CURRENT_TIMESTAMP;`

func (r *accessGrantRepository) Upsert(userID, resourceID string, permissionID int, ttlSeconds int64) error {
	_, err := r.conn.ExecContext(context.Background(), grantUpsertSQL,
		userID, resourceID, permissionID, ttlSeconds, ttlSeconds)
	return err
}

// CheckAccess is the canonical deterministic auth check from docs/db.md:
// the requester passes iff they own the resource (short-circuit), hold a
// live direct grant for exactly this (resource, permission).
func (r *accessGrantRepository) CheckAccess(userID, resourceID string, permissionID int) (bool, error) {
	allowed, _, err := r.CheckAccessBasis(userID, resourceID, permissionID)
	return allowed, err
}

// CheckAccessBasis is CheckAccess plus the decision basis. Precedence when
// both hold at once: owner > direct grant (the strongest, least-revocable
// reason is the honest one to record).
func (r *accessGrantRepository) CheckAccessBasis(userID, resourceID string, permissionID int) (bool, string, error) {
	row := r.conn.QueryRowContext(
		context.Background(),
		`SELECT basis FROM (
		     SELECT 1 AS ord, 'owner' AS basis
		     FROM resources WHERE id = ? AND owner_id = ?
		   UNION ALL
		     SELECT 2, 'grant:direct'
		     FROM access_grants
		     WHERE resource_id = ? AND permission_id = ? AND user_id = ?
		       AND (expires_at IS NULL OR expires_at > NOW())
		 ) x ORDER BY ord LIMIT 1;`,
		resourceID, userID,
		resourceID, permissionID, userID,
	)
	var basis string
	if err := row.Scan(&basis); err != nil {
		if err == sql.ErrNoRows {
			return false, "", nil
		}
		return false, "", err
	}
	return true, basis, nil
}

// ListForOwner returns every grant on resources the owner holds — the
// dashboard slider state ("who can do what on my stuff").
func (r *accessGrantRepository) ListForOwner(ownerID string) ([]*GrantWithNames, error) {
	rows, err := r.conn.QueryContext(
		context.Background(),
		`SELECT ag.user_id,
		        COALESCE(u.username, '(unknown)'),
		        ag.resource_id, rt.name, rp.name,
		        ag.created_at, ag.expires_at, ag.made_by, ag.rule_id
		 FROM access_grants ag
		 JOIN resources res ON res.id = ag.resource_id
		 JOIN resource_types rt ON rt.id = res.resource_type_id
		 JOIN resource_permissions rp ON rp.id = ag.permission_id
		 LEFT JOIN users u ON u.id = ag.user_id
		 WHERE res.owner_id = ?
		 ORDER BY ag.created_at DESC;`,
		ownerID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*GrantWithNames
	for rows.Next() {
		var g GrantWithNames
		var createdAtStr string
		var expiresAt sql.NullString
		var ruleID sql.NullInt64
		if err := rows.Scan(&g.GranteeID, &g.GranteeUsername, &g.ResourceID,
			&g.ResourceType, &g.Permission, &createdAtStr, &expiresAt, &g.MadeBy, &ruleID); err != nil {
			return nil, err
		}
		if ruleID.Valid {
			g.RuleID = &ruleID.Int64
		}
		g.CreatedAt, err = parseMySQLTime(createdAtStr)
		if err != nil {
			return nil, err
		}
		g.ExpiresAt, err = parseMySQLTimeNullable(expiresAt)
		if err != nil {
			return nil, err
		}
		out = append(out, &g)
	}
	return out, rows.Err()
}

// Revoke deletes one grant (the slider flipped off).
func (r *accessGrantRepository) Revoke(userID, resourceID string, permissionID int) error {
	_, err := r.conn.ExecContext(
		context.Background(),
		`DELETE FROM access_grants
		 WHERE user_id = ? AND resource_id = ? AND permission_id = ?;`,
		userID, resourceID, permissionID,
	)
	return err
}

// RevokeAllForGrantee deletes every grant the grantee holds on resources the
// owner owns — the "revoke all for this person" action. The owner scope is
// enforced in SQL (the grant's resource must have owner_id = ownerID via a
// subquery), so a caller can never reach grants on someone else's resources.
// Idempotent: matching no row is still success.
func (r *accessGrantRepository) RevokeAllForGrantee(ownerID, granteeID string) error {
	_, err := r.conn.ExecContext(
		context.Background(),
		`DELETE FROM access_grants
		 WHERE user_id = ?
		   AND resource_id IN (SELECT id FROM resources WHERE owner_id = ?);`,
		granteeID, ownerID,
	)
	return err
}
